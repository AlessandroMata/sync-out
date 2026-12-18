package reservas_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/api"
	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/state"
)

func (s *fakeStore) SetTribunaisConfigHist(y string, h []state.Historico) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.yml = y
	s.hist = append(s.hist, h...)
	return nil
}

func (s *fakeStore) ListHistorico(chave string, limite int) ([]state.Historico, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []state.Historico{}
	for i := len(s.hist) - 1; i >= 0 && len(out) < limite; i-- {
		if s.hist[i].Chave == chave {
			out = append(out, s.hist[i])
		}
	}
	return out, nil
}

func (s *fakeStore) AddEstatisticas(d []state.EstatHora, ret int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.est == nil {
		s.est = map[string]state.EstatHora{}
	}
	for _, x := range d {
		k := fmt.Sprintf("%s|%d", x.Chave, x.Hora)
		c := s.est[k]
		if c.Recusas == nil {
			c = state.EstatHora{Chave: x.Chave, Hora: x.Hora, Recusas: map[string]int{}}
		}
		c.Reservas += x.Reservas
		c.Bloqueios += x.Bloqueios
		c.Conexoes += x.Conexoes
		for cod, n := range x.Recusas {
			c.Recusas[cod] += n
		}
		s.est[k] = c
	}
	for k, c := range s.est {
		if c.Hora < ret {
			delete(s.est, k)
		}
	}
	return nil
}

func (s *fakeStore) ListEstatisticas(chave string, desde int64) ([]state.EstatHora, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []state.EstatHora{}
	for _, c := range s.est {
		if c.Chave == chave && c.Hora >= desde {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *fakeStore) nEst() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.est)
}

func (s *fakeStore) nHist() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.hist)
}

func httpDo(h http.Handler, method, path, tok, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func muxFor(e env) *http.ServeMux {
	mux := http.NewServeMux()
	api.RegisterReservasRoutes(mux, e.m, api.ScopedTokens{Admin: "adm", Central: "cen", Deploy: "dep"}, 1<<20)
	return mux
}

func ptr[T any](v T) *T { return &v }

func TestHistoricoPUTePATCH(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	h, _ := e.m.Historico("8.05:PJE", 100)
	if len(h) == 0 {
		t.Fatal("PUT inicial sem histórico")
	}
	for _, x := range h {
		if x.Origem != "deploy" || x.Autor != "sync-central" || x.Motivo != "deploy" {
			t.Fatalf("linha de PUT inesperada: %+v", x)
		}
	}

	novo := strings.Replace(cfgYAML, "vagas_por_ip: 2", "vagas_por_ip: 3", 1) + "motivo: ajuste de carga\n"
	if _, err := e.m.AplicarConfig([]byte(novo), false); err != nil {
		t.Fatal(err)
	}
	h, _ = e.m.Historico("8.05:PJE", 1)
	if len(h) != 1 || h[0].Campo != "vagas_por_ip" || h[0].Antes != "2" || h[0].Depois != "3" || h[0].Motivo != "ajuste de carga" {
		t.Fatalf("diff do PUT: %+v", h)
	}
	antes := e.st.nHist()
	if _, err := e.m.AplicarConfig([]byte(cfgYAML), true); err != nil { // dry_run não grava
		t.Fatal(err)
	}
	if e.st.nHist() != antes {
		t.Fatal("dry_run gravou histórico")
	}

	vagas := 5
	if _, err := e.m.Atualizar("8.05:PJE", reservas.Patch{VagasPorIP: &vagas, Motivo: "pico"}, "admin"); err != nil {
		t.Fatal(err)
	}
	h, _ = e.m.Historico("8.05:PJE", 1)
	if h[0].Origem != "manual" || h[0].Autor != "admin" || h[0].Antes != "3" || h[0].Depois != "5" || h[0].Motivo != "pico" {
		t.Fatalf("PATCH: %+v", h[0])
	}
	if _, err := e.m.Atualizar("8.05:PJE", reservas.Patch{Rotulo: ptr("X"), Motivo: "x", Autor: "ana"}, "deploy"); err != nil {
		t.Fatal(err)
	}
	if h, _ = e.m.Historico("8.05:PJE", 1); h[0].Autor != "ana" || h[0].Origem != "manual" {
		t.Fatalf("autor explícito: %+v", h[0])
	}
	// origem regra: só token deploy.
	_, err := e.m.Atualizar("8.05:PJE", reservas.Patch{Rotulo: ptr("R"), Motivo: "m", Origem: "regra"}, "admin")
	if codigo(t, err).Status != 403 {
		t.Fatalf("regra com admin: %v", err)
	}
	if _, err = e.m.Atualizar("8.05:PJE", reservas.Patch{Rotulo: ptr("R"), Motivo: "m", Origem: "regra"}, "deploy"); err != nil {
		t.Fatal(err)
	}
	if h, _ = e.m.Historico("8.05:PJE", 1); h[0].Origem != "regra" || h[0].Autor != "deploy" || h[0].Campo != "rotulo" {
		t.Fatalf("regra: %+v", h[0])
	}
	// validação igual à do PUT.
	zero := 0
	_, err = e.m.Atualizar("8.05:PJE", reservas.Patch{VagasPorIP: &zero, Motivo: "m"}, "admin")
	if codigo(t, err).Codigo != "config_invalida" {
		t.Fatalf("vagas 0: %v", err)
	}
	_, err = e.m.Atualizar("9.99:NADA", reservas.Patch{Motivo: "m"}, "admin")
	if codigo(t, err).Status != 404 {
		t.Fatalf("chave inexistente: %v", err)
	}
	if st := e.m.Status(); st[0].Limites.VagasPorIP != 5 {
		t.Fatalf("limites: %+v", st[0].Limites)
	}
	if !strings.Contains(e.m.ConfigYAML(), "vagas_por_ip: 5") {
		t.Fatalf("yaml: %s", e.m.ConfigYAML())
	}
}

func TestCriarRemoverHistorico(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	_, err := e.m.Criar(reservas.Patch{Chave: "8.05:PJE", Motivo: "m"}, "admin")
	if codigo(t, err).Status != 409 {
		t.Fatalf("duplicada: %v", err)
	}
	_, err = e.m.Criar(reservas.Patch{Chave: "x", Motivo: "m"}, "admin")
	if codigo(t, err).Codigo != "config_invalida" {
		t.Fatalf("chave inválida: %v", err)
	}
	tr, err := e.m.Criar(reservas.Patch{Chave: "8.19:PROJUDI", Rotulo: ptr("TJ-RJ"), Hosts: &[]string{"projudi.tjrj.jus.br"},
		TiposAceitos: &[]string{"residencial"}, Motivo: "novo"}, "admin")
	if err != nil || tr.Chave != "8.19:PROJUDI" {
		t.Fatalf("criar: %v %+v", err, tr)
	}
	h, _ := e.m.Historico("8.19:PROJUDI", 100)
	if len(h) < 3 || h[len(h)-1].Campo != "chave" || h[len(h)-1].Depois != "criada" {
		t.Fatalf("histórico da criação: %+v", h)
	}
	if err := e.m.Remover("8.19:PROJUDI", "", "", "admin"); codigo(t, err).Codigo != "motivo_obrigatorio" {
		t.Fatalf("remover sem motivo: %v", err)
	}
	if err := e.m.Remover("8.19:PROJUDI", "obsoleto", "", "deploy"); err != nil {
		t.Fatal(err)
	}
	h, _ = e.m.Historico("8.19:PROJUDI", 1)
	if h[0].Depois != "removida" && h[0].Antes == "" || h[0].Motivo != "obsoleto" || h[0].Autor != "deploy" {
		t.Fatalf("remoção: %+v", h[0])
	}
	if _, err := e.m.Reservar(ped("8.19:PROJUDI", "c1")); codigo(t, err).Status != 404 {
		t.Fatalf("reserva em chave removida: %v", err)
	}
}

func TestHTTPMotivoEEscopo(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	mux := muxFor(e)
	body := `{"vagas_por_ip": 4, "motivo": "teste"}`
	if w := httpDo(mux, "PATCH", "/api/v1/tribunais/8.05:PJE", "cen", body); w.Code != 403 {
		t.Fatalf("central no PATCH: %d", w.Code)
	}
	if w := httpDo(mux, "PATCH", "/api/v1/tribunais/8.05:PJE", "dep", `{"vagas_por_ip": 4}`); w.Code != 400 || !strings.Contains(w.Body.String(), "motivo_obrigatorio") {
		t.Fatalf("sem motivo: %d %s", w.Code, w.Body)
	}
	if w := httpDo(mux, "PATCH", "/api/v1/tribunais/8.05:PJE", "dep", body); w.Code != 200 {
		t.Fatalf("deploy PATCH: %d %s", w.Code, w.Body)
	}
	if w := httpDo(mux, "PATCH", "/api/v1/tribunais/8.05:PJE", "adm", `{"vagas_por_ip": 6, "motivo": "a", "origem": "regra"}`); w.Code != 403 {
		t.Fatalf("admin com origem regra: %d", w.Code)
	}
	if w := httpDo(mux, "PATCH", "/api/v1/tribunais/8.05:PJE", "dep", `{"vagas_por_ip": 6, "motivo": "a", "origem": "regra"}`); w.Code != 200 {
		t.Fatalf("deploy com origem regra: %d %s", w.Code, w.Body)
	}
	if w := httpDo(mux, "POST", "/api/v1/tribunais", "adm", `{"chave":"8.07:PJE","motivo":""}`); w.Code != 400 {
		t.Fatalf("POST sem motivo: %d", w.Code)
	}
	if w := httpDo(mux, "POST", "/api/v1/tribunais", "cen", `{"chave":"8.07:PJE","motivo":"novo"}`); w.Code != 403 {
		t.Fatalf("central no POST: %d", w.Code)
	}
	if w := httpDo(mux, "POST", "/api/v1/tribunais", "adm", `{"chave":"8.07:PJE","rotulo":"TJCE","motivo":"novo"}`); w.Code != 201 {
		t.Fatalf("POST: %d %s", w.Code, w.Body)
	}
	if w := httpDo(mux, "DELETE", "/api/v1/tribunais/8.07:PJE?motivo=x", "cen", ""); w.Code != 403 {
		t.Fatalf("central no DELETE: %d", w.Code)
	}
	if w := httpDo(mux, "DELETE", "/api/v1/tribunais/8.07:PJE", "adm", ""); w.Code != 400 {
		t.Fatalf("DELETE sem motivo: %d", w.Code)
	}
	if w := httpDo(mux, "DELETE", "/api/v1/tribunais/8.07:PJE?motivo=teste", "adm", ""); w.Code != 204 {
		t.Fatalf("DELETE: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"historico", "estatisticas"} {
		if w := httpDo(mux, "GET", "/api/v1/tribunais/8.05:PJE/"+p, "cen", ""); w.Code != 403 {
			t.Fatalf("central no GET %s: %d", p, w.Code)
		}
		if w := httpDo(mux, "GET", "/api/v1/tribunais/8.05:PJE/"+p, "adm", ""); w.Code != 200 {
			t.Fatalf("admin no GET %s: %d %s", p, w.Code, w.Body)
		}
	}
	w := httpDo(mux, "GET", "/api/v1/tribunais/8.05:PJE/historico?limite=2", "dep", "")
	if w.Code != 200 || strings.Count(w.Body.String(), `"campo"`) != 2 {
		t.Fatalf("limite: %d %s", w.Code, w.Body)
	}
	if w := httpDo(mux, "GET", "/api/v1/tribunais/8.05:PJE/estatisticas?janela=1h", "adm", ""); w.Code != 400 {
		t.Fatalf("janela inválida: %d", w.Code)
	}
}

func TestEstatisticaPorHora(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c1")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c2")); codigo(t, err).Codigo != "sem_vaga" {
		t.Fatalf("esperava sem_vaga: %v", err)
	}
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: "8.26:ESAJ", Minutos: 5, Motivo: "captcha"}); err != nil {
		t.Fatal(err)
	}
	e.m.RegistrarConexao("c1")
	e.m.RegistrarConexao("c1")
	e.m.RegistrarConexao("sem-reserva")
	if e.st.nEst() != 0 {
		t.Fatal("acúmulo deve ficar em memória até o flush")
	}
	if err := e.m.FlushEstatisticas(); err != nil {
		t.Fatal(err)
	}
	if e.st.nEst() != 1 {
		t.Fatalf("flush gravou %d linhas", e.st.nEst())
	}
	r, err := e.m.Estatisticas("8.26:ESAJ", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Serie) != 24 || r.Totais.Reservas != 1 || r.Totais.Recusas["sem_vaga"] != 1 || r.Totais.RecusasTotal != 1 || r.Totais.Bloqueios != 1 || r.Totais.Conexoes != 2 {
		t.Fatalf("totais: %+v (série %d)", r.Totais, len(r.Serie))
	}
	if last := r.Serie[23]; last.Reservas != 1 || last.Conexoes != 2 {
		t.Fatalf("última hora: %+v", last)
	}
	if o, _ := e.m.Estatisticas("8.05:PJE", "24h"); o.Totais.Reservas != 0 {
		t.Fatalf("vazou entre chaves: %+v", o.Totais)
	}
	// janela: 25 h depois sai de 24h e continua em 7d.
	e.ck.advance(25 * time.Hour)
	if r, _ = e.m.Estatisticas("8.26:ESAJ", "24h"); r.Totais.Reservas != 0 {
		t.Fatalf("24h deveria excluir: %+v", r.Totais)
	}
	if r, _ = e.m.Estatisticas("8.26:ESAJ", "7d"); len(r.Serie) != 168 || r.Totais.Reservas != 1 {
		t.Fatalf("7d: %d %+v", len(r.Serie), r.Totais)
	}
	// retenção: 31 dias depois o próximo flush apaga a linha antiga.
	e.ck.advance(31 * 24 * time.Hour)
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c9")); err != nil {
		t.Fatal(err)
	}
	if err := e.m.FlushEstatisticas(); err != nil {
		t.Fatal(err)
	}
	if e.st.nEst() != 1 {
		t.Fatalf("retenção: %d linhas", e.st.nEst())
	}
}

func TestTribunalInativoRecusaReserva(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	if _, err := e.m.Atualizar("8.26:ESAJ", reservas.Patch{Ativo: ptr(false), Motivo: "pausa"}, "admin"); err != nil {
		t.Fatal(err)
	}
	_, err := e.m.Reservar(ped("8.26:ESAJ", "c1"))
	if x := codigo(t, err); x.Status != 409 || x.Codigo != "tribunal_inativo" {
		t.Fatalf("inativo: %+v", x)
	}
	if st := e.m.Status(); st[1].Ativo {
		t.Fatal("status deveria mostrar ativo=false")
	}
}
