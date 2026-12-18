package proxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	M "github.com/sagernet/sing/common/metadata"

	"github.com/Resinat/Resin/internal/model"
)

func newTestPolicy(def string, rules ...model.DestRule) *DestPolicy {
	p := NewDestPolicy()
	p.Set(rules, def)
	return p
}

func TestDestPolicyMatching(t *testing.T) {
	p := newTestPolicy(DestActionPool,
		model.DestRule{ID: "a", Pattern: "www.tjba.jus.br", Action: DestActionDirect},
		model.DestRule{ID: "b", Pattern: "*.tjba.jus.br", Ports: []int{443}, Action: DestActionBlock},
		model.DestRule{ID: "c", Pattern: "10.0.0.0/8", Action: DestActionBlock},
		model.DestRule{ID: "d", Pattern: "192.168.0.1", Action: DestActionDirect},
	)
	cases := []struct {
		target string
		port   int
		want   string
	}{
		{"www.tjba.jus.br:443", 443, DestActionDirect}, // most specific rule first in order
		{"pje.tjba.jus.br:443", 443, DestActionBlock},  // wildcard + port
		{"pje.tjba.jus.br:8080", 443, DestActionPool},  // port mismatch -> default
		{"pje.tjba.jus.br", 443, DestActionBlock},      // default port used
		{"PJE.TJBA.JUS.BR:443", 443, DestActionBlock},  // case-insensitive
		{"10.9.9.9:80", 443, DestActionBlock},          // CIDR
		{"192.168.0.1:80", 443, DestActionDirect},      // exact IP
		{"example.com:443", 443, DestActionPool},       // default
		{"[2001:db8::1]:443", 443, DestActionPool},     // v6 not matched
	}
	for _, c := range cases {
		if got := p.Decide(c.target, c.port, "1.2.3.4:5"); got != c.want {
			t.Errorf("Decide(%q) = %s, want %s", c.target, got, c.want)
		}
	}
	if p.Hits("a") != 1 || p.Hits("b") != 3 || p.Hits("c") != 1 || p.Hits("d") != 1 {
		t.Errorf("hits a=%d b=%d c=%d d=%d", p.Hits("a"), p.Hits("b"), p.Hits("c"), p.Hits("d"))
	}
	blocks := p.RecentBlocks()
	if len(blocks) != 4 || blocks[0].Host != "10.9.9.9" || blocks[0].Origin != "1.2.3.4:5" || blocks[0].Port != 80 {
		t.Errorf("unexpected blocks: %+v", blocks)
	}
}

func TestDestPolicyDefaultAndNil(t *testing.T) {
	var nilPolicy *DestPolicy
	if nilPolicy.Decide("x.com:443", 443, "") != DestActionPool {
		t.Error("nil policy must be pool")
	}
	if NewDestPolicy().Decide("x.com:443", 443, "") != DestActionPool {
		t.Error("unset policy must be pool")
	}
	if got := newTestPolicy(DestActionBlock).Decide("x.com:443", 443, ""); got != DestActionBlock {
		t.Errorf("default block: got %s", got)
	}
}

func TestDestPolicyKeepsHitsAcrossSetAndCapsLog(t *testing.T) {
	p := newTestPolicy(DestActionBlock)
	for i := 0; i < MaxRecentBlocks+25; i++ {
		p.Decide("x.com:443", 443, "o")
	}
	if n := len(p.RecentBlocks()); n != MaxRecentBlocks {
		t.Errorf("recent blocks = %d, want %d", n, MaxRecentBlocks)
	}
	rule := model.DestRule{ID: "r", Pattern: "x.com", Action: DestActionPool}
	p.Set([]model.DestRule{rule}, DestActionPool)
	p.Decide("x.com:1", 443, "")
	p.Set([]model.DestRule{rule}, DestActionPool)
	if p.Hits("r") != 1 {
		t.Errorf("hits should survive Set, got %d", p.Hits("r"))
	}
}

func TestForwardConnectBlockedReturns403(t *testing.T) {
	policy := newTestPolicy(DestActionPool, model.DestRule{ID: "r", Pattern: "*.tjba.jus.br", Action: DestActionBlock})
	fp := NewForwardProxy(ForwardProxyConfig{DestPolicy: policy})
	req := httptest.NewRequest(http.MethodConnect, "http://pje.tjba.jus.br:443", nil)
	req.Host = "pje.tjba.jus.br:443"
	req.RemoteAddr = "9.9.9.9:1234"
	rec := httptest.NewRecorder()
	fp.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || rec.Header().Get("X-Resin-Error") != "DESTINATION_BLOCKED" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("X-Resin-Error"))
	}
	if b := policy.RecentBlocks(); len(b) != 1 || b[0].Origin != "9.9.9.9:1234" {
		t.Fatalf("blocks: %+v", b)
	}
}

func TestForwardHTTPBlockedReturns403(t *testing.T) {
	policy := newTestPolicy(DestActionBlock)
	fp := NewForwardProxy(ForwardProxyConfig{DestPolicy: policy})
	req := httptest.NewRequest(http.MethodGet, "http://example.com/x", nil)
	rec := httptest.NewRecorder()
	fp.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestPrepareConnectTunnelDirectSkipsPool(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	env := newProxyE2EEnv(t)
	dialed := 0
	setProxyE2EOutboundDialFunc(t, env, func(context.Context, string, M.Socksaddr) (net.Conn, error) {
		dialed++
		return nil, net.ErrClosed
	})
	policy := newTestPolicy(DestActionPool, model.DestRule{ID: "d", Pattern: "127.0.0.1", Action: DestActionDirect})
	prepared := prepareConnectTunnel(context.Background(),
		tunnelDeps{router: env.router, pool: env.pool, dest: policy}, "plat", "", ln.Addr().String())
	if prepared.session == nil {
		t.Fatalf("direct prepare failed: %+v", prepared)
	}
	defer prepared.session.upstreamConn.Close()
	if dialed != 0 || prepared.route.PlatformID != "" {
		t.Fatalf("direct must not use pool: dialed=%d route=%+v", dialed, prepared.route)
	}
}

func TestPrepareConnectTunnelDefaultPoolUsesPool(t *testing.T) {
	env := newProxyE2EEnv(t)
	dialed := 0
	setProxyE2EOutboundDialFunc(t, env, func(context.Context, string, M.Socksaddr) (net.Conn, error) {
		dialed++
		c, peer := net.Pipe()
		t.Cleanup(func() { peer.Close() })
		return c, nil
	})
	policy := newTestPolicy(DestActionPool, model.DestRule{ID: "x", Pattern: "other.com", Action: DestActionBlock})
	prepared := prepareConnectTunnel(context.Background(),
		tunnelDeps{router: env.router, pool: env.pool, dest: policy}, "plat", "", "example.com:443")
	if prepared.session == nil {
		t.Fatalf("pool prepare failed: %+v", prepared)
	}
	defer prepared.session.upstreamConn.Close()
	if dialed != 1 || prepared.route.PlatformID == "" {
		t.Fatalf("pool path expected: dialed=%d route=%+v", dialed, prepared.route)
	}
}

func TestPrepareConnectTunnelBlockedNoDial(t *testing.T) {
	policy := newTestPolicy(DestActionBlock)
	prepared := prepareConnectTunnel(context.Background(), tunnelDeps{dest: policy}, "p", "", "example.com:443")
	if prepared.session != nil || prepared.proxyErr != ErrDestinationBlocked {
		t.Fatalf("expected block, got %+v", prepared)
	}
}
