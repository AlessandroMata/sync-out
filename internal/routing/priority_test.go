package routing

import (
	"fmt"
	"math"
	"testing"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/platform"
)

type prioFixture struct {
	pool   *routerTestPool
	plat   *platform.Platform
	router *Router
	hashes []node.Hash
}

func newPrioFixture(t *testing.T, n int) *prioFixture {
	t.Helper()
	pool := newRouterTestPool()
	plat := platform.NewPlatform("plat-prio", "Plat-Prio", nil, nil)
	pool.addPlatform(plat)
	f := &prioFixture{pool: pool, plat: plat, router: newTestRouter(pool, nil)}
	for i := 0; i < n; i++ {
		h, e := newRoutableEntry(t, fmt.Sprintf(`{"id":"prio-%d"}`, i), fmt.Sprintf("203.0.113.%d", i+1))
		pool.addEntry(h, e)
		f.hashes = append(f.hashes, h)
	}
	pool.rebuildPlatformView(plat)
	return f
}

func (f *prioFixture) pick(t *testing.T) node.Hash {
	t.Helper()
	h, _, _, err := f.router.selectLiveRandomRoute(f.plat, NewIPLoadStats(), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPriorityOnlyLowestIsChosen(t *testing.T) {
	f := newPrioFixture(t, 4)
	f.router.SetNodePref(f.hashes[0], NodePref{Priority: 20, Weight: 1})
	f.router.SetNodePref(f.hashes[1], NodePref{Priority: 5, Weight: 1})
	f.router.SetNodePref(f.hashes[2], NodePref{Priority: 5, Weight: 1})
	// hashes[3] keeps default priority 10.
	for i := 0; i < 500; i++ {
		if h := f.pick(t); h != f.hashes[1] && h != f.hashes[2] {
			t.Fatalf("picked node outside lowest priority: %s", h.Hex())
		}
	}
}

func TestPriorityFallsBackWhenLowestUnavailable(t *testing.T) {
	f := newPrioFixture(t, 3)
	f.router.SetNodePref(f.hashes[0], NodePref{Priority: 1, Weight: 1})
	f.router.SetNodePref(f.hashes[1], NodePref{Priority: 2, Weight: 1})
	f.router.SetNodePref(f.hashes[2], NodePref{Priority: 3, Weight: 1})

	f.pool.removeEntry(f.hashes[0]) // priority 1 becomes unavailable
	f.pool.rebuildPlatformView(f.plat)
	for i := 0; i < 100; i++ {
		if h := f.pick(t); h != f.hashes[1] {
			t.Fatalf("want priority 2 node, got %s", h.Hex())
		}
	}
	f.pool.removeEntry(f.hashes[1])
	f.pool.rebuildPlatformView(f.plat)
	if h := f.pick(t); h != f.hashes[2] {
		t.Fatalf("want priority 3 node, got %s", h.Hex())
	}
}

func TestWeightDistribution(t *testing.T) {
	f := newPrioFixture(t, 2)
	f.router.SetNodePref(f.hashes[0], NodePref{Priority: 10, Weight: 3})
	f.router.SetNodePref(f.hashes[1], NodePref{Priority: 10, Weight: 1})
	const n = 4000
	count := 0
	for i := 0; i < n; i++ {
		if f.pick(t) == f.hashes[0] {
			count++
		}
	}
	if got := float64(count) / n; math.Abs(got-0.75) > 0.10 {
		t.Fatalf("heavy node share %.3f, want ~0.75", got)
	}
}

func TestNodePrefDefaults(t *testing.T) {
	f := newPrioFixture(t, 1)
	if p := f.router.NodePref(f.hashes[0]); p.Priority != DefaultPriority || p.Weight != DefaultWeight {
		t.Fatalf("unexpected defaults: %+v", p)
	}
}
