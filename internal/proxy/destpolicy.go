package proxy

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Resinat/Resin/internal/model"
)

// Destination rule actions.
const (
	DestActionPool   = "pool"
	DestActionDirect = "direto"
	DestActionBlock  = "bloquear"
)

// MaxRecentBlocks is the size of the in-memory block decision log.
const MaxRecentBlocks = 200

// ValidDestAction reports whether action is a known destination action.
func ValidDestAction(action string) bool {
	return action == DestActionPool || action == DestActionDirect || action == DestActionBlock
}

// ErrDestinationBlocked is returned when a destination rule blocks the target.
var ErrDestinationBlocked = &ProxyError{
	HTTPCode:   403,
	ResinError: "DESTINATION_BLOCKED",
	Message:    "Destination blocked by firewall rule",
}

// BlockedDecision is one recorded block decision.
type BlockedDecision struct {
	Host   string    `json:"host"`
	Port   int       `json:"porta"`
	Origin string    `json:"origem"`
	Time   time.Time `json:"hora"`
	RuleID string    `json:"regra_id,omitempty"`
}

type compiledDestRule struct {
	id     string
	rule   targetBypassRule
	ports  []int
	action string
	hits   *atomic.Int64
}

type destSnapshot struct {
	rules         []compiledDestRule
	defaultAction string
}

// DestPolicy evaluates ordered destination rules. A nil or unset policy
// behaves as "everything goes through the pool".
type DestPolicy struct {
	snap atomic.Pointer[destSnapshot]

	mu     sync.Mutex
	hits   map[string]*atomic.Int64 // survives Set() for rules that keep their id
	recent []BlockedDecision        // ring buffer, newest last
}

func NewDestPolicy() *DestPolicy {
	return &DestPolicy{hits: make(map[string]*atomic.Int64)}
}

// ValidateDestRule checks one rule; used by the service before applying.
func ValidateDestRule(rule model.DestRule) string {
	if strings.TrimSpace(rule.Pattern) == "" {
		return "destino: must not be empty"
	}
	if _, ok := compileTargetBypassRule(rule.Pattern); !ok {
		return "destino: invalid"
	}
	if !ValidDestAction(rule.Action) {
		return "acao: must be pool, direto or bloquear"
	}
	for _, p := range rule.Ports {
		if p < 1 || p > 65535 {
			return "portas: must be between 1 and 65535"
		}
	}
	return ""
}

// Set atomically replaces the rule list and default action. Invalid entries
// must have been rejected by ValidateDestRule beforehand.
func (p *DestPolicy) Set(rules []model.DestRule, defaultAction string) {
	if p == nil {
		return
	}
	if !ValidDestAction(defaultAction) {
		defaultAction = DestActionPool
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make(map[string]*atomic.Int64, len(rules))
	snap := &destSnapshot{defaultAction: defaultAction}
	for _, r := range rules {
		compiled, ok := compileTargetBypassRule(r.Pattern)
		if !ok {
			continue
		}
		counter := p.hits[r.ID]
		if counter == nil {
			counter = &atomic.Int64{}
		}
		next[r.ID] = counter
		snap.rules = append(snap.rules, compiledDestRule{
			id: r.ID, rule: compiled, ports: r.Ports, action: r.Action, hits: counter,
		})
	}
	p.hits = next
	p.snap.Store(snap)
}

// DefaultAction returns the action applied when no rule matches.
func (p *DestPolicy) DefaultAction() string {
	if p == nil {
		return DestActionPool
	}
	if s := p.snap.Load(); s != nil {
		return s.defaultAction
	}
	return DestActionPool
}

// Hits returns the hit count of a rule.
func (p *DestPolicy) Hits(id string) int64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.hits[id]; c != nil {
		return c.Load()
	}
	return 0
}

// RecentBlocks returns the last block decisions, newest first.
func (p *DestPolicy) RecentBlocks() []BlockedDecision {
	if p == nil {
		return []BlockedDecision{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]BlockedDecision, 0, len(p.recent))
	for i := len(p.recent) - 1; i >= 0; i-- {
		out = append(out, p.recent[i])
	}
	return out
}

// Decide returns the action for target (host, host:port or URL host). When the
// target has no port, defaultPort is used. origin is the client address.
// Blocks are logged and rule hits counted.
func (p *DestPolicy) Decide(target string, defaultPort int, origin string) string {
	if p == nil {
		return DestActionPool
	}
	snap := p.snap.Load()
	if snap == nil {
		return DestActionPool
	}
	host := strings.ToLower(targetHostForBypass(target))
	if host == "" {
		return snap.defaultAction
	}
	port := targetPort(target, defaultPort)
	addr, hasAddr := parseAddrForBypass(host)

	action, ruleID := snap.defaultAction, ""
	for i := range snap.rules {
		r := &snap.rules[i]
		if !r.matches(host, addr, hasAddr, port) {
			continue
		}
		r.hits.Add(1)
		action, ruleID = r.action, r.id
		break
	}
	if action == DestActionBlock {
		p.recordBlock(BlockedDecision{Host: host, Port: port, Origin: origin, Time: time.Now(), RuleID: ruleID})
	}
	return action
}

func (r *compiledDestRule) matches(host string, addr netip.Addr, hasAddr bool, port int) bool {
	if len(r.ports) > 0 {
		found := false
		for _, p := range r.ports {
			if p == port {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return r.rule.matches(host, addr, hasAddr)
}

func (p *DestPolicy) recordBlock(d BlockedDecision) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.recent) >= MaxRecentBlocks {
		copy(p.recent, p.recent[1:])
		p.recent = p.recent[:MaxRecentBlocks-1]
	}
	p.recent = append(p.recent, d)
}

func targetPort(target string, defaultPort int) int {
	target = strings.TrimSpace(target)
	if i := strings.Index(target, "://"); i >= 0 {
		target = target[i+3:]
	}
	if _, portStr, err := net.SplitHostPort(target); err == nil {
		if n, convErr := strconv.Atoi(portStr); convErr == nil {
			return n
		}
	}
	return defaultPort
}
