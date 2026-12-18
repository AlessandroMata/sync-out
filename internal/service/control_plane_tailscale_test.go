package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Resinat/Resin/internal/config"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/topology"
)

func newTailscaleTestService(t *testing.T, online *atomic.Bool) (*ControlPlaneService, *topology.GlobalNodePool) {
	t.Helper()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/node" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "nope", http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"nodes":[
		 {"givenName":"casa-1","ipAddresses":["100.64.0.5","fd7a::5"],"online":%t,"lastSeen":"2026-01-01T00:00:00Z","tags":["tag:residencial"]},
		 {"givenName":"outra","ipAddresses":["100.64.0.6"],"online":true}]}`, online.Load())
	}))
	t.Cleanup(hs.Close)

	subMgr := topology.NewSubscriptionManager()
	pool := newNodeListTestPool(subMgr)
	dir := t.TempDir()
	engine, closer, err := state.PersistenceBootstrap(filepath.Join(dir, "state"), filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer.Close() })
	return &ControlPlaneService{
		Pool: pool, SubMgr: subMgr, Engine: engine,
		EnvCfg: &config.EnvConfig{HeadscaleURL: hs.URL, HeadscaleAPIKey: "k"},
	}, pool
}

func TestTailscale_ListaCriaERemoveSaida(t *testing.T) {
	var online atomic.Bool
	online.Store(true)
	cp, _ := newTailscaleTestService(t, &online)
	ctx := context.Background()

	ms, err := cp.ListTailscaleMachines(ctx)
	if err != nil || len(ms) != 2 {
		t.Fatalf("list = %v, %v", ms, err)
	}
	if ms[0].Nome != "casa-1" || ms[0].IP != "100.64.0.5" || !ms[0].Online || ms[0].UsarComoSaida {
		t.Fatalf("máquina inesperada: %+v", ms[0])
	}

	if err := cp.SetTailscaleMachineEgress(ctx, "casa-1", true); err != nil {
		t.Fatal(err)
	}
	sub := cp.tailscaleSubs()["casa-1"]
	if sub == nil || sub.Content() != "socks5://100.64.0.5:1080#casa-1" || sub.Tipo() != "residencial" || !sub.Enabled() {
		t.Fatalf("subscription inesperada: %+v", sub)
	}
	// idempotente
	if err := cp.SetTailscaleMachineEgress(ctx, "casa-1", true); err != nil || len(cp.tailscaleSubs()) != 1 {
		t.Fatalf("segunda chamada: %v", err)
	}
	if ms, _ = cp.ListTailscaleMachines(ctx); !ms[0].UsarComoSaida || ms[1].UsarComoSaida {
		t.Fatalf("flag usar_como_saida errada: %+v", ms)
	}
	if err := cp.SetTailscaleMachineEgress(ctx, "inexistente", true); err == nil {
		t.Fatal("máquina inexistente deveria falhar")
	}

	if err := cp.SetTailscaleMachineEgress(ctx, "casa-1", false); err != nil {
		t.Fatal(err)
	}
	if len(cp.tailscaleSubs()) != 0 {
		t.Fatal("subscription deveria ter sido removida")
	}
}

func TestTailscale_OfflineSaiDosCandidatos(t *testing.T) {
	var online atomic.Bool
	online.Store(true)
	cp, pool := newTailscaleTestService(t, &online)
	ctx := context.Background()

	if err := cp.SetTailscaleMachineEgress(ctx, "casa-1", true); err != nil {
		t.Fatal(err)
	}
	sub := cp.tailscaleSubs()["casa-1"]
	h := addRoutableNodeForSubscription(t, pool, sub, []byte(`{"type":"socks","server":"100.64.0.5","server_port":1080}`), "203.0.113.9")
	if pool.IsNodeDisabled(h) {
		t.Fatal("online: nó deveria ser candidato")
	}

	online.Store(false)
	if err := cp.SyncTailscaleMachines(ctx); err != nil {
		t.Fatal(err)
	}
	if !pool.IsNodeDisabled(h) {
		t.Fatal("offline: nó deveria sair dos candidatos")
	}

	online.Store(true)
	if err := cp.SyncTailscaleMachines(ctx); err != nil {
		t.Fatal(err)
	}
	if pool.IsNodeDisabled(h) {
		t.Fatal("de volta online: nó deveria voltar")
	}
}

func TestTailscale_SemHeadscaleConfigurado(t *testing.T) {
	cp := &ControlPlaneService{EnvCfg: &config.EnvConfig{}}
	if _, err := cp.ListTailscaleMachines(context.Background()); err == nil {
		t.Fatal("esperava erro sem RESIN_HEADSCALE_URL")
	}
}
