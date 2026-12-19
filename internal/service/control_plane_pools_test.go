package service

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/routing"
	"github.com/Resinat/Resin/internal/state"
	"github.com/Resinat/Resin/internal/subscription"
	"github.com/Resinat/Resin/internal/topology"
)

func newPoolsTestCP(t *testing.T) (*ControlPlaneService, *subscription.Subscription, []string) {
	t.Helper()
	subMgr := topology.NewSubscriptionManager()
	pool := newNodeListTestPool(subMgr)
	sub := subscription.NewSubscription("s1", "s1", "https://example.com", true, false)
	subMgr.Register(sub)
	var hs []string
	for i, ip := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		raw := []byte(`{"type":"ss","server":"1.1.1.` + string(rune('1'+i)) + `","port":1}`)
		hs = append(hs, addRoutableNodeForSubscription(t, pool, sub, raw, ip).Hex())
	}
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
	return &ControlPlaneService{Pool: pool, SubMgr: subMgr, Router: router, Engine: engine}, sub, hs
}

func TestPools_CRUDAtribuicaoE409(t *testing.T) {
	cp, _, hs := newPoolsTestCP(t)
	if _, err := cp.CreatePool(json.RawMessage(`{"nome":"Bad Name"}`)); err == nil {
		t.Fatal("aceitou nome inválido")
	}
	if _, err := cp.CreatePool(json.RawMessage(`{"nome":"domestico","descricao":"casas","cor":"#aabbcc"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := cp.CreatePool(json.RawMessage(`{"nome":"domestico"}`)); err == nil || err.(*ServiceError).Code != "CONFLICT" {
		t.Fatalf("duplicado: %v", err)
	}
	// pool desconhecido no PATCH do node
	if _, err := cp.UpdateNode(hs[0], json.RawMessage(`{"pool":"fantasma"}`)); err == nil || err.(*ServiceError).Code != "INVALID_ARGUMENT" {
		t.Fatalf("pool desconhecido: %v", err)
	}
	if n, err := cp.UpdateNode(hs[0], json.RawMessage(`{"pool":"domestico"}`)); err != nil || n.Pool != "domestico" || n.Numero == 0 {
		t.Fatalf("patch node: %+v %v", n, err)
	}
	// lote
	n, err := cp.SetPoolNodes("domestico", []string{hs[1], hs[2]}, false)
	if err != nil || n != 2 {
		t.Fatalf("lote: %d %v", n, err)
	}
	ps, _ := cp.ListPools()
	if len(ps) != 1 || ps[0].Nodes != 3 || ps[0].NoAr != 3 || ps[0].Caiu != 0 {
		t.Fatalf("contagens: %+v", ps)
	}
	// remover do lote
	if n, err := cp.SetPoolNodes("domestico", []string{hs[2]}, true); err != nil || n != 1 {
		t.Fatalf("remover: %d %v", n, err)
	}
	// delete com nodes => 409; forcar desassocia
	if err := cp.DeletePool("domestico", false); err == nil || err.(*ServiceError).Code != "CONFLICT" {
		t.Fatalf("esperava 409: %v", err)
	}
	if err := cp.DeletePool("domestico", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := cp.GetNode(hs[0]); got.Pool != "" {
		t.Fatalf("node ainda no pool: %+v", got)
	}
	if err := cp.DeletePool("domestico", false); err == nil || err.(*ServiceError).Code != "NOT_FOUND" {
		t.Fatalf("delete inexistente: %v", err)
	}
}

func TestPools_DefaultDaSubscriptionESobrescritaPorNode(t *testing.T) {
	cp, sub, hs := newPoolsTestCP(t)
	for _, nome := range []string{"a", "b"} {
		if _, err := cp.CreatePool(json.RawMessage(`{"nome":"` + nome + `"}`)); err != nil {
			t.Fatal(err)
		}
	}
	sub.SetPool("a")
	if n, _ := cp.GetNode(hs[0]); n.Pool != "a" {
		t.Fatalf("herança: %+v", n)
	}
	if _, err := cp.UpdateNode(hs[0], json.RawMessage(`{"pool":"b"}`)); err != nil {
		t.Fatal(err)
	}
	if n, _ := cp.GetNode(hs[0]); n.Pool != "b" {
		t.Fatalf("override: %+v", n)
	}
	if n, _ := cp.GetNode(hs[1]); n.Pool != "a" {
		t.Fatalf("outro node segue o default: %+v", n)
	}
	// deletar o pool da subscription com forcar limpa o default
	if err := cp.DeletePool("a", true); err != nil {
		t.Fatal(err)
	}
	if sub.Pool() != "" {
		t.Fatal("default da subscription não limpo")
	}
}

func TestNumero_NoResumoEBuscaPorNumero(t *testing.T) {
	cp, _, hs := newPoolsTestCP(t)
	seen := map[int]bool{}
	for _, h := range hs {
		n, err := cp.GetNode(h)
		if err != nil || n.Numero == 0 || seen[n.Numero] {
			t.Fatalf("numero inválido/duplicado: %+v %v", n, err)
		}
		seen[n.Numero] = true
	}
	n0, _ := cp.GetNode(hs[0])
	n0b, _ := cp.GetNode(hs[0])
	if n0.Numero != n0b.Numero {
		t.Fatal("número instável")
	}
	kw := "#" + string(rune('0'+n0.Numero))
	got, err := cp.ListNodes(NodeFilters{TagKeyword: &kw})
	if err != nil || len(got) != 1 || got[0].NodeHash != hs[0] {
		t.Fatalf("busca por número: %+v %v", got, err)
	}
	pn := "nenhum"
	if got, _ := cp.ListNodes(NodeFilters{Pool: &pn}); len(got) != 0 {
		t.Fatalf("filtro pool: %+v", got)
	}
}
