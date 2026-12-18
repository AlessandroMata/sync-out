// Package nodestats keeps live per-node counters: open outbound connections
// and traffic rate. Shown in the Nodes page next to each node.
package nodestats

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/Resinat/Resin/internal/node"
)

// sampleInterval is how often byte totals are turned into a rate.
const sampleInterval = 2 * time.Second

// Counters holds the live numbers of one node.
type Counters struct {
	Active atomic.Int64 // open outbound connections
	Rx     atomic.Int64 // bytes read from upstream (total)
	Tx     atomic.Int64 // bytes written to upstream (total)

	rxBps, txBps   atomic.Int64
	lastRx, lastTx int64 // touched only by the sampler goroutine
}

var (
	all       sync.Map // node.Hash -> *Counters
	startOnce sync.Once
)

// For returns the counters of a node, creating them on first use.
func For(h node.Hash) *Counters {
	startOnce.Do(func() { go sample() })
	if c, ok := all.Load(h); ok {
		return c.(*Counters)
	}
	c, _ := all.LoadOrStore(h, &Counters{})
	return c.(*Counters)
}

// Snapshot returns open connections and bytes per second (down, up) of a node.
func Snapshot(h node.Hash) (active, rxBps, txBps int64) {
	v, ok := all.Load(h)
	if !ok {
		return 0, 0, 0
	}
	c := v.(*Counters)
	return c.Active.Load(), c.rxBps.Load(), c.txBps.Load()
}

func sample() {
	t := time.NewTicker(sampleInterval)
	defer t.Stop()
	secs := int64(sampleInterval / time.Second)
	for range t.C {
		all.Range(func(_, v any) bool {
			c := v.(*Counters)
			rx, tx := c.Rx.Load(), c.Tx.Load()
			c.rxBps.Store((rx - c.lastRx) / secs)
			c.txBps.Store((tx - c.lastTx) / secs)
			c.lastRx, c.lastTx = rx, tx
			return true
		})
	}
}
