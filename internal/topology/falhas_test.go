package topology

import (
	"errors"
	"testing"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/nodestats"
	"github.com/Resinat/Resin/internal/routing"
)

func TestFalhas_ConsecutivasZeramMas24hNao(t *testing.T) {
	nodestats.FalhasGlobal = nodestats.NewFalhas()
	pool, subMgr := newHealthTestPool(100)
	h := addTestNode(pool, subMgr.Lookup("s1"), `{"type":"ss","n":"falhas"}`)
	e, _ := pool.GetEntry(h)
	v := e.RoutingVersion()
	ok, bad := true, false

	pool.ApplyFeedback(h, v, node.Feedback{Result: &bad, Err: errors.New("dial tcp 10.1.2.3:443: refused")}) // passivo
	pool.ApplyFeedback(h, v, node.Feedback{Result: &bad})                                                    // passivo
	pool.ApplyFeedback(h, v, node.Feedback{Result: &ok})                                                     // zera consecutivas
	pool.ApplyFeedback(h, v, node.Feedback{Egress: true, Result: &bad, Err: errors.New("x")})                // probe
	pool.ApplyFeedback(h, v, node.Feedback{Target: "a.com", Result: &ok})                                    // probe latência ok
	pool.ApplyFeedback(h, v, node.Feedback{Egress: true, Err: routing.ErrNoAvailableRelay})                  // ignorado (Result nil)
	pool.ApplyFeedback(h, 0, node.Feedback{Result: &bad})                                                    // versão 0: rejeitado

	r := nodestats.FalhasGlobal.Resumo(h.Hex(), int(e.FailureCount.Load()))
	if r.FalhasConsecutivas != 0 { // o probe ok final zera
		t.Fatalf("consecutivas=%d", r.FalhasConsecutivas)
	}
	if r.Falhas24h != 3 || r.Falhas1h != 3 || r.Sucessos24h != 2 {
		t.Fatalf("resumo=%+v", r)
	}
	if r.TaxaFalha24h != 0.6 {
		t.Fatalf("taxa=%v", r.TaxaFalha24h)
	}
	if r.UltimoErro != "x" || r.UltimaFalhaEm == "" {
		t.Fatalf("ultimo erro=%q em=%q", r.UltimoErro, r.UltimaFalhaEm)
	}
}
