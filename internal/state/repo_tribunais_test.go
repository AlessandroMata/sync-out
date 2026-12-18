package state

import "testing"

func TestTribunaisHistoricoPersist(t *testing.T) {
	repo := newTestStateRepo(t)
	h := []Historico{
		{Chave: "8.05:PJE", Campo: "vagas_por_ip", Antes: "1", Depois: "2", Motivo: "m", Autor: "admin", Origem: "manual", Quando: 10},
		{Chave: "8.05:PJE", Campo: "rotulo", Antes: "a", Depois: "b", Motivo: "m", Autor: "admin", Origem: "manual", Quando: 10},
		{Chave: "8.26:ESAJ", Campo: "chave", Depois: "criada", Motivo: "deploy", Autor: "sync-central", Origem: "deploy", Quando: 11},
	}
	if err := repo.SetTribunaisConfigHist("yaml: 1", h); err != nil {
		t.Fatal(err)
	}
	if y, _ := repo.GetTribunaisConfig(); y != "yaml: 1" {
		t.Fatalf("config: %q", y)
	}
	got, err := repo.ListHistorico("8.05:PJE", 10)
	if err != nil || len(got) != 2 || got[0].Campo != "rotulo" || got[1].Campo != "vagas_por_ip" || got[0].ID <= got[1].ID {
		t.Fatalf("ordem/filtro: %+v %v", got, err)
	}
	if got, _ = repo.ListHistorico("8.05:PJE", 1); len(got) != 1 {
		t.Fatalf("limite: %+v", got)
	}
}

func TestTribunaisEstatisticaMergeERetencao(t *testing.T) {
	repo := newTestStateRepo(t)
	const h0 = 1_800_000_000 / 3600 * 3600
	add := func(d []EstatHora, ret int64) {
		t.Helper()
		if err := repo.AddEstatisticas(d, ret); err != nil {
			t.Fatal(err)
		}
	}
	add([]EstatHora{{Chave: "c", Hora: h0, Reservas: 2, Recusas: map[string]int{"sem_vaga": 1}, Bloqueios: 1, Conexoes: 5}}, 0)
	add([]EstatHora{{Chave: "c", Hora: h0, Reservas: 1, Recusas: map[string]int{"sem_vaga": 2, "teto_diario": 1}, Conexoes: 1}}, 0)
	got, err := repo.ListEstatisticas("c", h0)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
	e := got[0]
	if e.Reservas != 3 || e.Bloqueios != 1 || e.Conexoes != 6 || e.Recusas["sem_vaga"] != 3 || e.Recusas["teto_diario"] != 1 {
		t.Fatalf("merge: %+v", e)
	}
	// retenção: linhas anteriores ao corte somem no próximo flush.
	add([]EstatHora{{Chave: "c", Hora: h0 + 3600, Reservas: 1}}, h0+1)
	got, _ = repo.ListEstatisticas("c", 0)
	if len(got) != 1 || got[0].Hora != h0+3600 {
		t.Fatalf("retenção: %+v", got)
	}
	if got, _ = repo.ListEstatisticas("outra", 0); len(got) != 0 {
		t.Fatalf("filtro por chave: %+v", got)
	}
}
