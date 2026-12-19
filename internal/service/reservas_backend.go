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

	// Test seams for TrocarIP; nil means the real control-plane implementation.
	probeEgress func(node.Hash) (string, error)
	reconnect   func(node.Hash) bool
	sleep       func(time.Duration)
}

// Troca de IP: tentativas de probe por túnel e servidores distintos por troca.
var (
	trocaEsperas       = []time.Duration{3 * time.Second, 5 * time.Second, 8 * time.Second}
	trocaMaxServidores = 3
)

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

// nodeServer returns the server address of a sing-box WireGuard outbound/endpoint.
func nodeServer(raw []byte) string { return subscription.NordServerOf(raw) }

func (b *ReservasBackend) probeOnce(h node.Hash) (string, error) {
	if b.probeEgress != nil {
		return b.probeEgress(h)
	}
	res, err := b.cp.ProbeMgr.ProbeEgressSync(h)
	if err != nil {
		return "", err
	}
	return res.EgressIP, nil
}

// probeRetry probes the egress of h up to 1+len(trocaEsperas) times, waiting
// for the WireGuard handshake between attempts.
func (b *ReservasBackend) probeRetry(h node.Hash, servidor string) (netip.Addr, error) {
	var lastErr error
	total := len(trocaEsperas) + 1
	for i := 0; i < total; i++ {
		if i > 0 {
			if b.sleep != nil {
				b.sleep(trocaEsperas[i-1])
			} else {
				time.Sleep(trocaEsperas[i-1])
			}
		}
		ip, err := b.probeOnce(h)
		if err == nil {
			var addr netip.Addr
			if addr, err = netip.ParseAddr(ip); err == nil {
				return addr, nil
			}
		}
		lastErr = err
		log.Printf("reservas: trocar-ip node=%s servidor=%s probe %d/%d falhou: %v", h.Hex(), servidor, i+1, total, err)
	}
	return netip.Addr{}, lastErr
}

// egressDeOutro reports whether ip is the egress of a pool node other than self.
func (b *ReservasBackend) egressDeOutro(self node.Hash, ip netip.Addr) (string, bool) {
	var tag string
	b.cp.Pool.Range(func(h node.Hash, e *node.NodeEntry) bool {
		if h != self && e.GetEgressIP() == ip {
			tag = b.cp.Pool.ResolveNodeDisplayTag(h)
			return false
		}
		return true
	})
	return tag, tag != ""
}

// snapshotLeases copies every lease (all platforms) pointing at h.
func (b *ReservasBackend) snapshotLeases(h node.Hash) []model.Lease {
	var out []model.Lease
	b.cp.Pool.RangePlatforms(func(p *platform.Platform) bool {
		b.cp.Router.RangeLeases(p.ID, func(acc string, l routing.Lease) bool {
			if l.NodeHash == h {
				out = append(out, model.Lease{PlatformID: p.ID, Account: acc, NodeHash: h.Hex(), EgressIP: l.EgressIP.String(),
					CreatedAtNs: l.CreatedAtNs, ExpiryNs: l.ExpiryNs, LastAccessedNs: l.LastAccessedNs})
			}
			return true
		})
		return true
	})
	return out
}

// TrocarIP points a NordVPN node at another recommended server keeping its
// tag (stable id), measures the new egress IP and moves leases (all platforms)
// and the routing preference to the new hash. The old tunnel is dropped before
// the new one is built (never above max_connections). Errors before the swap
// (e.g. the recommendations API) leave the old node untouched. After the swap
// the egress probe is retried (WireGuard handshake); if it keeps failing the
// next recommended server is tried (up to trocaMaxServidores). When all fail
// the old server is restored, reconnected and re-probed before the error returns.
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
	if (b.probeEgress == nil && cp.ProbeMgr == nil) || cp.Scheduler == nil || cp.Scheduler.Fetcher == nil {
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
	picks, err := subscription.PickNordServers(api, used, trocaMaxServidores)
	if err != nil {
		return reservas.Troca{}, err
	}
	oldRaw := append([]byte(nil), entry.RawOptions...)
	oldContent := sub.Content()
	oldIP, pref := entry.GetEgressIP(), cp.Router.NodePref(h)
	oldLeases := b.snapshotLeases(h)

	cur := h // hash currently installed in the pool
	var lastErr error
	for i, pick := range picks {
		var newRaw json.RawMessage
		var newContent string
		if local {
			newContent, _, newRaw, err = subscription.RetargetLocalContent(oldContent,
				func(r json.RawMessage) bool { return node.HashFromRawOptions(r) == h }, pick, os.Getenv(subscription.NordPrivateKeyEnv))
		} else {
			newRaw, err = subscription.NordRetarget(oldRaw, pick)
		}
		if err != nil {
			lastErr = err
			if cur == h {
				return reservas.Troca{}, err
			}
			break
		}
		newH := node.HashFromRawOptions(newRaw)
		log.Printf("reservas: trocar-ip %s tentativa %d/%d servidor %s -> %s", h.Hex(), i+1, len(picks), nodeServer(oldRaw), pick.Station)
		if perr := b.instalar(sub, local, cur, newH, newRaw, newContent, managed, pref); perr != nil {
			if cur == h {
				return reservas.Troca{}, perr
			}
			lastErr = perr
			break
		}
		cur = newH
		newIP, perr := b.probeRetry(newH, pick.Station)
		if perr == nil {
			if outro, dup := b.egressDeOutro(newH, newIP); dup {
				lastErr = fmt.Errorf("servidor %s sai pelo IP %s, já usado pela saída %s", pick.Station, newIP, outro)
				log.Printf("reservas: trocar-ip %s %v", h.Hex(), lastErr)
				continue
			}
			b.migrarLeases(h, newH, newIP)
			if b.probeEgress == nil { // produção; nos testes o probe é injetado
				b.cp.PovoarIPsVistos(newH)
			}
			return reservas.Troca{
				HashAntigo: h.Hex(), HashNovo: newH.Hex(), IPAntigo: oldIP.String(), IPNovo: newIP.String(),
				ServidorAntigo: nodeServer(oldRaw), ServidorNovo: pick.Station,
			}, nil
		}
		lastErr = perr
	}

	// Rollback: restore the old server, force a reconnect and wait for its egress.
	if rerr := b.instalar(sub, local, cur, h, oldRaw, oldContent, managed, pref); rerr != nil {
		log.Printf("reservas: trocar-ip %s rollback: %v", h.Hex(), rerr)
	}
	rec := b.reconnect
	if rec == nil && cp.Reconnect != nil {
		rec = cp.Reconnect
	}
	if rec == nil || !rec(h) {
		log.Printf("reservas: trocar-ip %s rollback: reconnect do node antigo falhou", h.Hex())
	}
	if ip, rerr := b.probeRetry(h, nodeServer(oldRaw)); rerr != nil {
		log.Printf("reservas: trocar-ip %s rollback: node antigo sem egress: %v", h.Hex(), rerr)
	} else {
		for _, l := range oldLeases {
			l.EgressIP = ip.String()
			if err := cp.Router.UpsertLease(l); err != nil {
				log.Printf("reservas: trocar-ip %s religar lease %s/%s: %v", h.Hex(), l.PlatformID, l.Account, err)
			}
		}
	}
	return reservas.Troca{}, fmt.Errorf("túnel novo sem egress, revertido: %w", lastErr)
}

// instalar replaces node hash from by to (rawTo/content) in the subscription
// and pool, carrying the fixed number, managed entry and routing preference.
func (b *ReservasBackend) instalar(sub *subscription.Subscription, local bool, from, to node.Hash, rawTo json.RawMessage, content string, managed subscription.ManagedNode, pref routing.NodePref) error {
	cp := b.cp
	if from == to {
		return nil
	}
	// O número fixo acompanha a saída: transferir antes do novo hash entrar no pool.
	if cp.Engine != nil {
		if err := cp.Engine.MoverNumero(from.Hex(), to.Hex()); err != nil {
			log.Printf("reservas: mover numero %s -> %s: %v", from.Hex(), to.Hex(), err)
		}
	}
	var persistErr error
	sub.WithOpLock(func() {
		if local {
			if persistErr = b.persistSub(sub, content); persistErr != nil {
				return
			}
			sub.SetContent(content)
		}
		mn := sub.ManagedNodes()
		mn.Delete(from)
		mn.StoreNode(to, managed)
		cp.Pool.RemoveNodeFromSub(from, sub.ID)
		cp.Pool.AddNodeFromSub(to, rawTo, sub.ID)
	})
	if persistErr != nil {
		if cp.Engine != nil {
			_ = cp.Engine.MoverNumero(to.Hex(), from.Hex())
		}
		return fmt.Errorf("persistir conteúdo da subscription: %w", persistErr)
	}
	cp.Router.SetNodePref(to, pref)
	if cp.Engine != nil {
		if err := cp.Engine.UpsertNodeRouting(state.NodeRouting{NodeHash: to.Hex(), Priority: pref.Priority, Weight: pref.Weight, Tipo: pref.Tipo, Pool: pref.Pool}); err != nil {
			log.Printf("reservas: persistir pref %s: %v", to.Hex(), err)
		}
	}
	return nil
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

// LeaseNode returns the node hash the lease of conta points at.
func (b *ReservasBackend) LeaseNode(conta string) (string, bool) {
	p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName)
	if !ok {
		return "", false
	}
	l := b.cp.Router.ReadLease(model.LeaseKey{PlatformID: p.ID, Account: conta})
	if l == nil {
		return "", false
	}
	return l.NodeHash, true
}

// DelLease removes the lease of conta (no-op when absent).
func (b *ReservasBackend) DelLease(conta string) {
	if p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName); ok {
		b.cp.Router.DeleteLease(p.ID, conta)
	}
}
