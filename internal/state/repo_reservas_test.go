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

	b := Bloqueio{NodeHash: "aa", Chave: "8.05:PJE", IP: "1.2.3.4", InicioNs: 50, AteNs: 100, Motivo: "captcha", Origem: "central"}
	id, err := repo.InsertBloqueio(b)
	if err != nil {
		t.Fatal(err)
	}
	b.ID = id
	if _, err := repo.InsertBloqueio(b); err == nil { // um só ativo por (node, chave)
		t.Fatal("segundo bloqueio ativo deveria violar o índice único")
	}
	if err := repo.UpdateBloqueioAte(id, 200, "", "ev"); err != nil {
		t.Fatal(err)
	}
	b.AteNs, b.Evidencia = 200, "ev"
	if bs, err := repo.ListBloqueios(); err != nil || len(bs) != 1 || bs[0] != b {
		t.Fatalf("got %v %v", bs, err)
	}
	if err := repo.LiberarBloqueio(id, 150, "admin", "teste"); err != nil {
		t.Fatal(err)
	}
	if bs, _ := repo.ListBloqueios(); len(bs) != 0 {
		t.Fatalf("liberado não é ativo: %v", bs)
	}
	// histórico mantido: conta mesmo liberado, e permite novo bloqueio ativo
	if n, _ := repo.CountBloqueiosDesde("1.2.3.4", "8.05:PJE", 0); n != 1 {
		t.Fatalf("histórico perdido: %d", n)
	}
	if _, err := repo.InsertBloqueio(Bloqueio{NodeHash: "aa", Chave: "8.05:PJE", IP: "1.2.3.4", InicioNs: 300, AteNs: 400, Origem: "manual"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := repo.CountBloqueiosDesde("1.2.3.4", "8.05:PJE", 100); n != 1 {
		t.Fatalf("since: %d", n)
	}
	if err := repo.PurgeBloqueios(151); err != nil { // poda liberados antes de 151
		t.Fatal(err)
	}
	if n, _ := repo.CountBloqueiosDesde("1.2.3.4", "8.05:PJE", 0); n != 1 {
		t.Fatalf("poda removeu o ativo ou não removeu o liberado: %d", n)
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

func TestReservasPersistMigrarHash(t *testing.T) {
	repo := newTestStateRepo(t)
	a := Reserva{Chave: "8.26:ESAJ", Conta: "c1", NodeHash: "aa", SaidaTag: "t", IP: "1.1.1.1", CriadaEmNs: 1, ExpiraEmNs: 10}
	b := Reserva{Chave: "8.05:PJE", Conta: "c1", NodeHash: "bb", ExpiraEmNs: 20}
	if err := repo.UpsertReservas([]Reserva{a, b}); err != nil {
		t.Fatal(err)
	}
	a.ExpiraEmNs = 99
	if err := repo.UpsertReservas([]Reserva{a}); err != nil { // upsert
		t.Fatal(err)
	}
	if err := repo.MigrarNodeHash("aa", "cc"); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteReservas([][2]string{{"8.05:PJE", "c1"}}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.ListReservas()
	a.NodeHash = "cc"
	if err != nil || len(got) != 1 || got[0] != a {
		t.Fatalf("got %v %v", got, err)
	}
}
