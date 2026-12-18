package nodestats

import (
	"testing"

	"github.com/Resinat/Resin/internal/node"
)

func TestSnapshotUnknownNodeIsZero(t *testing.T) {
	var h node.Hash
	h[0] = 0xEE
	if a, rx, tx := Snapshot(h); a != 0 || rx != 0 || tx != 0 {
		t.Fatalf("expected zeros, got %d %d %d", a, rx, tx)
	}
}

func TestActiveCountsOpenConnections(t *testing.T) {
	var h node.Hash
	h[0] = 0x01
	c := For(h)
	c.Active.Add(2)
	c.Active.Add(-1)
	if a, _, _ := Snapshot(h); a != 1 {
		t.Fatalf("expected 1 active connection, got %d", a)
	}
	if For(h) != c {
		t.Fatal("expected the same counters for the same node")
	}
}
