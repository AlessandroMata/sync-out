package reservas_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/api"
	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/state"
)

// --- fakes ---

type fakeBackend struct {
	mu     sync.Mutex
	nodes  []reservas.NodeInfo
	leases map[string]string // conta -> node hash
	trocar func(b *fakeBackend, hash string) (reservas.Troca, error)
}

func (b *fakeBackend) Nodes() []reservas.NodeInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]reservas.NodeInfo(nil), b.nodes...)
}
func (b *fakeBackend) setHealthy(i int, v bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nodes[i].Healthy = v
}
func (b *fakeBackend) SetLease(conta, hash, _ string, _ time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.leases[conta] = hash
	return nil
}
func (b *fakeBackend) DelLease(conta string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.leases, conta)
}
func (b *fakeBackend) LeaseNode(conta string) (string, bool) { return b.lease(conta) }
func (b *fakeBackend) lease(conta string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h, ok := b.leases[conta]
	return h, ok
}

type fakeStore struct {
	mu   sync.Mutex
	yml  string
	rows []state.Bloqueio // histórico completo (ativos e liberados)
	seq  int64
	uso  map[string]int
	hist []state.Historico
	est  map[string]state.EstatHora
	evs  []state.Evento
	rsv  map[[2]string]state.Reserva
}

func newStore() *fakeStore {
	return &fakeStore{uso: map[string]int{}, rsv: map[[2]string]state.Reserva{}}
}

func (s *fakeStore) ListReservas() ([]state.Reserva, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []state.Reserva
	for _, r := range s.rsv {
		out = append(out, r)
	}
	return out, nil
}
func (s *fakeStore) UpsertReservas(rs []state.Reserva) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rs {
		s.rsv[[2]string{r.Chave, r.Conta}] = r
	}
	return nil
}
func (s *fakeStore) DeleteReservas(ks [][2]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range ks {
		delete(s.rsv, k)
	}
	return nil
}

func (s *fakeStore) GetTribunaisConfig() (string, error) { return s.yml, nil }
func (s *fakeStore) SetTribunaisConfig(y string) error   { s.yml = y; return nil }
func (s *fakeStore) ListBloqueios() ([]state.Bloqueio, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []state.Bloqueio
	for _, b := range s.rows {
		if b.LiberadoEmNs == 0 {
			out = append(out, b)
		}
	}
	return out, nil
}
func (s *fakeStore) InsertBloqueio(b state.Bloqueio) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	b.ID = s.seq
	s.rows = append(s.rows, b)
	return b.ID, nil
}
func (s *fakeStore) UpdateBloqueioAte(id, ateNs int64, motivo, evidencia string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].ID == id {
			s.rows[i].AteNs = ateNs
			if motivo != "" {
				s.rows[i].Motivo = motivo
			}
			if evidencia != "" {
				s.rows[i].Evidencia = evidencia
			}
		}
	}
	return nil
}
func (s *fakeStore) LiberarBloqueio(id, emNs int64, por, motivo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].ID == id && s.rows[i].LiberadoEmNs == 0 {
			s.rows[i].LiberadoEmNs, s.rows[i].LiberadoPor, s.rows[i].MotivoLiberacao = emNs, por, motivo
		}
	}
	return nil
}
func (s *fakeStore) CountBloqueiosDesde(ip, chave string, since int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, b := range s.rows {
		if b.IP == ip && b.Chave == chave && b.InicioNs >= since {
			n++
		}
	}
	return n, nil
}
func (s *fakeStore) PurgeBloqueios(before int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keep []state.Bloqueio
	for _, b := range s.rows {
		if b.LiberadoEmNs == 0 || b.LiberadoEmNs >= before {
			keep = append(keep, b)
		}
	}
	s.rows = keep
	return nil
}
func (s *fakeStore) historico() []state.Bloqueio {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]state.Bloqueio(nil), s.rows...)
}
func (s *fakeStore) ListUsoDiario(dia string) ([]state.UsoDiario, error) {
	var out []state.UsoDiario
	for k, n := range s.uso {
		p := strings.Split(k, "|")
		if p[0] == dia {
			out = append(out, state.UsoDiario{NodeHash: p[1], Chave: p[2], N: n})
		}
	}
	return out, nil
}
func (s *fakeStore) IncUsoDiario(dia, h, c string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uso[dia+"|"+h+"|"+c]++
	return nil
}

type clock struct{ t atomic.Int64 }

func (c *clock) now() time.Time          { return time.Unix(0, c.t.Load()) }
func (c *clock) advance(d time.Duration) { c.t.Add(int64(d)) }

const cfgYAML = `
padrao: {vagas_por_ip: 1, teto_diario_por_ip: 500, descanso_minutos: 15, intervalo_s: 5}
tribunais:
  - {chave: "8.05:PJE", rotulo: "TJBA-PJe", hosts: ["*.tjba.jus.br"], vagas_por_ip: 2, teto_diario_por_ip: 800, intervalo_s: 3}
  - {chave: "8.26:ESAJ", rotulo: "TJSP-eSAJ", hosts: ["esaj.tjsp.jus.br"], vagas_por_ip: 1}
`

func node(h string, prio, w int) reservas.NodeInfo {
	return reservas.NodeInfo{Hash: h, Tag: "tag-" + h, IP: "10.0.0." + h[1:], Healthy: true, Priority: prio, Weight: w}
}

type env struct {
	m  *reservas.Manager
	be *fakeBackend
	st *fakeStore
	ck *clock
}

func setup(t *testing.T, yml string, nodes ...reservas.NodeInfo) env {
	t.Helper()
	return setupOpt(t, reservas.Options{ProxyURL: "http://sync-out:2260", Maquina: "m1"}, yml, nodes...)
}

func setupOpt(t *testing.T, opt reservas.Options, yml string, nodes ...reservas.NodeInfo) env {
	t.Helper()
	be := &fakeBackend{nodes: nodes, leases: map[string]string{}}
	st := newStore()
	m, err := reservas.New(be, st, opt)
	if err != nil {
		t.Fatal(err)
	}
	ck := &clock{}
	ck.t.Store(time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC).UnixNano()) // 12:00 America/Sao_Paulo
	m.SetClock(ck.now)
	if _, err := m.AplicarConfig([]byte(yml), false); err != nil {
		t.Fatal(err)
	}
	return env{m, be, st, ck}
}

func codigo(t *testing.T, err error) *reservas.Erro {
	t.Helper()
	var e *reservas.Erro
	if !errors.As(err, &e) {
		t.Fatalf("want *Erro, got %v", err)
	}
	return e
}

func ped(chave, conta string) reservas.Pedido {
	return reservas.Pedido{Chave: chave, Conta: conta, TTLSegundos: 60}
}

// --- tests ---

func TestIdempotenteRenovaExpiracao(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1), node("n2", 10, 1))
	a, err := e.m.Reservar(ped("8.05:PJE", "c1"))
	if err != nil {
		t.Fatal(err)
	}
	if a.ProxyURL != "http://publica.c1@sync-out:2260" || a.Maquina != "m1" || a.VagasPorIP != 2 || a.IntervaloS != 3 {
		t.Fatalf("resposta inesperada: %+v", a)
	}
	e.ck.advance(10 * time.Second)
	b, err := e.m.Reservar(ped("8.05:PJE", "c1"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Saida != a.Saida || b.ExpiraEm <= a.ExpiraEm {
		t.Fatalf("não idempotente/renovada: %+v vs %+v", a, b)
	}
	if st := e.m.Status(); st[0].Ocupacao.Ativas != 1 {
		t.Fatalf("ativas=%d, want 1", st[0].Ocupacao.Ativas)
	}
}

func TestAtomicidadeNuncaPassaDasVagas(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1)) // vagas_por_ip=2
	var ok, full atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.m.Reservar(ped("8.05:PJE", fmt.Sprintf("c%d", i)))
			switch {
			case err == nil:
				ok.Add(1)
			case codigo(t, err).Codigo == "sem_vaga":
				full.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 2 || full.Load() != 98 {
		t.Fatalf("ok=%d full=%d, want 2/98", ok.Load(), full.Load())
	}
}

func TestMesmaSaida(t *testing.T) {
	big := strings.Replace(cfgYAML, "vagas_por_ip: 2", "vagas_por_ip: 100", 1)
	big = strings.Replace(big, "vagas_por_ip: 1}", "vagas_por_ip: 100}", 1)
	e := setup(t, big, node("n1", 10, 1), node("n2", 10, 1))
	for i := 0; i < 20; i++ {
		c := fmt.Sprintf("c%d", i)
		a, err := e.m.Reservar(ped("8.05:PJE", c))
		if err != nil {
			t.Fatal(err)
		}
		p := ped("8.26:ESAJ", c)
		p.MesmaSaida = true
		b, err := e.m.Reservar(p)
		if err != nil || b.Saida != a.Saida {
			t.Fatalf("mesma_saida: %v / %+v vs %+v", err, a, b)
		}
	}

	// Não cabe na saída → sem_vaga_na_saida.
	e = setup(t, cfgYAML, node("n1", 10, 1))
	if _, err := e.m.Reservar(ped("8.05:PJE", "A")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "B")); err != nil { // enche a única vaga da ESAJ
		t.Fatal(err)
	}
	p := ped("8.26:ESAJ", "A")
	p.MesmaSaida = true
	if _, err := e.m.Reservar(p); codigo(t, err).Codigo != "sem_vaga_na_saida" {
		t.Fatalf("want sem_vaga_na_saida, got %v", err)
	}
}

func TestTetoDiario(t *testing.T) {
	yml := `
tribunais:
  - {chave: "8.05:PJE", vagas_por_ip: 5, teto_diario_por_ip: 2}
`
	e := setup(t, yml, node("n1", 10, 1))
	for _, c := range []string{"a", "b"} {
		if _, err := e.m.Reservar(ped("8.05:PJE", c)); err != nil {
			t.Fatal(err)
		}
		e.m.Liberar("8.05:PJE", c)
	}
	_, err := e.m.Reservar(ped("8.05:PJE", "c"))
	er := codigo(t, err)
	if er.Codigo != "teto_diario" || er.ProximaVagaEm == nil || *er.ProximaVagaEm != "2026-12-19T03:00:00Z" { // 00:00 SP
		t.Fatalf("got %+v", er)
	}
	e.ck.advance(13 * time.Hour) // passa da meia-noite
	if _, err := e.m.Reservar(ped("8.05:PJE", "c")); err != nil {
		t.Fatalf("novo dia deve liberar: %v", err)
	}
}

func TestBloqueioExpiraEPersiste(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	r, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "tag-n1", Chave: "8.05:PJE", Motivo: "captcha"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Saida != "n1" || r.IP != "10.0.0.1" || r.Ate != "2026-12-18T15:15:00Z" { // descanso_minutos=15 padrão
		t.Fatalf("got %+v", r)
	}
	_, err = e.m.Reservar(ped("8.05:PJE", "c1"))
	if er := codigo(t, err); er.Codigo != "bloqueado" || *er.ProximaVagaEm != r.Ate {
		t.Fatalf("got %+v", er)
	}
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c1")); err != nil { // outra chave não é afetada
		t.Fatal(err)
	}

	// restart: novo Manager sobre o mesmo store continua bloqueado
	m2, err := reservas.New(e.be, e.st, reservas.Options{})
	if err != nil {
		t.Fatal(err)
	}
	m2.SetClock(e.ck.now)
	if _, err := m2.Reservar(ped("8.05:PJE", "c2")); codigo(t, err).Codigo != "bloqueado" {
		t.Fatalf("bloqueio não sobreviveu ao restart: %v", err)
	}

	e.ck.advance(16 * time.Minute)
	if _, err := e.m.Reservar(ped("8.05:PJE", "c1")); err != nil {
		t.Fatalf("bloqueio expirado deve liberar: %v", err)
	}

	// DELETE explícito
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n1", Chave: "8.05:PJE", Minutos: 60}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Desbloquear("n1", "8.05:PJE"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(ped("8.05:PJE", "c3")); err != nil {
		t.Fatalf("desbloqueado: %v", err)
	}
}

func TestTTLVencidoLiberaVagaELease(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c1")); err != nil { // vagas=1
		t.Fatal(err)
	}
	_, err := e.m.Reservar(ped("8.26:ESAJ", "c2"))
	if er := codigo(t, err); er.Codigo != "sem_vaga" || *er.ProximaVagaEm != "2026-12-18T15:01:00Z" {
		t.Fatalf("got %+v", er)
	}
	e.ck.advance(61 * time.Second)
	e.m.Status() // varredura
	if _, ok := e.be.lease("c1"); ok {
		t.Fatal("lease de reserva vencida deve sumir")
	}
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c2")); err != nil {
		t.Fatalf("vaga deve liberar: %v", err)
	}
}

func TestLeaseCriadaERemovida(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 10, 1))
	r, _ := e.m.Reservar(ped("8.05:PJE", "c1"))
	if h, ok := e.be.lease("c1"); !ok || h != r.Saida {
		t.Fatalf("lease=%q,%v", h, ok)
	}
	// segunda chave da mesma conta: liberar uma mantém a lease
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "c1")); err != nil {
		t.Fatal(err)
	}
	e.m.Liberar("8.05:PJE", "c1")
	if _, ok := e.be.lease("c1"); !ok {
		t.Fatal("lease deve permanecer enquanto houver reserva da conta")
	}
	e.m.Liberar("8.26:ESAJ", "c1")
	e.m.Liberar("8.26:ESAJ", "c1") // idempotente
	if _, ok := e.be.lease("c1"); ok {
		t.Fatal("lease deve sumir ao liberar a última reserva")
	}
}

func TestPrioridadeEPrioridadeMax(t *testing.T) {
	yml := `
tribunais:
  - {chave: "8.05:PJE", vagas_por_ip: 100}
  - {chave: "8.26:ESAJ", vagas_por_ip: 100, saidas: {prioridade_max: 5}}
`
	e := setup(t, yml, node("n1", 1, 1), node("n2", 10, 1), node("n3", 3, 1))
	for i := 0; i < 30; i++ {
		r, err := e.m.Reservar(ped("8.05:PJE", fmt.Sprintf("c%d", i)))
		if err != nil || r.Saida != "n1" {
			t.Fatalf("menor priority deve vencer: %v %+v", err, r)
		}
	}
	e.be.setHealthy(0, false) // n1 cai → n3 (prio 3) é a próxima
	r, err := e.m.Reservar(ped("8.26:ESAJ", "x"))
	if err != nil || r.Saida != "n3" {
		t.Fatalf("got %v %+v", err, r)
	}
	e.be.setHealthy(2, false) // sobra só n2 (prio 10 > prioridade_max 5)
	if _, err := e.m.Reservar(ped("8.26:ESAJ", "y")); codigo(t, err).Codigo != "sem_vaga" {
		t.Fatalf("prioridade_max deve filtrar: %v", err)
	}
}

func TestConfigValidacao(t *testing.T) {
	for _, bad := range []string{
		`tribunais: [{chave: "8.5:PJE"}]`,
		`tribunais: [{chave: "8.05:pje"}]`,
		`tribunais: [{chave: "8.05:PJE", hosts: ["tjba"]}]`,
		`tribunais: [{chave: "8.05:PJE", vagas_por_ip: 0}]`,
		`padrao: {teto_diario_por_ip: -1}`,
		`tribunais: [{chave: "8.05:PJE"}, {chave: "8.05:PJE"}]`,
		`tribunais: [{chave: "8.05:PJE", desconhecido: 1}]`,
	} {
		if _, err := reservas.ParseConfig([]byte(bad)); err == nil {
			t.Errorf("aceitou config inválida: %s", bad)
		}
	}
}

// --- HTTP ---

func httpEnv(t *testing.T, nodes ...reservas.NodeInfo) (env, http.Handler) {
	e := setup(t, cfgYAML, nodes...)
	mux := http.NewServeMux()
	// Same catch-all the real server has: the scoped routes must win without a pattern conflict.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	api.RegisterReservasRoutes(mux, e.m, api.ScopedTokens{Admin: "adm", Central: "cen", Deploy: "dep"}, 1<<20)
	return e, mux
}

func do(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHTTPEscopoDosTokens(t *testing.T) {
	_, h := httpEnv(t, node("n1", 10, 1))
	body := `{"chave":"8.05:PJE","conta":"c1","ttl_segundos":60}`
	cases := []struct {
		method, path, token, body string
		want                      int
	}{
		{"POST", "/api/v1/reservas", "cen", body, 201},
		{"POST", "/api/v1/reservas", "adm", body, 201},
		{"POST", "/api/v1/reservas", "dep", body, 403},
		{"POST", "/api/v1/reservas", "errado", body, 403},
		{"POST", "/api/v1/reservas", "", body, 401},
		{"GET", "/api/v1/reservas", "cen", "", 200},
		{"GET", "/api/v1/reservas", "dep", "", 403},
		{"GET", "/api/v1/tribunais", "cen", "", 200},
		{"GET", "/api/v1/tribunais", "dep", "", 403},
		{"GET", "/api/v1/tribunais/config", "dep", "", 200},
		{"GET", "/api/v1/tribunais/config", "cen", "", 403},
		{"PUT", "/api/v1/tribunais/config?dry_run=1", "dep", cfgYAML, 200},
		{"PUT", "/api/v1/tribunais/config?dry_run=1", "cen", cfgYAML, 403},
		{"PUT", "/api/v1/tribunais/config?dry_run=1", "adm", cfgYAML, 200},
		{"POST", "/api/v1/bloqueios", "dep", `{"saida":"n1","chave":"8.05:PJE"}`, 403},
		{"POST", "/api/v1/bloqueios", "cen", `{"saida":"n1","chave":"8.05:PJE"}`, 201},
		{"DELETE", "/api/v1/bloqueios/n1/8.05:PJE", "cen", "", 204},
		{"DELETE", "/api/v1/reservas/8.05:PJE/c1", "dep", "", 403},
		{"DELETE", "/api/v1/reservas/8.05:PJE/c1", "cen", "", 204},
		{"DELETE", "/api/v1/reservas/8.05:PJE/c1", "cen", "", 204}, // idempotente
	}
	for _, c := range cases {
		if w := do(h, c.method, c.path, c.token, c.body); w.Code != c.want {
			t.Errorf("%s %s [%s] = %d, want %d (%s)", c.method, c.path, c.token, w.Code, c.want, w.Body)
		}
	}
}

func TestHTTPLoteMisto(t *testing.T) {
	_, h := httpEnv(t, node("n1", 10, 1))
	body := `[
	  {"chave":"8.26:ESAJ","conta":"a","ttl_segundos":60},
	  {"chave":"8.26:ESAJ","conta":"b","ttl_segundos":60},
	  {"chave":"9.99:XXX","conta":"c","ttl_segundos":60}]`
	w := do(h, "POST", "/api/v1/reservas/lote", "cen", body)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var out []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 3 {
		t.Fatalf("%v %s", err, w.Body)
	}
	if out[0]["ok"] != true || out[0]["saida"] != "n1" || out[0]["proxy_url"] == nil {
		t.Errorf("item 0: %v", out[0])
	}
	if out[1]["ok"] != false || out[1]["codigo"] != "sem_vaga" || out[1]["proxima_vaga_em"] == nil {
		t.Errorf("item 1: %v", out[1])
	}
	if out[2]["ok"] != false || out[2]["codigo"] != "chave_desconhecida" {
		t.Errorf("item 2: %v", out[2])
	}
}

func TestHTTPReserva409(t *testing.T) {
	_, h := httpEnv(t, node("n1", 10, 1))
	do(h, "POST", "/api/v1/reservas", "cen", `{"chave":"8.26:ESAJ","conta":"a","ttl_segundos":60}`)
	w := do(h, "POST", "/api/v1/reservas", "cen", `{"chave":"8.26:ESAJ","conta":"b","ttl_segundos":60}`)
	var b map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &b)
	if w.Code != 409 || b["codigo"] != "sem_vaga" || b["proxima_vaga_em"] == nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestHTTPPutConfigDryRun(t *testing.T) {
	_, h := httpEnv(t, node("n1", 10, 1))
	next := `
tribunais:
  - {chave: "8.05:PJE", rotulo: "TJBA-PJe", hosts: ["*.tjba.jus.br"], vagas_por_ip: 3, teto_diario_por_ip: 800, intervalo_s: 3}
  - {chave: "8.19:PROJUDI"}
`
	w := do(h, "PUT", "/api/v1/tribunais/config?dry_run=1", "dep", next)
	var d reservas.Diff
	_ = json.Unmarshal(w.Body.Bytes(), &d)
	if w.Code != 200 || d.Aplicado || strings.Join(d.Adicionados, ",") != "8.19:PROJUDI" ||
		strings.Join(d.Removidos, ",") != "8.26:ESAJ" || strings.Join(d.Alterados, ",") != "8.05:PJE" {
		t.Fatalf("dry-run: %d %s", w.Code, w.Body)
	}
	if g := do(h, "GET", "/api/v1/tribunais/config", "dep", ""); strings.Contains(g.Body.String(), "PROJUDI") {
		t.Fatal("dry_run não deve aplicar")
	}

	w = do(h, "PUT", "/api/v1/tribunais/config", "dep", next)
	_ = json.Unmarshal(w.Body.Bytes(), &d)
	if w.Code != 200 || !d.Aplicado {
		t.Fatalf("apply: %d %s", w.Code, w.Body)
	}
	g := do(h, "GET", "/api/v1/tribunais/config", "dep", "")
	if g.Header().Get("Content-Type") != "application/yaml" || !strings.Contains(g.Body.String(), "PROJUDI") {
		t.Fatalf("GET config: %s %s", g.Header().Get("Content-Type"), g.Body)
	}

	if w := do(h, "PUT", "/api/v1/tribunais/config", "dep", `tribunais: [{chave: "x"}]`); w.Code != 400 {
		t.Fatalf("config inválida deve dar 400, deu %d", w.Code)
	}
}

func TestHTTPTribunaisStatus(t *testing.T) {
	e, h := httpEnv(t, node("n1", 10, 1), node("n2", 10, 1))
	do(h, "POST", "/api/v1/reservas", "cen", `{"chave":"8.05:PJE","conta":"c1","ttl_segundos":60}`)
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n2", Chave: "8.05:PJE", Minutos: 5, Motivo: "x"}); err != nil {
		t.Fatal(err)
	}
	w := do(h, "GET", "/api/v1/tribunais", "cen", "")
	var out []reservas.StatusTribunal
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) != 2 {
		t.Fatalf("%v %s", err, w.Body)
	}
	p := out[0]
	if p.Chave != "8.05:PJE" || p.Rotulo != "TJBA-PJe" || p.Ocupacao.Ativas != 1 || p.Ocupacao.Total != 4 ||
		len(p.Reservas) != 1 || len(p.UsoDiario) != 1 || len(p.Bloqueios) != 1 || p.Bloqueios[0].SegundosRestantes != 300 {
		t.Fatalf("status: %+v", p)
	}
}
