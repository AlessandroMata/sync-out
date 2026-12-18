package service

import (
	"errors"
	"sync"
	"time"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/reservas"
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
			Hash:     h.Hex(),
			Tag:      b.cp.Pool.ResolveNodeDisplayTag(h),
			IP:       ip.String(),
			Healthy:  e.IsHealthy() && ip.IsValid() && !b.cp.Pool.IsNodeDisabled(h),
			Priority: pref.Priority,
			Weight:   pref.Weight,
			Tipo:     b.cp.Pool.NodeTipo(pref.Tipo, h),
		}
		if sub := b.cp.Pool.ResolveNodeSubscription(h); sub != nil {
			ni.Provedor = sub.SourceType()
		}
		if ns := e.CircuitOpenSince.Load(); ns != 0 {
			ni.Desde = time.Unix(0, ns)
		}
		out = append(out, ni)
		return true
	})
	return out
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

// DelLease removes the lease of conta (no-op when absent).
func (b *ReservasBackend) DelLease(conta string) {
	if p, ok := b.cp.Pool.GetPlatformByName(PublicaPlatformName); ok {
		b.cp.Router.DeleteLease(p.ID, conta)
	}
}
