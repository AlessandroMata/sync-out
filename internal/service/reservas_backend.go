package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/platform"
	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/routing"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
)

// PublicaPlatformName is the platform whose sticky leases pin accounts to the
// reserved node (proxy user "publica.<conta>").
const PublicaPlatformName = "publica"

// ReservasBackend adapts the control plane to reservas.Backend.
type ReservasBackend struct {
	cp *ControlPlaneService
	mu sync.Mutex // serializes platform creation
}

// NewReservasBackend returns the pool/router adapter used by the reservation engine.
func NewReservasBackend(cp *ControlPlaneService) *ReservasBackend {
	return &ReservasBackend{cp: cp}
}

// Nodes lists every node; Healthy means routable for reservations.
func (b *ReservasBackend) Nodes() []reservas.NodeInfo {
	var out []reservas.NodeInfo
	b.cp.Pool.Range(func(h node.Hash, e *node.NodeEntry) bool {
		ip := e.GetEgressIP()
		pref := b.cp.Router.NodePref(h)
		ni := reservas.NodeInfo{
			Hash:               h.Hex(),
			Tag:                b.cp.Pool.ResolveNodeDisplayTag(h),
			IP:                 ip.String(),
			Healthy:            e.IsHealthy() && ip.IsValid() && !b.cp.Pool.IsNodeDisabled(h),
			Priority:           pref.Priority,
			Weight:             pref.Weight,
			Tipo:               b.cp.Pool.NodeTipo(pref.Tipo, h),
			Pool:               b.cp.Pool.NodePool(pref.Pool, h),
			FalhasConsecutivas: int(e.FailureCount.Load()),
		}
		if b.cp.Engine != nil {
			ni.Numero = b.cp.Engine.Numero(h.Hex())
		}
		if sub := b.cp.Pool.ResolveNodeSubscription(h); sub != nil {
			ni.Provedor = provedorDe(sub)
		}
		if ns := e.CircuitOpenSince.Load(); ns != 0 {
			ni.Desde = time.Unix(0, ns)
		}
		out = append(out, ni)
		return true
	})
	return out
}

// PoolExiste implements reservas.PoolChecker.
func (b *ReservasBackend) PoolExiste(nome string) bool {
	_, err := b.cp.Engine.GetPool(nome)
	return err == nil
}

func (b *ReservasBackend) platformID() (string, error) {
	if p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName); ok {
		return p.ID, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName); ok {
		return p.ID, nil
	}
	name := PublicaPlatformName
	resp, err := b.cp.CreatePlatform(CreatePlatformRequest{Name: &name})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// SetLease forces the sticky lease for conta onto nodeHash until expira.
func (b *ReservasBackend) SetLease(conta, nodeHash, ip string, expira time.Time) error {
	pid, err := b.platformID()
	if err != nil {
		return err
	}
	if conta == "" {
		return errors.New("conta vazia")
	}
	now := time.Now().UnixNano()
	return b.cp.Router.UpsertLease(model.Lease{
		PlatformID: pid, Account: conta, NodeHash: nodeHash, EgressIP: ip,
		CreatedAtNs: now, ExpiryNs: expira.UnixNano(), LastAccessedNs: now,
	})
}

// provedorDe is the subscription's free-text provider, falling back to its source type.
func provedorDe(sub *subscription.Subscription) string {
	if p := sub.Provedor(); p != "" {
		return p
	}
	return sub.SourceType()
}

// persistSub writes the subscription (with content) back to state.db.
func (b *ReservasBackend) persistSub(sub *subscription.Subscription, content string) error {
	proxy, relay := sub.ChainConfig()
	nord := sub.Nord()
	return b.cp.Engine.UpsertSubscription(model.Subscription{
		ID: sub.ID, Name: sub.Name(), SourceType: sub.SourceType(), URL: sub.URL(), Content: content,
		NordCountryID: nord.CountryID, NordMaxConnections: nord.MaxConnections,
		UpdateIntervalNs: sub.UpdateIntervalNs(), Enabled: sub.Enabled(),
		DefaultRoutingDisabled: sub.DefaultRoutingDisabled(), Tipo: sub.Tipo(), Pool: sub.Pool(), Provedor: sub.Provedor(),
		Ephemeral: sub.Ephemeral(), IncrementalAliveNodes: sub.IncrementalAliveNodes(),
		ChainProxy: proxy, ChainRelay: relay, EphemeralNodeEvictDelayNs: sub.EphemeralNodeEvictDelayNs(),
		CreatedAtNs: sub.CreatedAtNs, UpdatedAtNs: time.Now().UnixNano(),
	})
}

// nodeServer returns the "server" field of a sing-box outbound.
func nodeServer(raw []byte) string {
	var o struct {
		Server string `json:"server"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.Server
}

// TrocarIP points a NordVPN node at another recommended server keeping its
// tag (stable id), measures the new egress IP and moves leases (all platforms)
// and the routing preference to the new hash. The old tunnel is dropped before
// the new one is built (never above max_connections). Errors before the swap
// (e.g. the recommendations API) leave the old node untouched; a failed probe
// rolls back to the old server.
func (b *ReservasBackend) TrocarIP(hashHex string) (reservas.Troca, error) {
	cp := b.cp
	h, err := node.ParseHex(hashHex)
	if err != nil {
		return reservas.Troca{}, err
	}
	entry, ok := cp.Pool.GetEntry(h)
	sub := cp.Pool.ResolveNodeSubscription(h)
	if !ok || sub == nil || provedorDe(sub) != subscription.SourceTypeNordVPN {
		return reservas.Troca{}, errors.New("node não é de provedor nordvpn")
	}
	local := sub.SourceType() == subscription.SourceTypeLocal
	if !local && sub.SourceType() != subscription.SourceTypeNordVPN {
		return reservas.Troca{}, errors.New("troca de IP exige subscription nordvpn ou local")
	}
	managed, ok := sub.ManagedNodes().LoadNode(h)
	if !ok {
		return reservas.Troca{}, errors.New("node fora da lista gerenciada")
	}
	if cp.ProbeMgr == nil || cp.Scheduler == nil || cp.Scheduler.Fetcher == nil {
		return reservas.Troca{}, errors.New("probe/scheduler indisponível")
	}
	cfg := sub.Nord()
	if local {
		cfg = subscription.NordConfig{CountryID: subscription.NordCountryBrasil}
	}
	if cfg.MaxConnections < 1 {
		cfg.MaxConnections = subscription.NordDefaultMaxConnections
	}
	api, err := cp.Scheduler.Fetcher(subscription.NordRecommendationsURL(cfg))
	if err != nil {
		return reservas.Troca{}, fmt.Errorf("api nordvpn: %w", err)
	}
	used := map[string]bool{}
	cp.Pool.Range(func(_ node.Hash, e *node.NodeEntry) bool {
		used[nodeServer(e.RawOptions)] = true
		return true
	})
	pick, err := subscription.PickNordServer(api, used)
	if err != nil {
		return reservas.Troca{}, err
	}
	oldRaw := append([]byte(nil), entry.RawOptions...)
	var newRaw json.RawMessage
	var oldContent, newContent string
	if local {
		oldContent = sub.Content()
		newContent, _, newRaw, err = subscription.RetargetLocalContent(oldContent,
			func(r json.RawMessage) bool { return node.HashFromRawOptions(r) == h }, pick, os.Getenv(subscription.NordPrivateKeyEnv))
	} else {
		newRaw, err = subscription.NordRetarget(oldRaw, pick)
	}
	if err != nil {
		return reservas.Troca{}, err
	}
	newH := node.HashFromRawOptions(newRaw)
	oldIP, pref := entry.GetEgressIP(), cp.Router.NodePref(h)

	// O número fixo acompanha a saída: transferir antes do novo hash entrar no pool.
	if cp.Engine != nil {
		if err := cp.Engine.MoverNumero(h.Hex(), newH.Hex()); err != nil {
			log.Printf("reservas: mover numero %s -> %s: %v", h.Hex(), newH.Hex(), err)
		}
	}
	var persistErr error
	sub.WithOpLock(func() {
		if local {
			if persistErr = b.persistSub(sub, newContent); persistErr != nil {
				return
			}
			sub.SetContent(newContent)
		}
		mn := sub.ManagedNodes()
		mn.Delete(h)
		mn.StoreNode(newH, managed)
		cp.Pool.RemoveNodeFromSub(h, sub.ID)
		cp.Pool.AddNodeFromSub(newH, newRaw, sub.ID)
	})
	if persistErr != nil {
		if cp.Engine != nil {
			_ = cp.Engine.MoverNumero(newH.Hex(), h.Hex())
		}
		return reservas.Troca{}, fmt.Errorf("persistir conteúdo da subscription: %w", persistErr)
	}
	cp.Router.SetNodePref(newH, pref)
	if cp.Engine != nil {
		if err := cp.Engine.UpsertNodeRouting(state.NodeRouting{NodeHash: newH.Hex(), Priority: pref.Priority, Weight: pref.Weight, Tipo: pref.Tipo, Pool: pref.Pool}); err != nil {
			log.Printf("reservas: persistir pref %s: %v", newH.Hex(), err)
		}
	}

	res, err := cp.ProbeMgr.ProbeEgressSync(newH)
	if err == nil {
		_, err = netip.ParseAddr(res.EgressIP)
	}
	if err != nil {
		sub.WithOpLock(func() {
			if local {
				sub.SetContent(oldContent)
				if err := b.persistSub(sub, oldContent); err != nil {
					log.Printf("reservas: reverter conteúdo da subscription %s: %v", sub.ID, err)
				}
			}
			mn := sub.ManagedNodes()
			mn.Delete(newH)
			mn.StoreNode(h, managed)
			cp.Pool.RemoveNodeFromSub(newH, sub.ID)
			cp.Pool.AddNodeFromSub(h, oldRaw, sub.ID)
		})
		if cp.Engine != nil {
			_ = cp.Engine.MoverNumero(newH.Hex(), h.Hex())
		}
		return reservas.Troca{}, fmt.Errorf("túnel novo sem egress, revertido: %w", err)
	}
	newIP, _ := netip.ParseAddr(res.EgressIP)
	b.migrarLeases(h, newH, newIP)
	return reservas.Troca{
		HashAntigo: h.Hex(), HashNovo: newH.Hex(), IPAntigo: oldIP.String(), IPNovo: newIP.String(),
		ServidorAntigo: nodeServer(oldRaw), ServidorNovo: pick.Station,
	}, nil
}

// migrarLeases repoints every lease of every platform from old to novo.
func (b *ReservasBackend) migrarLeases(old, novo node.Hash, ip netip.Addr) {
	b.cp.Pool.RangePlatforms(func(p *platform.Platform) bool {
		type item struct {
			acc string
			l   routing.Lease
		}
		var items []item
		b.cp.Router.RangeLeases(p.ID, func(acc string, l routing.Lease) bool {
			if l.NodeHash == old {
				items = append(items, item{acc, l})
			}
			return true
		})
		for _, it := range items {
			if err := b.cp.Router.UpsertLease(model.Lease{
				PlatformID: p.ID, Account: it.acc, NodeHash: novo.Hex(), EgressIP: ip.String(),
				CreatedAtNs: it.l.CreatedAtNs, ExpiryNs: it.l.ExpiryNs, LastAccessedNs: it.l.LastAccessedNs,
			}); err != nil {
				log.Printf("reservas: migrar lease %s/%s: %v", p.ID, it.acc, err)
			}
		}
		return true
	})
}

// DelLease removes the lease of conta (no-op when absent).
func (b *ReservasBackend) DelLease(conta string) {
	if p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName); ok {
		b.cp.Router.DeleteLease(p.ID, conta)
	}
}
