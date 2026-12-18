package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/subscription"
)

const (
	tailscaleSubPrefix = "tailscale:"
	tailscaleSOCKSPort = 1080
)

// TailscaleMachine is one Headscale node plus its egress usage state.
type TailscaleMachine struct {
	Nome          string   `json:"nome"`
	IP            string   `json:"ip"`
	Online        bool     `json:"online"`
	LastSeen      string   `json:"last_seen,omitempty"`
	Tags          []string `json:"tags"`
	UsarComoSaida bool     `json:"usar_como_saida"`
	IPPublico     string   `json:"ip_publico,omitempty"`
}

type headscaleNode struct {
	Name        string   `json:"name"`
	GivenName   string   `json:"givenName"`
	IPAddresses []string `json:"ipAddresses"`
	Online      bool     `json:"online"`
	LastSeen    string   `json:"lastSeen"`
	Tags        []string `json:"tags"`
	ForcedTags  []string `json:"forcedTags"`
	ValidTags   []string `json:"validTags"`
}

func (n headscaleNode) machine() (TailscaleMachine, bool) {
	m := TailscaleMachine{Nome: n.GivenName, Online: n.Online, LastSeen: n.LastSeen}
	if m.Nome == "" {
		m.Nome = n.Name
	}
	for _, a := range n.IPAddresses {
		if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() {
			m.IP = a
			break
		}
	}
	m.Tags = append(append(append([]string{}, n.Tags...), n.ForcedTags...), n.ValidTags...)
	return m, m.Nome != "" && m.IP != ""
}

var headscaleHTTP = &http.Client{Timeout: 10 * time.Second}

func (s *ControlPlaneService) headscaleNodes(ctx context.Context) ([]TailscaleMachine, error) {
	if s.EnvCfg == nil || s.EnvCfg.HeadscaleURL == "" {
		return nil, invalidArg("headscale not configured (RESIN_HEADSCALE_URL)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.EnvCfg.HeadscaleURL+"/api/v1/node", nil)
	if err != nil {
		return nil, internal("headscale request", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.EnvCfg.HeadscaleAPIKey)
	resp, err := headscaleHTTP.Do(req)
	if err != nil {
		return nil, internal("headscale request", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, internal("headscale request", fmt.Errorf("status %d", resp.StatusCode))
	}
	var body struct {
		Nodes []headscaleNode `json:"nodes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, internal("headscale decode", err)
	}
	var out []TailscaleMachine
	for _, n := range body.Nodes {
		if m, ok := n.machine(); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// tailscaleSubs maps machine name -> its local subscription id.
func (s *ControlPlaneService) tailscaleSubs() map[string]*subscription.Subscription {
	out := map[string]*subscription.Subscription{}
	s.SubMgr.Range(func(_ string, sub *subscription.Subscription) bool {
		if strings.HasPrefix(sub.Name(), tailscaleSubPrefix) {
			out[strings.TrimPrefix(sub.Name(), tailscaleSubPrefix)] = sub
		}
		return true
	})
	return out
}

func (s *ControlPlaneService) publicIPOf(sub *subscription.Subscription) string {
	ip := ""
	sub.ManagedNodes().RangeNodes(func(h node.Hash, _ subscription.ManagedNode) bool {
		if e, ok := s.Pool.GetEntry(h); ok {
			if a := e.GetEgressIP(); a.IsValid() {
				ip = a.String()
				return false
			}
		}
		return true
	})
	return ip
}

// ListTailscaleMachines lists Headscale nodes with their egress usage.
func (s *ControlPlaneService) ListTailscaleMachines(ctx context.Context) ([]TailscaleMachine, error) {
	ms, err := s.headscaleNodes(ctx)
	if err != nil {
		return nil, err
	}
	subs := s.tailscaleSubs()
	for i := range ms {
		if sub, ok := subs[ms[i].Nome]; ok {
			ms[i].UsarComoSaida = true
			ms[i].IPPublico = s.publicIPOf(sub)
		}
	}
	return ms, nil
}

func tailscaleContent(m TailscaleMachine) string {
	return fmt.Sprintf("socks5://%s:%d#%s", m.IP, tailscaleSOCKSPort, m.Nome)
}

// SetTailscaleMachineEgress creates/updates (usar=true) or removes the egress
// subscription of a machine. The subscription is enabled only while online.
func (s *ControlPlaneService) SetTailscaleMachineEgress(ctx context.Context, nome string, usar bool) error {
	ms, err := s.headscaleNodes(ctx)
	if err != nil {
		return err
	}
	s.tailscaleMu.Lock()
	defer s.tailscaleMu.Unlock()
	subs := s.tailscaleSubs()
	sub := subs[nome]
	if !usar {
		if sub == nil {
			return nil
		}
		return s.DeleteSubscription(sub.ID)
	}
	var m *TailscaleMachine
	for i := range ms {
		if ms[i].Nome == nome {
			m = &ms[i]
		}
	}
	if m == nil {
		return notFound("machine not found")
	}
	return s.applyTailscaleMachine(*m, sub)
}

func (s *ControlPlaneService) applyTailscaleMachine(m TailscaleMachine, sub *subscription.Subscription) error {
	content := tailscaleContent(m)
	if sub == nil {
		name, src, tipo := tailscaleSubPrefix+m.Nome, subscription.SourceTypeLocal, model.TipoResidencial
		en := m.Online
		resp, err := s.CreateSubscription(CreateSubscriptionRequest{Name: &name, SourceType: &src, Content: &content, Tipo: &tipo, Enabled: &en})
		if err != nil {
			return err
		}
		if s.Scheduler != nil {
			go func() { _ = s.RefreshSubscription(resp.ID) }()
		}
		return nil
	}
	patch := map[string]any{}
	if sub.Content() != content {
		patch["content"] = content
	}
	if sub.Enabled() != m.Online {
		patch["enabled"] = m.Online
	}
	if len(patch) == 0 {
		return nil
	}
	raw, _ := json.Marshal(patch)
	_, err := s.UpdateSubscription(sub.ID, raw)
	return err
}

// SyncTailscaleMachines reconciles egress subscriptions with Headscale state:
// offline machine => subscription disabled (nodes leave the candidates now).
func (s *ControlPlaneService) SyncTailscaleMachines(ctx context.Context) error {
	ms, err := s.headscaleNodes(ctx)
	if err != nil {
		return err
	}
	s.tailscaleMu.Lock()
	defer s.tailscaleMu.Unlock()
	subs := s.tailscaleSubs()
	byName := map[string]TailscaleMachine{}
	for _, m := range ms {
		byName[m.Nome] = m
	}
	for nome, sub := range subs {
		m, ok := byName[nome]
		if !ok {
			m = TailscaleMachine{Nome: nome, IP: strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(sub.Content(), "#", 2)[0], "socks5://"), fmt.Sprintf(":%d", tailscaleSOCKSPort))}
		}
		if err := s.applyTailscaleMachine(m, sub); err != nil {
			log.Printf("tailscale sync %s: %v", nome, err)
		}
	}
	return nil
}

// RunTailscaleSync syncs every interval until ctx ends; no-op without Headscale.
func (s *ControlPlaneService) RunTailscaleSync(ctx context.Context, interval time.Duration) {
	if s.EnvCfg == nil || s.EnvCfg.HeadscaleURL == "" {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.SyncTailscaleMachines(ctx); err != nil {
			log.Printf("tailscale sync: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
