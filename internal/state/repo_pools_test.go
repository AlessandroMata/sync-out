package state

import (
	"errors"
	"testing"
)

func TestNumeroEstavelEntreReinicioEReconexao(t *testing.T) {
	repo := newTestStateRepo(t)
	a, b := repo.Numero("aa"), repo.Numero("bb")
	if a != 1 || b != 2 {
		t.Fatalf("ordem de criação: %d, %d", a, b)
	}
	// reconexão: mesmo hash => mesmo número
	if got := repo.Numero("aa"); got != 1 {
		t.Fatalf("reconexão: %d", got)
	}
	// restart: repositório novo sobre o mesmo banco (cache vazio)
	repo2 := newStateRepo(repo.db)
	if repo2.Numero("bb") != 2 || repo2.Numero("aa") != 1 {
		t.Fatal("número mudou após restart")
	}
	if repo2.Numero("cc") != 3 {
		t.Fatal("próximo número deveria ser 3")
	}
}

func TestNumeroNaoReutiliza(t *testing.T) {
	repo := newTestStateRepo(t)
	repo.Numero("aa")
	last := repo.Numero("bb")
	if _, err := repo.db.Exec("DELETE FROM node_numeros WHERE node_hash = 'bb'"); err != nil {
		t.Fatal(err)
	}
	repo2 := newStateRepo(repo.db)
	if got := repo2.Numero("cc"); got <= last {
		t.Fatalf("reutilizou número: %d (último %d)", got, last)
	}
}

func TestNumeroSobreviveATrocaDeIP(t *testing.T) {
	repo := newTestStateRepo(t)
	repo.Numero("aa")
	n := repo.Numero("bb")
	if err := repo.MoverNumero("bb", "bb2"); err != nil {
		t.Fatal(err)
	}
	if got := repo.Numero("bb2"); got != n {
		t.Fatalf("hash novo = %d, want %d", got, n)
	}
	// o hash antigo não herda mais o número (recebe um novo, nunca o antigo)
	if got := repo.Numero("bb"); got == n {
		t.Fatal("hash antigo manteve o número")
	}
	// persistido
	if got := newStateRepo(repo.db).Numero("bb2"); got != n {
		t.Fatalf("após restart = %d, want %d", got, n)
	}
}

func TestPoolsCRUDEDeleteLimpaReferencias(t *testing.T) {
	repo := newTestStateRepo(t)
	p, err := repo.CreatePool(Pool{Nome: "domestico", Descricao: "casas", Cor: "#112233"})
	if err != nil || p.ID == 0 {
		t.Fatalf("create: %+v %v", p, err)
	}
	if _, err := repo.CreatePool(Pool{Nome: "domestico"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicado: %v", err)
	}
	if err := repo.UpdatePool(Pool{Nome: "domestico", Descricao: "novo", Cor: "#ffffff"}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetPool("domestico")
	if err != nil || got.Descricao != "novo" || got.Cor != "#ffffff" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if err := repo.UpdatePool(Pool{Nome: "nada"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update inexistente: %v", err)
	}
	if err := repo.UpsertNodeRouting(NodeRouting{NodeHash: "aa", Priority: 10, Weight: 1, Pool: "domestico"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeletePool("domestico"); err != nil {
		t.Fatal(err)
	}
	rows, _ := repo.ListNodeRouting()
	if len(rows) != 1 || rows[0].Pool != "" {
		t.Fatalf("referência não limpa: %+v", rows)
	}
	if err := repo.DeletePool("domestico"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete duplo: %v", err)
	}
	if ps, _ := repo.ListPools(); len(ps) != 0 {
		t.Fatalf("sobrou: %+v", ps)
	}
}
