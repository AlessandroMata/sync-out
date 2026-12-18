package state

import "testing"

func TestMigrarNodeHashMoveBloqueioUsoERoteamento(t *testing.T) {
	repo := newTestStateRepo(t)
	if _, err := repo.InsertBloqueio(Bloqueio{NodeHash: "a", Chave: "c1", IP: "1.1.1.1", AteNs: 5, Motivo: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.InsertBloqueio(Bloqueio{NodeHash: "z", Chave: "c1", AteNs: 5}); err != nil {
		t.Fatal(err)
	}
	if err := repo.IncUsoDiario("2026-12-18", "a", "c1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertNodeRouting(NodeRouting{NodeHash: "a", Priority: 3, Weight: 2, Tipo: "vpn"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.MigrarNodeHash("a", "b"); err != nil {
		t.Fatal(err)
	}
	bs, _ := repo.ListBloqueios()
	got := map[string]Bloqueio{}
	for _, b := range bs {
		got[b.NodeHash] = b
	}
	if len(got) != 2 || got["b"].IP != "1.1.1.1" || got["b"].Motivo != "m" || got["z"].Chave != "c1" {
		t.Fatalf("bloqueios: %+v", bs)
	}
	us, _ := repo.ListUsoDiario("2026-12-18")
	if len(us) != 1 || us[0].NodeHash != "b" || us[0].N != 1 {
		t.Fatalf("uso: %+v", us)
	}
	nr, _ := repo.ListNodeRouting()
	if len(nr) != 1 || nr[0].NodeHash != "b" || nr[0].Priority != 3 || nr[0].Weight != 2 || nr[0].Tipo != "vpn" {
		t.Fatalf("node_routing: %+v", nr)
	}
}

func TestEventosInsertEListagem(t *testing.T) {
	repo := newTestStateRepo(t)
	for i, tp := range []string{"rotacao_iniciada", "rotacao_concluida", "tribunal_parado"} {
		id, err := repo.InsertEvento(Evento{Tipo: tp, Saida: "l/t", Chave: "k", QuandoNs: int64(100 * (i + 1))})
		if err != nil || id != int64(i+1) {
			t.Fatalf("id=%d err=%v", id, err)
		}
	}
	all, err := repo.ListEventos(0, 10, "", 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all=%+v err=%v", all, err)
	}
	if got, _ := repo.ListEventos(1, 10, "", 0); len(got) != 2 || got[0].ID != 2 {
		t.Fatalf("desde: %+v", got)
	}
	if got, _ := repo.ListEventos(0, 10, "tribunal_parado", 0); len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("tipo: %+v", got)
	}
	if got, _ := repo.ListEventos(0, 10, "", 250); len(got) != 1 || got[0].QuandoNs != 300 {
		t.Fatalf("apos: %+v", got)
	}
	if got, _ := repo.ListEventos(0, 2, "", 0); len(got) != 2 {
		t.Fatalf("limite: %+v", got)
	}
}
