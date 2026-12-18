package state

import "testing"

func TestTribunaisBloqueiosUsoPersist(t *testing.T) {
	repo := newTestStateRepo(t)
	if y, err := repo.GetTribunaisConfig(); err != nil || y != "" {
		t.Fatalf("config vazia: %q %v", y, err)
	}
	for _, y := range []string{"a: 1", "b: 2"} { // upsert
		if err := repo.SetTribunaisConfig(y); err != nil {
			t.Fatal(err)
		}
	}
	if y, _ := repo.GetTribunaisConfig(); y != "b: 2" {
		t.Fatalf("got %q", y)
	}

	b := Bloqueio{NodeHash: "aa", Chave: "8.05:PJE", IP: "1.2.3.4", AteNs: 100, Motivo: "captcha"}
	if err := repo.UpsertBloqueio(b); err != nil {
		t.Fatal(err)
	}
	b.AteNs = 200
	if err := repo.UpsertBloqueio(b); err != nil {
		t.Fatal(err)
	}
	if bs, err := repo.ListBloqueios(); err != nil || len(bs) != 1 || bs[0] != b {
		t.Fatalf("got %v %v", bs, err)
	}
	if err := repo.DeleteBloqueio("aa", "8.05:PJE"); err != nil {
		t.Fatal(err)
	}
	if bs, _ := repo.ListBloqueios(); len(bs) != 0 {
		t.Fatalf("got %v", bs)
	}

	for i := 0; i < 3; i++ {
		if err := repo.IncUsoDiario("2026-12-18", "aa", "8.05:PJE"); err != nil {
			t.Fatal(err)
		}
	}
	_ = repo.IncUsoDiario("2026-12-17", "aa", "8.05:PJE")
	us, err := repo.ListUsoDiario("2026-12-18") // também descarta dias antigos
	if err != nil || len(us) != 1 || us[0].N != 3 {
		t.Fatalf("got %v %v", us, err)
	}
	if old, _ := repo.ListUsoDiario("2026-12-17"); len(old) != 0 {
		t.Fatalf("dia antigo deveria ter sido podado: %v", old)
	}
}
