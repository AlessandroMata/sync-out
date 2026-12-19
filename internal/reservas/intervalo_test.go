package reservas_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/state"
)

func TestIntervaloDecimalYAML(t *testing.T) {
	cfg, err := reservas.ParseConfig([]byte(`
padrao: {vagas_por_ip: 1, teto_diario_por_ip: 500, descanso_minutos: 15, intervalo_s: 0.5}
tribunais:
  - {chave: "8.05:PJE", rotulo: "x", intervalo_s: 2.0}
  - {chave: "8.26:ESAJ", rotulo: "y", intervalo_s: 3}
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Padrao.IntervaloS != 0.5 || *cfg.Tribunais[0].IntervaloS != 2 || *cfg.Tribunais[1].IntervaloS != 3 {
		t.Fatalf("%+v", cfg)
	}
	for _, v := range []string{"0.1", "60.5", "-1"} {
		if _, err := reservas.ParseConfig([]byte("padrao: {vagas_por_ip: 1, intervalo_s: " + v + "}")); err == nil {
			t.Fatalf("intervalo_s %s deveria ser recusado", v)
		}
	}
	for _, v := range []string{"0", "0.2", "60"} {
		if _, err := reservas.ParseConfig([]byte("padrao: {vagas_por_ip: 1, intervalo_s: " + v + "}")); err != nil {
			t.Fatalf("intervalo_s %s: %v", v, err)
		}
	}
}

func TestIntervaloDecimalPatchHistoricoEReserva(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 1, 1))
	iv := 0.5
	if _, err := e.m.Atualizar("8.05:PJE", reservas.Patch{IntervaloS: &iv, Motivo: "rápido"}, "admin"); err != nil {
		t.Fatal(err)
	}
	h, err := e.m.Historico("8.05:PJE", 10)
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	for _, r := range h {
		if r.Campo == "intervalo_s" && r.Antes == "3" && r.Depois == "0.5" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("histórico sem 3 -> 0.5: %+v", h)
	}
	bad := 0.1
	if _, err := e.m.Atualizar("8.05:PJE", reservas.Patch{IntervaloS: &bad, Motivo: "x"}, "admin"); err == nil {
		t.Fatal("0.1 deveria ser recusado")
	}
	r, err := e.m.Reservar(ped("8.05:PJE", "c1"))
	if err != nil || r.IntervaloS != 0.5 {
		t.Fatalf("reserva: %+v %v", r, err)
	}
}

func TestIntervaloYAMLAntigoInteiroContinuaValendo(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 1, 1)) // YAML com intervalo_s: 5 / 3 (inteiros)
	m2 := novoManager(t, e)                  // restart: recarrega o YAML gravado
	if !strings.Contains(m2.ConfigYAML(), "intervalo_s: 3") {
		t.Fatalf("yaml: %s", m2.ConfigYAML())
	}
	r, err := m2.Reservar(ped("8.05:PJE", "c1"))
	if err != nil || r.IntervaloS != 3 {
		t.Fatalf("reserva: %+v %v", r, err)
	}
}

const centralDecimalJSON = `{"versao": 9, "tribunais": [
 {"chave": "8.05:PJE", "vagas_por_ip": 2.0, "teto_diario_por_ip": 800, "intervalo_s": 0.5},
 {"chave": "8.26:ESAJ", "vagas_por_ip": 1, "intervalo_s": 3.0},
 {"chave": "8.07:PJE", "intervalo_s": 2}]}`

func TestCentralIntervaloDecimalEDivergencia(t *testing.T) {
	f := newFakeCentral(t, centralDecimalJSON)
	m, _ := newCentralEnv(t, f, cfgYAML, state.Central{})
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := m.Central()
	if r.UltimoErro != "" || len(r.Tribunais) != 3 {
		t.Fatalf("%+v", r)
	}
	var got []string
	for _, d := range r.Divergencias {
		got = append(got, d.Chave+"/"+d.Campo)
	}
	// PJE: yml 3 vs 0.5 diverge; ESAJ: yml 5 (padrão) vs 3.0 diverge; vagas 2.0 == 2 não diverge
	eq(t, got, []string{"8.05:PJE/intervalo_s", "8.26:ESAJ/intervalo_s"})
	if d := r.Divergencias[0]; d.SyncOut != 3.0 || d.Central != 0.5 {
		t.Fatalf("%+v", d)
	}
	if _, err := m.AplicarCentral("8.05:PJE", "alinhar", "ale"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.ConfigYAML(), "intervalo_s: 0.5") {
		t.Fatalf("yaml: %s", m.ConfigYAML())
	}
	// igualdade com tolerância
	f.body.Store(`{"versao": 10, "tribunais": [{"chave": "8.05:PJE", "intervalo_s": 0.5000000000001}]}`)
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := m.Central().Divergencias; len(d) != 0 {
		t.Fatalf("tolerância: %+v", d)
	}
}

func TestCentralItemRuimNaoDerrubaODocumento(t *testing.T) {
	f := newFakeCentral(t, `{"versao": 11, "tribunais": [
 {"chave": "8.05:PJE", "vagas_por_ip": 2.5, "intervalo_s": "rápido", "teto_diario_por_ip": 100},
 {"chave": "8.26:ESAJ", "vagas_por_ip": 4, "intervalo_s": 1.5},
 "lixo"]}`)
	m, st := newCentralEnv(t, f, cfgYAML, state.Central{})
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := m.Central()
	if r.Versao != "11" || len(r.Tribunais) != 2 {
		t.Fatalf("%+v", r)
	}
	want := "2 itens com campo inválido: 8.05:PJE:intervalo_s, 8.05:PJE:vagas_por_ip, #2:item"
	if r.UltimoErro != want {
		t.Fatalf("ultimo_erro = %q", r.UltimoErro)
	}
	if st.c.UltimoErro != want {
		t.Fatalf("não persistido: %q", st.c.UltimoErro)
	}
	var got []string
	for _, d := range r.Divergencias {
		got = append(got, d.Chave+"/"+d.Campo)
	}
	// PJE: teto 100 != 800 aplica-se; campos ruins (nil) não comparam. ESAJ: vagas 4 != 1, intervalo 1.5 != 5.
	eq(t, got, []string{"8.05:PJE/teto_diario_por_ip", "8.26:ESAJ/vagas_por_ip", "8.26:ESAJ/intervalo_s"})
	f.status.Store(304)
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.Central().UltimoErro != want {
		t.Fatalf("304 deve manter o aviso: %q", m.Central().UltimoErro)
	}
}
