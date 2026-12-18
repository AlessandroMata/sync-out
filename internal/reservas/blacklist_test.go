package reservas_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/reservas"
)

const pje = "8.05:PJE"

func blacklist(t *testing.T, e env, chave, motivo, tipo string) reservas.BlacklistResp {
	t.Helper()
	return e.m.Blacklist(chave, motivo, tipo)
}

func TestBlacklistHistoricoMantido(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Motivo: "captcha", Evidencia: "print.png"}); err != nil {
		t.Fatal(err)
	}
	it := blacklist(t, e, "", "", "").Items
	if len(it) != 1 || it[0].IP != "10.0.0.1" || it[0].Origem != "central" || it[0].Evidencia != "print.png" ||
		it[0].SegundosRestantes != 900 || it[0].Rotulo != "TJBA-PJe" || it[0].SaidaTag != "tag-n1" {
		t.Fatalf("items: %+v", it)
	}
	e.ck.advance(16 * time.Minute) // vence
	if r := blacklist(t, e, "", "", ""); len(r.Items) != 0 || r.Resumo.IPsBarrados != 0 {
		t.Fatalf("vencido não deve estar ativo: %+v", r)
	}
	h := e.st.historico()
	if len(h) != 1 || h[0].LiberadoEmNs != h[0].AteNs || h[0].LiberadoPor != "sistema" || h[0].MotivoLiberacao != "vencido" || h[0].InicioNs == 0 {
		t.Fatalf("histórico: %+v", h)
	}
	// liberação explícita (DELETE /bloqueios) também mantém a linha
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Minutos: 60}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Desbloquear("n1", pje); err != nil {
		t.Fatal(err)
	}
	h = e.st.historico()
	if len(h) != 2 || h[1].LiberadoPor != "central" || h[1].MotivoLiberacao != "desbloqueio" {
		t.Fatalf("histórico: %+v", h)
	}
}

func TestBloquearIdempotenteEstende(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	b := reservas.BloqueioPedido{Saida: "n1", Chave: pje, Minutos: 10, Motivo: "a"}
	r1, err := e.m.Bloquear(b)
	if err != nil {
		t.Fatal(err)
	}
	b.Minutos, b.Motivo = 30, "b"
	r2, err := e.m.Bloquear(b)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Ate <= r1.Ate || r2.Ate != "2026-12-18T15:30:00Z" {
		t.Fatalf("não estendeu: %s -> %s", r1.Ate, r2.Ate)
	}
	b.Minutos = 5 // menor: não encurta
	r3, _ := e.m.Bloquear(b)
	if r3.Ate != r2.Ate {
		t.Fatalf("encurtou: %s", r3.Ate)
	}
	if h := e.st.historico(); len(h) != 1 || h[0].Motivo != "b" {
		t.Fatalf("duplicou ou não atualizou: %+v", h)
	}
	if n := len(blacklist(t, e, "", "", "").Items); n != 1 {
		t.Fatalf("items=%d", n)
	}
}

func TestBloquearAteOrigemEValidacao(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	r, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Ate: "2026-12-18T16:00:00Z", Origem: "sync-out"})
	if err != nil || r.Ate != "2026-12-18T16:00:00Z" {
		t.Fatalf("%+v %v", r, err)
	}
	if it := blacklist(t, e, "", "", "").Items; it[0].Origem != "sync-out" {
		t.Fatalf("origem: %+v", it[0])
	}
	for name, p := range map[string]reservas.BloqueioPedido{
		"ate e minutos": {Saida: "n1", Chave: pje, Ate: "2026-12-18T16:00:00Z", Minutos: 5},
		"ate passado":   {Saida: "n1", Chave: pje, Ate: "2026-12-18T14:00:00Z"},
		"ate inválido":  {Saida: "n1", Chave: pje, Ate: "amanhã"},
		"origem ruim":   {Saida: "n1", Chave: pje, Minutos: 5, Origem: "x"},
	} {
		if _, err := e.m.Bloquear(p); codigo(t, err).Status != 400 {
			t.Errorf("%s: want 400, got %v", name, err)
		}
	}
}

func TestBloquearSaidaPorIP(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1), node("n2", 10, 1))
	r, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "10.0.0.2", Chave: pje, Minutos: 5})
	if err != nil || r.Saida != "n2" || r.IP != "10.0.0.2" {
		t.Fatalf("%+v %v", r, err)
	}
	_, err = e.m.Bloquear(reservas.BloqueioPedido{Saida: "9.9.9.9", Chave: pje, Minutos: 5})
	if er := codigo(t, err); er.Status != 404 || er.Codigo != "saida_desconhecida" {
		t.Fatalf("got %+v", er)
	}
}

func TestBlacklistVezes7d(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	for i := 0; i < 3; i++ { // dia 0, 1, 2
		if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje}); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			e.ck.advance(24 * time.Hour)
		}
	}
	if v := blacklist(t, e, "", "", "").Items[0].Vezes7d; v != 3 {
		t.Fatalf("vezes_7d=%d, want 3", v)
	}
	e.ck.advance(6*24*time.Hour + time.Hour) // dia 8h: os dias 0 e 1 saíram da janela de 7 dias
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje}); err != nil {
		t.Fatal(err)
	}
	if v := blacklist(t, e, "", "", "").Items[0].Vezes7d; v != 2 { // dia 2 e agora
		t.Fatalf("vezes_7d=%d, want 2", v)
	}
}

func TestBlacklistFiltrosEOrdem(t *testing.T) {
	n1, n2 := node("n1", 10, 1), node("n2", 10, 1)
	n1.Tipo, n2.Tipo = "residencial", "datacenter"
	e := setup(t, cfgYAML, n1, n2)
	mustBloq := func(p reservas.BloqueioPedido) {
		t.Helper()
		if _, err := e.m.Bloquear(p); err != nil {
			t.Fatal(err)
		}
	}
	mustBloq(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Minutos: 30, Motivo: "captcha"})
	mustBloq(reservas.BloqueioPedido{Saida: "n2", Chave: pje, Minutos: 10, Motivo: "429"})
	mustBloq(reservas.BloqueioPedido{Saida: "n1", Chave: "8.26:ESAJ", Minutos: 20, Motivo: "captcha"})
	r := blacklist(t, e, "", "", "")
	if len(r.Items) != 3 || r.Items[0].Saida != "n2" || r.Items[1].Chave != "8.26:ESAJ" || r.Items[2].Saida != "n1" {
		t.Fatalf("ordem por fim asc: %+v", r.Items)
	}
	if r.Resumo.IPsBarrados != 2 || r.Resumo.Tribunais != 2 {
		t.Fatalf("resumo: %+v", r.Resumo)
	}
	if n := len(blacklist(t, e, pje, "", "").Items); n != 2 {
		t.Fatalf("filtro chave: %d", n)
	}
	if n := len(blacklist(t, e, "", "captcha", "").Items); n != 2 {
		t.Fatalf("filtro motivo: %d", n)
	}
	f := blacklist(t, e, "", "", "datacenter")
	if len(f.Items) != 1 || f.Items[0].Tipo != "datacenter" || f.Resumo.IPsBarrados != 2 { // resumo ignora filtros
		t.Fatalf("filtro tipo: %+v", f)
	}
}

func TestBlacklistChavesSemSaida(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1), node("n2", 10, 1))
	_, _ = e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Minutos: 5})
	if c := blacklist(t, e, "", "", "").Resumo.ChavesSemSaida; len(c) != 0 {
		t.Fatalf("n2 livre: %v", c)
	}
	_, _ = e.m.Bloquear(reservas.BloqueioPedido{Saida: "n2", Chave: pje, Minutos: 5})
	if c := blacklist(t, e, "", "", "").Resumo.ChavesSemSaida; len(c) != 1 || c[0] != pje {
		t.Fatalf("todas barradas: %v", c)
	}
	// saída fora do ar não é elegível: sobra só a barrada → continua sem saída
	e.be.setHealthy(0, false)
	if c := blacklist(t, e, "", "", "").Resumo.ChavesSemSaida; len(c) != 1 {
		t.Fatalf("got %v", c)
	}
	// nenhuma elegível (todas fora do ar) não conta como "sem saída por bloqueio"
	e.be.setHealthy(1, false)
	if c := blacklist(t, e, "", "", "").Resumo.ChavesSemSaida; len(c) != 0 {
		t.Fatalf("got %v", c)
	}
}

func TestBlacklistRetencao30Dias(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	_, _ = e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: pje, Minutos: 5})
	e.ck.advance(10 * time.Minute)
	blacklist(t, e, "", "", "") // vence → histórico
	if n := len(e.st.historico()); n != 1 {
		t.Fatalf("histórico=%d", n)
	}
	e.ck.advance(29 * 24 * time.Hour)
	blacklist(t, e, "", "", "")
	if n := len(e.st.historico()); n != 1 {
		t.Fatalf("antes de 30 dias deve manter: %d", n)
	}
	e.ck.advance(2 * 24 * time.Hour)
	blacklist(t, e, "", "", "")
	if n := len(e.st.historico()); n != 0 {
		t.Fatalf("depois de 30 dias deve podar: %d", n)
	}
}

func TestHTTPBlacklistEscopoELiberar(t *testing.T) {
	e, h := httpEnv(t, node("n1", 10, 1))
	for _, c := range []struct {
		token string
		want  int
	}{{"adm", 200}, {"cen", 200}, {"dep", 403}, {"", 401}} {
		if w := do(h, "GET", "/api/v1/blacklist", c.token, ""); w.Code != c.want {
			t.Errorf("GET blacklist [%s] = %d, want %d", c.token, w.Code, c.want)
		}
	}
	// origem padrão: central com token central, manual com admin, explícita respeitada
	do(h, "POST", "/api/v1/bloqueios", "cen", `{"saida":"n1","chave":"8.05:PJE","minutos":5}`)
	do(h, "POST", "/api/v1/bloqueios", "adm", `{"saida":"n1","chave":"8.26:ESAJ","minutos":5}`)
	var out reservas.BlacklistResp
	w := do(h, "GET", "/api/v1/blacklist?chave=8.05:PJE", "cen", "")
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Items) != 1 || out.Items[0].Origem != "central" {
		t.Fatalf("%v %s", err, w.Body)
	}
	out = reservas.BlacklistResp{}
	w = do(h, "GET", "/api/v1/blacklist?chave=8.26:ESAJ", "adm", "")
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Items) != 1 || out.Items[0].Origem != "manual" {
		t.Fatalf("%v %s", err, w.Body)
	}
	do(h, "POST", "/api/v1/bloqueios", "cen", `{"saida":"10.0.0.1","chave":"8.05:PJE","minutos":9,"origem":"sync-out"}`) // por IP; só estende
	id := out.Items[0].ID
	path := fmt.Sprintf("/api/v1/blacklist/%d/liberar", id)
	for _, c := range []struct {
		token, body string
		want        int
	}{
		{"cen", `{"motivo":"x"}`, 403}, // só admin
		{"dep", `{"motivo":"x"}`, 403},
		{"", `{"motivo":"x"}`, 401},
		{"adm", `{}`, 400},
		{"adm", `{"motivo":"  "}`, 400},
		{"adm", `{"motivo":"falso positivo"}`, 204},
		{"adm", `{"motivo":"falso positivo"}`, 404}, // já liberado
	} {
		if w := do(h, "POST", path, c.token, c.body); w.Code != c.want {
			t.Errorf("liberar [%s] %s = %d, want %d (%s)", c.token, c.body, w.Code, c.want, w.Body)
		}
	}
	var por, motivo string
	for _, b := range e.st.historico() {
		if b.ID == id {
			por, motivo = b.LiberadoPor, b.MotivoLiberacao
		}
	}
	if por != "admin" || motivo != "falso positivo" {
		t.Fatalf("histórico da liberação: %q %q", por, motivo)
	}
	if w := do(h, "POST", "/api/v1/blacklist/abc/liberar", "adm", `{"motivo":"x"}`); w.Code != 400 {
		t.Errorf("id inválido = %d", w.Code)
	}
}
