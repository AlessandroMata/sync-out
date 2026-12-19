package service

import (
	"encoding/json"
	"github.com/Resinat/Resin/internal/nodestats"
	"strconv"
	"strings"
	"time"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/probe"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
)

// ------------------------------------------------------------------
// Nodes
// ------------------------------------------------------------------

// NodeFilters holds query filters for listing nodes.
type NodeFilters struct {
	PlatformID     *string
	SubscriptionID *string
	Enabled        *bool
	Region         *string
	CircuitOpen    *bool
	HasOutbound    *bool
	EgressIP       *string
	ProbedSince    *time.Time
	TagKeyword     *string
	Pool           *string // nome do pool efetivo
}

// ListNodes returns nodes from the pool with optional filters.
func (s *ControlPlaneService) ListNodes(filters NodeFilters) ([]NodeSummary, error) {
	var subLookup node.SubLookupFunc
	if s != nil && s.Pool != nil {
		subLookup = s.Pool.MakeSubLookup()
	}

	// If platform_id filter, get the platform view.
	var platformView map[node.Hash]struct{}
	if filters.PlatformID != nil {
		plat, ok := s.Pool.GetPlatform(*filters.PlatformID)
		if !ok {
			return nil, notFound("platform not found")
		}
		platformView = make(map[node.Hash]struct{}, plat.View().Size())
		plat.View().Range(func(h node.Hash) bool {
			platformView[h] = struct{}{}
			return true
		})
	}

	var subNodes map[node.Hash]struct{}
	if filters.SubscriptionID != nil {
		sub := s.SubMgr.Lookup(*filters.SubscriptionID)
		if sub == nil {
			return nil, notFound("subscription not found")
		}
		subNodes = make(map[node.Hash]struct{})
		sub.ManagedNodes().RangeNodes(func(h node.Hash, managed subscription.ManagedNode) bool {
			if managed.Evicted {
				return true
			}
			subNodes[h] = struct{}{}
			return true
		})
	}

	var result []NodeSummary
	appendIfMatched := func(h node.Hash, entry *node.NodeEntry) {
		if !s.nodeEntryMatchesFilters(entry, filters, subLookup) {
			return
		}
		result = append(result, s.nodeEntryToSummary(h, entry))
	}

	appendIfMatchedHash := func(h node.Hash) {
		entry, ok := s.Pool.GetEntry(h)
		if !ok {
			return
		}
		appendIfMatched(h, entry)
	}

	switch {
	case platformView != nil && subNodes != nil:
		// Iterate the smaller candidate set, then intersect by membership.
		if len(platformView) <= len(subNodes) {
			for h := range platformView {
				if _, ok := subNodes[h]; !ok {
					continue
				}
				appendIfMatchedHash(h)
			}
		} else {
			for h := range subNodes {
				if _, ok := platformView[h]; !ok {
					continue
				}
				appendIfMatchedHash(h)
			}
		}
	case platformView != nil:
		for h := range platformView {
			appendIfMatchedHash(h)
		}
	case subNodes != nil:
		for h := range subNodes {
			appendIfMatchedHash(h)
		}
	default:
		s.Pool.Range(func(h node.Hash, entry *node.NodeEntry) bool {
			appendIfMatched(h, entry)
			return true
		})
	}

	if result == nil {
		result = []NodeSummary{}
	}
	return result, nil
}

func (s *ControlPlaneService) nodeEntryMatchesFilters(
	entry *node.NodeEntry,
	filters NodeFilters,
	subLookup node.SubLookupFunc,
) bool {
	// Enabled/disabled filter.
	if filters.Enabled != nil {
		enabled := true
		if subLookup != nil {
			enabled = entry.HasEnabledSubscription(subLookup)
		}
		if enabled != *filters.Enabled {
			return false
		}
	}

	// Node tag fuzzy search filter.
	if filters.TagKeyword != nil {
		keyword := strings.ToLower(strings.TrimSpace(*filters.TagKeyword))
		if keyword != "" {
			// Busca por número fixo ("12" ou "#12").
			matched := false
			if n, err := strconv.Atoi(strings.TrimPrefix(keyword, "#")); err == nil && s.Engine != nil {
				matched = s.Engine.Numero(entry.Hash.Hex()) == n
			}
			for _, subID := range entry.SubscriptionIDs() {
				if matched {
					break
				}
				sub := s.SubMgr.Lookup(subID)
				if sub == nil {
					continue
				}
				managed, ok := sub.ManagedNodes().LoadNode(entry.Hash)
				if !ok {
					continue
				}
				tags := managed.Tags
				for _, tag := range tags {
					displayTag := sub.Name() + "/" + tag
					if strings.Contains(strings.ToLower(displayTag), keyword) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if !matched {
				return false
			}
		}
	}

	if filters.Pool != nil {
		override := ""
		if s.Router != nil {
			override = s.Router.NodePref(entry.Hash).Pool
		}
		if s.Pool.NodePool(override, entry.Hash) != *filters.Pool {
			return false
		}
	}

	// Region filter.
	if filters.Region != nil {
		region := entry.GetRegion(nil)
		if s.GeoIP != nil {
			region = entry.GetRegion(s.GeoIP.Lookup)
		}
		if region == "" || region != *filters.Region {
			return false
		}
	}
	// Circuit open filter.
	if filters.CircuitOpen != nil {
		if entry.IsCircuitOpen() != *filters.CircuitOpen {
			return false
		}
	}
	// Has outbound filter.
	if filters.HasOutbound != nil {
		if entry.HasOutbound() != *filters.HasOutbound {
			return false
		}
	}
	// Egress IP filter.
	if filters.EgressIP != nil {
		egressIP := entry.GetEgressIP()
		if !egressIP.IsValid() || egressIP.String() != *filters.EgressIP {
			return false
		}
	}
	// Probed since filter.
	if filters.ProbedSince != nil {
		lastUpdate := entry.LastLatencyProbeAttempt.Load()
		if lastUpdate < filters.ProbedSince.UnixNano() {
			return false
		}
	}
	return true
}

// GetNode returns a single node by hash.
func (s *ControlPlaneService) GetNode(hashStr string) (*NodeSummary, error) {
	h, err := node.ParseHex(hashStr)
	if err != nil {
		return nil, invalidArg("node_hash: invalid format")
	}
	entry, ok := s.Pool.GetEntry(h)
	if !ok {
		return nil, notFound("node not found")
	}
	ns := s.nodeEntryToSummary(h, entry)
	ns.Serie24h = nodestats.FalhasGlobal.Serie(h.Hex())
	return &ns, nil
}

// ProbeEgress triggers a synchronous egress probe and returns results.
func (s *ControlPlaneService) ProbeEgress(hashStr string) (*probe.EgressProbeResult, error) {
	h, err := node.ParseHex(hashStr)
	if err != nil {
		return nil, invalidArg("node_hash: invalid format")
	}
	entry, ok := s.Pool.GetEntry(h)
	if !ok {
		return nil, notFound("node not found")
	}
	result, err := s.ProbeMgr.ProbeEgressSync(h)
	if err != nil {
		return nil, internal("egress probe failed", err)
	}
	result.Region = entry.GetRegion(nil)
	if s.GeoIP != nil {
		result.Region = entry.GetRegion(s.GeoIP.Lookup)
	}
	return result, nil
}

// ReconnectNode tears down and rebuilds one node outbound, then probes its egress.
func (s *ControlPlaneService) ReconnectNode(hashStr string) (*probe.EgressProbeResult, error) {
	h, err := node.ParseHex(hashStr)
	if err != nil {
		return nil, invalidArg("node_hash: invalid format")
	}
	if _, ok := s.Pool.GetEntry(h); !ok {
		return nil, notFound("node not found")
	}
	if s.Reconnect == nil || !s.Reconnect(h) {
		return nil, internal("reconnect failed", nil)
	}
	res, err := s.ProbeEgress(hashStr)
	s.PovoarIPsVistos(h)
	return res, err
}

// Povoamento de ips_vistos: as estações NordVPN saem por mais de um IP, então
// após (re)conectar ou trocar IP medimos mais ipsVistosProbes vezes, espaçadas.
var (
	ipsVistosProbes = 3
	ipsVistosEspera = 20 * time.Second
)

// PovoarIPsVistos agenda (em background) os probes extras de egress de h.
func (s *ControlPlaneService) PovoarIPsVistos(h node.Hash) {
	if s.ProbeMgr == nil {
		return
	}
	go func() {
		for i := 0; i < ipsVistosProbes; i++ {
			time.Sleep(ipsVistosEspera)
			if _, err := s.ProbeMgr.ProbeEgressSync(h); err != nil {
				return // node removido ou sem egress: nada a povoar
			}
		}
	}()
}

// ReconnectAll tears down and rebuilds every node outbound and queues an egress probe for
// each one. Returns how many nodes were reconnected.
func (s *ControlPlaneService) ReconnectAll() int {
	if s.Reconnect == nil {
		return 0
	}
	n := 0
	s.Pool.RangeNodes(func(h node.Hash, _ *node.NodeEntry) bool {
		if s.Reconnect(h) {
			s.ProbeMgr.TriggerImmediateEgressProbe(h)
			n++
		}
		return true
	})
	return n
}

// ProbeLatency triggers a synchronous latency probe and returns results.
func (s *ControlPlaneService) ProbeLatency(hashStr string) (*probe.LatencyProbeResult, error) {
	h, err := node.ParseHex(hashStr)
	if err != nil {
		return nil, invalidArg("node_hash: invalid format")
	}
	if _, ok := s.Pool.GetEntry(h); !ok {
		return nil, notFound("node not found")
	}
	result, err := s.ProbeMgr.ProbeLatencySync(h)
	if err != nil {
		return nil, internal("latency probe failed", err)
	}
	return result, nil
}

// UpdateNode patches the routing priority (0..65535, lower preferred) and
// weight (1..1000) of one node and persists them by node hash.
func (s *ControlPlaneService) UpdateNode(hashStr string, patchJSON json.RawMessage) (*NodeSummary, error) {
	h, err := node.ParseHex(hashStr)
	if err != nil {
		return nil, invalidArg("node_hash: invalid format")
	}
	entry, ok := s.Pool.GetEntry(h)
	if !ok {
		return nil, notFound("node not found")
	}
	patch, perr := parseMergePatch(patchJSON)
	if perr != nil {
		return nil, perr
	}
	if verr := patch.validateFields(map[string]bool{"priority": true, "weight": true, "tipo": true, "pool": true}, func(f string) string { return "unknown field: " + f }); verr != nil {
		return nil, verr
	}
	pref := s.Router.NodePref(h)
	if v, ok, e := patch.optionalInt("priority"); e != nil {
		return nil, e
	} else if ok {
		if v < 0 || v > 65535 {
			return nil, invalidArg("priority: must be between 0 and 65535")
		}
		pref.Priority = v
	}
	if v, ok, e := patch.optionalInt("weight"); e != nil {
		return nil, e
	} else if ok {
		if v < 1 || v > 1000 {
			return nil, invalidArg("weight: must be between 1 and 1000")
		}
		pref.Weight = v
	}
	if v, ok, e := patch.optionalString("tipo"); e != nil {
		return nil, e
	} else if ok {
		if v != "" && !model.TipoValido(v) {
			return nil, invalidArg("tipo: must be vpn, datacenter, residencial or isp")
		}
		pref.Tipo = v
	}
	if v, ok, e := patch.optionalString("pool"); e != nil {
		return nil, e
	} else if ok {
		if err := s.validarPool(v); err != nil {
			return nil, err
		}
		pref.Pool = v
	}
	if err := s.Engine.UpsertNodeRouting(state.NodeRouting{NodeHash: h.Hex(), Priority: pref.Priority, Weight: pref.Weight, Tipo: pref.Tipo, Pool: pref.Pool}); err != nil {
		return nil, internal("persist node routing", err)
	}
	s.Router.SetNodePref(h, pref)
	ns := s.nodeEntryToSummary(h, entry)
	return &ns, nil
}
