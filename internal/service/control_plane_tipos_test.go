package service

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/routing"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
	"github.com/Resinat/Resin/internal/topology"
)

func TestNodeTipo_DefaultPorSourceTypeEOverridePorNode(t *testing.T) {
	subMgr := topology.NewSubscriptionManager()
	pool := newNodeListTestPool(subMgr)

	nord := subscription.NewSubscription("nord", "nord", "", true, false)
	nord.SetSourceType(subscription.SourceTypeNordVPN)
	plain := subscription.NewSubscription("plain", "plain", "https://example.com", true, false)
	isp := subscription.NewSubscription("isp", "isp", "https://example.com", true, false)
	isp.SetTipo("isp")
	for _, s := range []*subscription.Subscription{nord, plain, isp} {
		subMgr.Register(s)
	}
	hNord := addRoutableNodeForSubscription(t, pool, nord, []byte(`{"type":"ss","server":"1.1.1.1","port":1}`), "203.0.113.1")
	hPlain := addRoutableNodeForSubscription(t, pool, plain, []byte(`{"type":"ss","server":"1.1.1.2","port":1}`), "203.0.113.2")
	hISP := addRoutableNodeForSubscription(t, pool, isp, []byte(`{"type":"ss","server":"1.1.1.3","port":1}`), "203.0.113.3")

	dir := t.TempDir()
	engine, closer, err := state.PersistenceBootstrap(filepath.Join(dir, "state"), filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer.Close() })
	router := routing.NewRouter(routing.RouterConfig{
		Pool:        pool,
		Authorities: func() []string { return []string{"cloudflare.com"} },
		P2CWindow:   func() time.Duration { return 10 * time.Minute },
	})
	cp := &ControlPlaneService{Pool: pool, SubMgr: subMgr, Router: router, Engine: engine}

	tipo := func(h string) string {
		n, err := cp.GetNode(h)
		if err != nil {
			t.Fatal(err)
		}
		return n.Tipo
	}
	if got := tipo(hNord.Hex()); got != "vpn" {
		t.Fatalf("nordvpn default = %q, want vpn", got)
	}
	if got := tipo(hPlain.Hex()); got != "datacenter" {
		t.Fatalf("sem valor = %q, want datacenter", got)
	}
	if got := tipo(hISP.Hex()); got != "isp" {
		t.Fatalf("subscription tipo = %q, want isp", got)
	}

	// override por node
	if _, err := cp.UpdateNode(hPlain.Hex(), json.RawMessage(`{"tipo":"residencial"}`)); err != nil {
		t.Fatal(err)
	}
	if got := tipo(hPlain.Hex()); got != "residencial" {
		t.Fatalf("override = %q, want residencial", got)
	}
	rows, _ := engine.ListNodeRouting()
	found := false
	for _, r := range rows {
		found = found || (r.NodeHash == hPlain.Hex() && r.Tipo == "residencial")
	}
	if !found {
		t.Fatalf("override não persistido: %v", rows)
	}
	// priority/weight preservam o override
	if _, err := cp.UpdateNode(hPlain.Hex(), json.RawMessage(`{"priority":3}`)); err != nil {
		t.Fatal(err)
	}
	if got := tipo(hPlain.Hex()); got != "residencial" {
		t.Fatalf("override perdido após patch de priority: %q", got)
	}
	// "" limpa o override
	if _, err := cp.UpdateNode(hPlain.Hex(), json.RawMessage(`{"tipo":""}`)); err != nil {
		t.Fatal(err)
	}
	if got := tipo(hPlain.Hex()); got != "datacenter" {
		t.Fatalf("após limpar = %q, want datacenter", got)
	}
	// inválido => invalid argument, nada muda
	_, err = cp.UpdateNode(hPlain.Hex(), json.RawMessage(`{"tipo":"banana"}`))
	var se *ServiceError
	if !errors.As(err, &se) || se.Code != "INVALID_ARGUMENT" {
		t.Fatalf("tipo inválido: err = %v", err)
	}
}
