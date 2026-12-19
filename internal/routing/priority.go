package routing

import (
	"math/rand/v2"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/platform"
)

// Default SRV/MX-style routing preference: lower Priority is preferred;
// inside one priority, nodes are drawn proportionally to Weight.
const (
	DefaultPriority = 10
	DefaultWeight   = 1
)

// NodePref is the per-node routing preference.
type NodePref struct {
	Priority int
	Weight   int
	Tipo     string // override; "" = herda da subscription
	Pool     string // override; "" = herda da subscription
}

// SetNodePref stores the preference for a node (defaults are stored as-is).
func (r *Router) SetNodePref(h node.Hash, p NodePref) {
	r.prefs.Store(h, p)
}

// RangeNodePref iterates the stored preferences.
func (r *Router) RangeNodePref(fn func(node.Hash, NodePref) bool) {
	r.prefs.Range(fn)
}

// NodePref returns the node preference, or the defaults when unset.
func (r *Router) NodePref(h node.Hash) NodePref {
	if p, ok := r.prefs.Load(h); ok {
		return p
	}
	return NodePref{Priority: DefaultPriority, Weight: DefaultWeight}
}

// weightedSet holds the lowest-priority candidates with cumulative weights.
type weightedSet struct {
	hashes []node.Hash
	cum    []int
	// uneven is true when weights differ; the draw is then purely
	// weight-proportional (P2C would distort the ratio).
	uneven bool
}

func (s *weightedSet) pick(rng *rand.Rand) node.Hash {
	x := rng.IntN(s.cum[len(s.cum)-1])
	lo, hi := 0, len(s.cum)-1
	for lo < hi {
		mid := (lo + hi) / 2
		if s.cum[mid] > x {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return s.hashes[lo]
}

// candidates returns the lowest-priority subset of the platform view, or nil
// when no preference is configured (fast path: plain random pick).
// The view already contains only nodes that pass health/region filters, so a
// fully unavailable priority level falls through to the next one naturally.
func (r *Router) candidates(plat *platform.Platform) *weightedSet {
	if r.prefs.Size() == 0 {
		return nil
	}
	var set weightedSet
	best, total := 0, 0
	plat.View().Range(func(h node.Hash) bool {
		p := r.NodePref(h)
		if len(set.hashes) == 0 || p.Priority < best {
			best, total = p.Priority, 0
			set.hashes, set.cum = set.hashes[:0], set.cum[:0]
		} else if p.Priority > best {
			return true
		}
		total += p.Weight
		set.hashes = append(set.hashes, h)
		set.cum = append(set.cum, total)
		return true
	})
	if len(set.hashes) == 0 {
		return nil
	}
	for i, c := range set.cum {
		prev := 0
		if i > 0 {
			prev = set.cum[i-1]
		}
		if c-prev != set.cum[0] {
			set.uneven = true
			break
		}
	}
	return &set
}
