package reservas_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/state"
)

// centralStore adds the central snapshot persistence to fakeStore.
type centralStore struct {
	*fakeStore
	c state.Central
}

func (s *centralStore) GetCentral() (state.Central, error) { return s.c, nil }
func (s *centralStore) SetCentral(c state.Central) error   { s.c = c; return nil }

// fakeCentral serves a canned response and records the last query.
type fakeCentral struct {
	srv    *httptest.Server
	status atomic.Int32
	body   atomic.Value // string
	query  atomic.Value // string
	auth   atomic.Value // string
}

func newFakeCentral(t *testing.T, body string) *fakeCentral {
	f := &fakeCentral{}
	f.status.Store(200)
	f.body.Store(body)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.query.Store(r.URL.RawQuery)
		f.auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path != "/admin/sync-out/tribunais" {
			w.WriteHeader(404)
			return
		}
		st := int(f.status.Load())
		w.WriteHeader(st)
		if st == 200 {
			_, _ = w.Write([]byte(f.body.Load().(string)))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

const centralJSON = `{"versao": 7, "gerado_em": "2026-12-18T10:00:00Z", "padrao": {}, "tribunais": [
 {"chave": "8.05:PJE", "rotulo": "TJBA-PJe", "hosts": ["*.tjba.jus.br"], "vagas_por_ip": 3, "teto_diario_por_ip": 800,
  "descanso_minutos": null, "intervalo_s": 3, "tipos_aceitos": ["vpn"], "ativo": true, "fonte": "manual", "confianca": 0.9,
  "atualizado_em": "2026-12-17T10:00:00Z", "atualizado_por": "ale", "motivo": "teste"},
 {"chave": "8.99:NOVO", "rotulo": "Novo", "hosts": ["novo.jus.br"], "vagas_por_ip": 2, "teto_diario_por_ip": 100,
  "descanso_minutos": 20, "intervalo_s": 4, "tipos_aceitos": [], "ativo": true, "fonte": "auto", "confianca": 0.5}]}`

func newCentralEnv(t *testing.T, f *fakeCentral, yml string, snap state.Central) (*reservas.Manager, *centralStore) {
	t.Helper()
	st := &centralStore{fakeStore: newStore(), c: snap}
	opt := reservas.Options{ProxyURL: "http://sync-out:2260", Maquina: "m1", CentralURL: f.srv.URL, CentralToken: "tok"}
	m, err := reservas.New(&fakeBackend{leases: map[string]string{}}, st, opt)
	if err != nil {
		t.Fatal(err)
	}
	ck := &clock{}
	ck.t.Store(time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC).UnixNano())
	m.SetClock(ck.now)
	if yml != "" {
		if _, err := m.AplicarConfig([]byte(yml), false); err != nil {
			t.Fatal(err)
		}
	}
	return m, st
}

func chaves(m *reservas.Manager) []string {
	var out []string
	for _, s := range m.Status() {
		out = append(out, s.Chave)
	}
	return out
}

func TestCentralPollerEstados(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, st := newCentralEnv(t, f, cfgYAML, state.Central{})
	ctx := context.Background()

	if err := m.PollCentral(ctx); err != nil {
		t.Fatal(err)
	}
	if f.auth.Load() != "Bearer tok" || f.query.Load() != "" {
		t.Fatalf("1º pedido: auth=%v query=%q", f.auth.Load(), f.query.Load())
	}
	if r := m.Central(); r.Versao != "7" || r.RecebidoEm == "" || r.UltimoErro != "" || len(r.Tribunais) != 2 {
		t.Fatalf("após 200: %+v", r)
	}
	if st.c.Versao != "7" || st.c.JSON == "" {
		t.Fatalf("retrato não persistido: %+v", st.c)
	}

	f.status.Store(304) // nada mudou
	if err := m.PollCentral(ctx); err != nil {
		t.Fatal(err)
	}
	if f.query.Load() != "desde_versao=7" {
		t.Fatalf("query = %q", f.query.Load())
	}
	if r := m.Central(); r.Versao != "7" || len(r.Tribunais) != 2 || r.UltimoErro != "" {
		t.Fatalf("após 304: %+v", r)
	}

	f.status.Store(500) // erro: mantém o último retrato
	if err := m.PollCentral(ctx); err == nil {
		t.Fatal("esperava erro")
	}
	if r := m.Central(); r.Versao != "7" || len(r.Tribunais) != 2 || r.UltimoErro == "" {
		t.Fatalf("após 500: %+v", r)
	}
	if st.c.JSON == "" || st.c.UltimoErro == "" {
		t.Fatalf("erro não persistido / retrato perdido: %+v", st.c)
	}

	f.body.Store(`{"versao": 8, "tribunais": []}`)
	f.status.Store(200)
	if err := m.PollCentral(ctx); err != nil {
		t.Fatal(err)
	}
	if r := m.Central(); r.Versao != "8" || r.UltimoErro != "" {
		t.Fatalf("após recuperar: %+v", r)
	}
}

func TestCentralBootVazioImportaDoRetrato(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, st := newCentralEnv(t, f, "", state.Central{Versao: "7", RecebidoEm: 1, JSON: centralJSON})
	eq(t, chaves(m), []string{"8.05:PJE", "8.99:NOVO"})
	if len(st.hist) == 0 {
		t.Fatal("sem histórico")
	}
	for _, h := range st.hist {
		if h.Origem != reservas.OrigemCentral {
			t.Fatalf("origem = %q", h.Origem)
		}
	}
	if d := m.Central().Divergencias; len(d) != 0 {
		t.Fatalf("recém-importado não deveria divergir: %+v", d)
	}
}

func TestCentralBootVazioImportaNoPrimeiroFetch(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, _ := newCentralEnv(t, f, "", state.Central{})
	if len(chaves(m)) != 0 {
		t.Fatal("deveria começar vazio")
	}
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	eq(t, chaves(m), []string{"8.05:PJE", "8.99:NOVO"})
}

func TestCentralNaoSobrescreveConfigExistente(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, _ := newCentralEnv(t, f, cfgYAML, state.Central{})
	antes := m.ConfigYAML()
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.ConfigYAML() != antes {
		t.Fatal("config alterada sozinha")
	}
	eq(t, chaves(m), []string{"8.05:PJE", "8.26:ESAJ"})
}

func TestCentralDivergencias(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, _ := newCentralEnv(t, f, cfgYAML, state.Central{})
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := m.Central()
	var got []string
	for _, d := range r.Divergencias {
		got = append(got, d.Chave+"/"+d.Campo)
	}
	// descanso null não compara; teto, intervalo, hosts e rótulo iguais
	eq(t, got, []string{"8.05:PJE/vagas_por_ip", "8.05:PJE/tipos_aceitos"})
	if d := r.Divergencias[0]; d.SyncOut != 2 || d.Central != 3 {
		t.Fatalf("vagas: %+v", d)
	}
	eq(t, r.SoNoCentral, []string{"8.99:NOVO"})
	eq(t, r.SoNoSyncOut, []string{"8.26:ESAJ"})
}

func TestAplicarCentralNullMantemECria(t *testing.T) {
	f := newFakeCentral(t, centralJSON)
	m, st := newCentralEnv(t, f, cfgYAML, state.Central{})
	if err := m.PollCentral(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AplicarCentral("8.05:PJE", " ", "admin"); codigo(t, err).Codigo != "motivo_obrigatorio" {
		t.Fatalf("err = %v", err)
	}
	if _, err := m.AplicarCentral("8.00:ZZZ", "x", "admin"); codigo(t, err).Status != 404 {
		t.Fatalf("err = %v", err)
	}
	t1, err := m.AplicarCentral("8.05:PJE", "alinhar", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if *t1.VagasPorIP != 3 || t1.DescansoMinutos != nil || len(t1.TiposAceitos) != 1 {
		t.Fatalf("aplicado: %+v", t1)
	}
	for _, s := range m.Status() {
		if s.Chave == "8.05:PJE" && s.Limites.DescansoMinutos != 15 {
			t.Fatalf("null do central zerou o descanso: %+v", s.Limites)
		}
	}
	if _, err := m.AplicarCentral("8.99:NOVO", "importar", "admin"); err != nil {
		t.Fatal(err)
	}
	eq(t, chaves(m), []string{"8.05:PJE", "8.26:ESAJ", "8.99:NOVO"})
	var vagasHist bool
	for _, h := range st.hist {
		if h.Origem == reservas.OrigemCentral && h.Chave == "8.05:PJE" && h.Campo == "vagas_por_ip" && h.Antes == "2" && h.Depois == "3" && h.Motivo == "alinhar" {
			vagasHist = true
		}
	}
	if !vagasHist {
		t.Fatalf("histórico sem a mudança: %+v", st.hist)
	}
	if d := m.Central().Divergencias; len(d) != 0 {
		t.Fatalf("depois de aplicar não deveria divergir: %+v", d)
	}
}

func TestHTTPCentralSoAdmin(t *testing.T) {
	_, h := httpEnv(t, node("n1", 10, 1))
	if w := do(h, "GET", "/api/v1/tribunais/central", "adm", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"divergencias":[]`) {
		t.Fatalf("admin: %d %s", w.Code, w.Body)
	}
	for _, tk := range []string{"cen", "dep"} {
		if w := do(h, "GET", "/api/v1/tribunais/central", tk, ""); w.Code != 403 {
			t.Fatalf("token %s: %d", tk, w.Code)
		}
		if w := do(h, "POST", "/api/v1/tribunais/8.05:PJE/aplicar-central", tk, `{"motivo":"x"}`); w.Code != 403 {
			t.Fatalf("aplicar com %s: %d", tk, w.Code)
		}
	}
	if w := do(h, "POST", "/api/v1/tribunais/8.05:PJE/aplicar-central", "adm", `{"motivo":"x"}`); w.Code != 404 {
		t.Fatalf("aplicar sem central: %d", w.Code)
	}
}
