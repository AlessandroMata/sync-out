package reservas_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/api"
	"github.com/Resinat/Resin/internal/reservas"
	"github.com/Resinat/Resin/internal/service"
	"github.com/Resinat/Resin/internal/state"
)

const chaveESAJ = "8.26:ESAJ"

// --- fakes (rotation side) ---

func (b *fakeBackend) TrocarIP(hash string) (reservas.Troca, error) {
	if b.trocar != nil {
		return b.trocar(b, hash)
	}
	return b.trocaPadrao(hash)
}

// trocaPadrao models a successful swap: new hash "<hash>b", new IP "9.9.<ip>", leases follow.
func (b *fakeBackend) trocaPadrao(hash string) (reservas.Troca, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.nodes {
		if b.nodes[i].Hash != hash {
			continue
		}
		old := b.nodes[i]
		b.nodes[i].Hash, b.nodes[i].IP = hash+"b", "9.9."+old.IP
		for c, h := range b.leases {
			if h == hash {
				b.leases[c] = hash + "b"
			}
		}
		return reservas.Troca{HashAntigo: hash, HashNovo: hash + "b", IPAntigo: old.IP, IPNovo: b.nodes[i].IP,
			ServidorAntigo: "s-" + hash, ServidorNovo: "s-" + hash + "b"}, nil
	}
	return reservas.Troca{}, errors.New("node não existe")
}

func (s *fakeStore) InsertEvento(e state.Evento) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = int64(len(s.evs) + 1)
	s.evs = append(s.evs, e)
	return e.ID, nil
}

func (s *fakeStore) ListEventos(desde int64, limite int, tipo string, aposNs int64) ([]state.Evento, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []state.Evento{}
	for _, e := range s.evs {
		if e.ID > desde && (tipo == "" || e.Tipo == tipo) && e.QuandoNs >= aposNs && len(out) < limite {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *fakeStore) ativo(hash, chave string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.rows {
		if b.LiberadoEmNs == 0 && b.NodeHash == hash && b.Chave == chave {
			return true
		}
	}
	return false
}

func (s *fakeStore) MigrarNodeHash(old, novo string) error {
	for k, r := range s.rsv {
		if r.NodeHash == old {
			r.NodeHash = novo
			s.rsv[k] = r
		}
	}
	for i, b := range s.rows {
		if b.NodeHash == old && b.LiberadoEmNs == 0 {
			s.rows[i].NodeHash = novo
		}
	}
	for k, n := range s.uso {
		p := strings.Split(k, "|")
		if p[1] == old {
			delete(s.uso, k)
			s.uso[p[0]+"|"+novo+"|"+p[2]] += n
		}
	}
	return nil
}

func (s *fakeStore) tipos() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.evs {
		out = append(out, e.Tipo)
	}
	return out
}

func (s *fakeStore) ultimo() state.Evento {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.evs[len(s.evs)-1]
}

// --- helpers ---

func nord(h string) reservas.NodeInfo {
	n := node(h, 10, 1)
	n.Tag, n.Tipo, n.Provedor = "lista/"+h, "vpn", "nordvpn"
	return n
}

func optRot() reservas.Options {
	return reservas.Options{ProxyURL: "http://sync-out:2260", Maquina: "m1", Sincrono: true,
		RotacaoAuto: true, RotacaoPorNodeMin: 30, RotacaoPorHora: 3}
}

func bloq(t *testing.T, e env, saida, chave string) {
	t.Helper()
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: saida, Chave: chave, Minutos: 15}); err != nil {
		t.Fatal(err)
	}
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// --- tests ---

func TestRotacaoGatilhoSoQuandoTodasVpnBloqueadas(t *testing.T) {
	dc := node("n3", 10, 1) // datacenter livre: não conta como vpn elegível
	dc.Tipo = "datacenter"
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"), nord("n2"), dc)
	bloq(t, e, "lista/n1", chaveESAJ)
	eq(t, e.st.tipos(), nil) // n2 ainda livre
	e.ck.advance(time.Minute)
	bloq(t, e, "lista/n2", chaveESAJ)
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
	// trocou a bloqueada há mais tempo (n1); desbloqueou n1 nessa chave; n2 segue bloqueada
	if e.st.ativo("n1b", chaveESAJ) {
		t.Fatal("bloqueio da saída trocada deveria ter sido removido")
	}
	if e.st.ativo("n1", chaveESAJ) {
		t.Fatal("bloqueio do hash antigo não migrou")
	}
	if !e.st.ativo("n2", chaveESAJ) {
		t.Fatal("n2 deveria seguir bloqueada")
	}
	if ev := e.st.ultimo(); ev.Saida != "lista/n1" || ev.Chave != chaveESAJ || ev.IPNovo != "9.9.10.0.0.1" {
		t.Fatalf("evento inesperado: %+v", ev)
	}
}

func TestRotacaoNuncaTrocaNaoNordvpn(t *testing.T) {
	outro := nord("n1")
	outro.Provedor = "remote"
	e := setupOpt(t, optRot(), cfgYAML, outro)
	bloq(t, e, "lista/n1", chaveESAJ)
	eq(t, e.st.tipos(), []string{reservas.EvTribunalParado})
	if e.st.ultimo().Motivo != "sem_saida_nordvpn" {
		t.Fatalf("motivo: %+v", e.st.ultimo())
	}
	if _, err := e.m.TrocarIP("lista/n1"); codigo(t, err).Codigo != "saida_nao_nordvpn" {
		t.Fatalf("err=%v", err)
	}
	if _, err := e.m.TrocarIP("lista/zzz"); codigo(t, err).Status != 404 {
		t.Fatalf("err=%v", err)
	}
}

func TestRotacaoAutoDesligada(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	e := setupOpt(t, o, cfgYAML, nord("n1"))
	bloq(t, e, "lista/n1", chaveESAJ)
	eq(t, e.st.tipos(), nil)
}

func TestRotacaoTetoPorHora(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"), nord("n2"), nord("n3"), nord("n4"))
	for _, n := range []string{"n1", "n2", "n3", "n4"} {
		bloq(t, e, "lista/"+n, chaveESAJ)
		e.ck.advance(time.Minute)
	}
	// 4º bloqueio fechou o tribunal: 1ª troca. Re-bloqueia a trocada: 2ª e 3ª; a 4ª passa do teto.
	for i := 0; i < 3; i++ {
		for _, n := range e.be.Nodes() {
			if !e.st.ativo(n.Hash, chaveESAJ) {
				bloq(t, e, n.Tag, chaveESAJ)
			}
		}
		e.ck.advance(time.Minute)
	}
	n := 0
	for _, tp := range e.st.tipos() {
		if tp == reservas.EvRotacaoConcluida {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("trocas=%d, want 3 (%v)", n, e.st.tipos())
	}
	if ev := e.st.ultimo(); ev.Tipo != reservas.EvTribunalParado || ev.Motivo != "teto_por_hora" || ev.Chave != chaveESAJ {
		t.Fatalf("último evento: %+v", ev)
	}
	e.ck.advance(time.Hour) // janela da hora passou; bloqueios vencidos
	e.m.Saidas()            // varre os vencidos
	for _, n := range e.be.Nodes() {
		if !e.st.ativo(n.Hash, chaveESAJ) {
			bloq(t, e, n.Tag, chaveESAJ)
		}
	}
	if e.st.ultimo().Tipo != reservas.EvRotacaoConcluida {
		t.Fatalf("depois da hora deveria trocar: %v", e.st.tipos())
	}
}

func TestRotacaoTetoPorNode(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"))
	bloq(t, e, "lista/n1", chaveESAJ) // troca #1
	e.ck.advance(5 * time.Minute)
	bloq(t, e, "lista/n1", chaveESAJ) // mesmo node < 30 min
	if ev := e.st.ultimo(); ev.Tipo != reservas.EvTribunalParado || ev.Motivo != "teto_por_node" {
		t.Fatalf("último evento: %+v", ev)
	}
	e.ck.advance(31 * time.Minute)
	bloq(t, e, "lista/n1", chaveESAJ)
	if e.st.ultimo().Tipo != reservas.EvRotacaoConcluida {
		t.Fatalf("após 30 min deveria trocar: %v", e.st.tipos())
	}
}

func TestRotacaoMutexUmaTrocaPorVez(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"), nord("n2"), nord("n3"), nord("n4"))
	var cur, max atomic.Int32
	e.be.trocar = func(b *fakeBackend, h string) (reservas.Troca, error) {
		c := cur.Add(1)
		for m := max.Load(); c > m && !max.CompareAndSwap(m, c); m = max.Load() {
		}
		time.Sleep(15 * time.Millisecond)
		cur.Add(-1)
		return b.trocaPadrao(h)
	}
	var wg sync.WaitGroup
	for _, n := range []string{"n1", "n2", "n3", "n4"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.m.TrocarIP("lista/" + n); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if max.Load() != 1 {
		t.Fatalf("trocas simultâneas: %d", max.Load())
	}
}

func TestRotacaoMigraReservaLeaseBloqueioEUso(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	e := setupOpt(t, o, cfgYAML, nord("n1"))
	r, err := e.m.Reservar(ped(chaveESAJ, "c1"))
	if err != nil {
		t.Fatal(err)
	}
	bloq(t, e, r.SaidaTag, "8.05:PJE")
	resp, err := e.m.TrocarIP(r.SaidaTag)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Saida != "lista/n1" || resp.IPAntigo != "10.0.0.1" || resp.IPNovo != "9.9.10.0.0.1" || resp.ServidorNovo != "s-n1b" {
		t.Fatalf("resp: %+v", resp)
	}
	if h, _ := e.be.lease("c1"); h != "n1b" {
		t.Fatalf("lease aponta para %q", h)
	}
	if ativos, _ := e.st.ListBloqueios(); !e.st.ativo("n1b", "8.05:PJE") || len(ativos) != 1 {
		t.Fatalf("bloqueios: %v", ativos)
	}
	for k := range e.st.uso {
		if !strings.Contains(k, "|n1b|") {
			t.Fatalf("uso não migrou: %v", e.st.uso)
		}
	}
	// a reserva segue viva no hash novo; renovar não troca de saída
	r2, err := e.m.Reservar(ped(chaveESAJ, "c1"))
	if err != nil || r2.Saida != "n1b" || r2.IP != "9.9.10.0.0.1" {
		t.Fatalf("renovação: %+v err=%v", r2, err)
	}
	if got := e.m.Saidas(); len(got) != 1 || got[0].Hash != "n1b" || got[0].Saida != "lista/n1" || len(got[0].Bloqueios) != 1 || got[0].ReservasAtivas != 1 {
		t.Fatalf("saidas: %+v", got)
	}
}

func TestRotacaoEventoAntesEDepois(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"))
	var durante []string
	e.be.trocar = func(b *fakeBackend, h string) (reservas.Troca, error) {
		durante = e.st.tipos()
		return b.trocaPadrao(h)
	}
	if _, err := e.m.TrocarIP("lista/n1"); err != nil {
		t.Fatal(err)
	}
	eq(t, durante, []string{reservas.EvRotacaoIniciada})
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
}

func TestRotacaoFalhaDaApiNaoDerrubaNodeAntigo(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"))
	if _, err := e.m.Reservar(ped(chaveESAJ, "c1")); err != nil {
		t.Fatal(err)
	}
	e.be.trocar = func(*fakeBackend, string) (reservas.Troca, error) {
		return reservas.Troca{}, errors.New("api nordvpn: 503")
	}
	bloq(t, e, "lista/n1", "8.05:PJE") // fecha o tribunal PJE: tenta trocar e falha
	if ev := e.st.ultimo(); ev.Tipo != reservas.EvRotacaoFalhou || !strings.Contains(ev.Motivo, "503") {
		t.Fatalf("evento: %+v", ev)
	}
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoFalhou})
	_, err := e.m.TrocarIP("lista/n1")
	if ce := codigo(t, err); ce.Codigo != "troca_falhou" || !strings.Contains(ce.Mensagem, "503") {
		t.Fatalf("err=%v", err)
	}
	if ns := e.be.Nodes(); len(ns) != 1 || ns[0].Hash != "n1" {
		t.Fatalf("node antigo foi alterado: %+v", ns)
	}
	if h, _ := e.be.lease("c1"); h != "n1" {
		t.Fatalf("lease mudou: %q", h)
	}
	if !e.st.ativo("n1", "8.05:PJE") {
		t.Fatal("bloqueio sumiu")
	}
}

func TestRotacaoWebhook(t *testing.T) {
	got := make(chan reservas.EventoResp, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev reservas.EventoResp
		if json.NewDecoder(r.Body).Decode(&ev) == nil {
			got <- ev
		}
	}))
	defer srv.Close()
	o := optRot()
	o.WebhookURL = srv.URL
	e := setupOpt(t, o, cfgYAML, nord("n1"))
	if _, err := e.m.TrocarIP("lista/n1"); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case ev := <-got:
			seen[ev.Tipo] = ev.Saida == "lista/n1" && ev.Quando != "" && ev.ID > 0
		case <-time.After(3 * time.Second):
			t.Fatalf("webhook não recebeu: %v", seen)
		}
	}
	if !seen[reservas.EvRotacaoIniciada] || !seen[reservas.EvRotacaoConcluida] {
		t.Fatalf("seen=%v", seen)
	}
}

func TestEventosEAcaoViaHTTP(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"))
	mux := http.NewServeMux()
	api.RegisterReservasRoutes(mux, e.m, api.ScopedTokens{Admin: "adm", Central: "cen"}, 1<<20)
	mux.Handle("POST /api/v1/saidas/{saida}/actions/trocar-ip", api.HandleTrocarIP(&service.ControlPlaneService{Reservas: e.m}))
	do := func(method, url, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	if w := do("POST", "/api/v1/saidas/lista%2Fn1/actions/trocar-ip", "adm"); w.Code != 200 || !strings.Contains(w.Body.String(), `"ip_novo":"9.9.10.0.0.1"`) {
		t.Fatalf("trocar-ip: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/api/v1/eventos", "cen"); w.Code != 200 {
		t.Fatalf("eventos central: %d", w.Code)
	}
	if w := do("GET", "/api/v1/eventos", "x"); w.Code != 403 {
		t.Fatalf("eventos token errado: %d", w.Code)
	}
	w := do("GET", "/api/v1/eventos?desde=1&limite=5", "adm")
	var body struct{ Items []reservas.EventoResp }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Items) != 1 || body.Items[0].Tipo != reservas.EvRotacaoConcluida || body.Items[0].ID != 2 {
		t.Fatalf("eventos desde=1: %s", w.Body)
	}
	w = do("GET", "/api/v1/eventos?tipo=rotacao_iniciada", "adm")
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Items) != 1 || body.Items[0].Tipo != reservas.EvRotacaoIniciada {
		t.Fatalf("eventos tipo: %s", w.Body)
	}
}

func TestEventosContratoSync(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"))
	if _, err := e.m.TrocarIP("lista/n1"); err != nil {
		t.Fatal(err)
	}
	evs, err := e.m.Eventos(0, 10, "")
	if err != nil || len(evs) != 2 {
		t.Fatalf("eventos: %v %v", evs, err)
	}
	if evs[0].ID >= evs[1].ID {
		t.Fatalf("ids não crescem: %d %d", evs[0].ID, evs[1].ID)
	}
	c := evs[1]
	if c.Tipo != reservas.EvRotacaoConcluida || c.Saida != "lista/n1" || c.SaidaTag != "n1" ||
		c.HashAntigo != "n1" || c.HashNovo != "n1b" || c.IPAntigo == "" || c.IPNovo == "" || c.Motivo != "manual" || c.Quando == "" {
		t.Fatalf("evento incompleto: %+v", c)
	}
	// desde é exclusivo: id > desde
	rest, _ := e.m.Eventos(evs[0].ID, 10, "")
	if len(rest) != 1 || rest[0].ID != evs[1].ID {
		t.Fatalf("desde deveria ser exclusivo: %+v", rest)
	}
	if none, _ := e.m.Eventos(evs[1].ID, 10, ""); len(none) != 0 {
		t.Fatalf("esperava vazio: %+v", none)
	}
}

func TestPonteNaoRotacionaNemContaComoTribunal(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML+`  - {chave: "0.00:PONTE", rotulo: "ponte-x", hosts: ["ponte.local"]}
`, nord("n1"), nord("n2"))
	bloq(t, e, "lista/n1", reservas.ChavePonte)
	bloq(t, e, "lista/n2", reservas.ChavePonte) // todas as saídas barradas
	if tipos := e.st.tipos(); len(tipos) != 0 {
		t.Fatalf("ponte não pode disparar rotação nem tribunal_parado: %v", tipos)
	}
	r := e.m.Blacklist("", "", "")
	if r.Resumo.Tribunais != 0 || r.Resumo.IPsBarrados != 0 || len(r.Resumo.ChavesSemSaida) != 0 {
		t.Fatalf("resumo conta ponte: %+v", r.Resumo)
	}
	if len(r.Items) != 2 || r.Items[0].Rotulo != reservas.RotuloPonte {
		t.Fatalf("itens: %+v", r.Items)
	}
	bloq(t, e, "lista/n1", chaveESAJ)
	r = e.m.Blacklist("", "", "")
	if r.Resumo.Tribunais != 1 || r.Resumo.IPsBarrados != 1 {
		t.Fatalf("resumo com tribunal real: %+v", r.Resumo)
	}
	for _, s := range e.m.Status() {
		if s.Chave == reservas.ChavePonte && (s.Rotulo != reservas.RotuloPonte || !s.Tecnica) {
			t.Fatalf("status ponte: %+v", s)
		}
	}
}

func TestRotacaoEscolheBloqueadaHaMaisTempoPorInicio(t *testing.T) {
	e := setupOpt(t, optRot(), cfgYAML, nord("n1"), nord("n2"))
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "lista/n1", Chave: chaveESAJ, Minutos: 60}); err != nil {
		t.Fatal(err)
	}
	e.ck.advance(time.Minute)
	// n2 bloqueada depois, mas vence antes (menor ate): por "ate" seria a escolhida
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "lista/n2", Chave: chaveESAJ, Minutos: 5}); err != nil {
		t.Fatal(err)
	}
	if e.st.ativo("n1b", chaveESAJ) || !e.st.ativo("n2", chaveESAJ) {
		t.Fatalf("deveria trocar n1 (bloqueada há mais tempo): %v", e.st.tipos())
	}
}

func TestTribunalParadoDedupa10Min(t *testing.T) {
	outro := nord("n1")
	outro.Provedor = "remote"
	e := setupOpt(t, optRot(), cfgYAML, outro)
	bloq(t, e, "lista/n1", chaveESAJ)
	e.ck.advance(time.Minute)
	bloq(t, e, "lista/n1", chaveESAJ) // re-bloqueio: mesmo (chave, motivo) dentro de 10 min
	eq(t, e.st.tipos(), []string{reservas.EvTribunalParado})
	e.ck.advance(10 * time.Minute)
	bloq(t, e, "lista/n1", chaveESAJ)
	eq(t, e.st.tipos(), []string{reservas.EvTribunalParado, reservas.EvTribunalParado})
}

// --- troca por bloqueio em N tribunais ---

const cfgMulti = `
padrao: {vagas_por_ip: 1, teto_diario_por_ip: 500, descanso_minutos: 15, intervalo_s: 5}
tribunais:
  - {chave: "8.05:PJE", rotulo: "a"}
  - {chave: "8.19:PJE", rotulo: "b"}
  - {chave: "8.26:ESAJ", rotulo: "c"}
  - {chave: "0.00:PONTE", rotulo: "ponte"}
`

func optMulti(porHora int) reservas.Options {
	o := optRot()
	o.RotacaoMinTribunais, o.RotacaoPorHora = 3, porHora
	return o
}

func TestRotacaoMultiTribunais2NaoTroca3Troca(t *testing.T) {
	e := setupOpt(t, optMulti(3), cfgMulti, nord("n1"), nord("n2")) // n2 livre: sem gatilho de parada
	bloq(t, e, "lista/n1", "8.05:PJE")
	bloq(t, e, "lista/n1", "8.19:PJE")
	eq(t, e.st.tipos(), nil)
	bloq(t, e, "lista/n1", "8.26:ESAJ")
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
	ev := e.st.ultimo()
	if ev.Motivo != "bloqueios_em_n_tribunais" || ev.Chave != "8.05:PJE,8.19:PJE,8.26:ESAJ" || ev.Saida != "lista/n1" {
		t.Fatalf("evento: %+v", ev)
	}
	for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
		if e.st.ativo("n1b", c) || e.st.ativo("n1", c) {
			t.Fatalf("bloqueio de %s deveria ter caído com o IP novo", c)
		}
	}
}

func TestRotacaoMultiTribunaisIgnoraPonteEDesligaComZero(t *testing.T) {
	e := setupOpt(t, optMulti(3), cfgMulti, nord("n1"), nord("n2"))
	bloq(t, e, "lista/n1", "8.05:PJE")
	bloq(t, e, "lista/n1", "8.19:PJE")
	bloq(t, e, "lista/n1", "0.00:PONTE")
	eq(t, e.st.tipos(), nil)

	off := optMulti(3)
	off.RotacaoMinTribunais = 0
	e = setupOpt(t, off, cfgMulti, nord("n1"), nord("n2"))
	for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
		bloq(t, e, "lista/n1", c)
	}
	eq(t, e.st.tipos(), nil)
}

func TestRotacaoMultiTribunaisRespeitaTetos(t *testing.T) {
	// teto por node: n1 já trocou há < 30 min; 3 bloqueios no IP novo não trocam de novo
	e := setupOpt(t, optMulti(10), cfgMulti, nord("n1"), nord("n2"))
	for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
		bloq(t, e, "lista/n1", c)
	}
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
	for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
		bloq(t, e, "lista/n1", c)
	}
	if n := len(e.st.tipos()); n != 2 {
		t.Fatalf("teto por node violado: %v", e.st.tipos())
	}
	e.ck.advance(31 * time.Minute)
	for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
		bloq(t, e, "lista/n1", c)
	}
	if n := len(e.st.tipos()); n != 4 {
		t.Fatalf("depois da janela deveria trocar de novo: %v", e.st.tipos())
	}

	// teto global: 1 troca/hora; n2 espera
	e = setupOpt(t, optMulti(1), cfgMulti, nord("n1"), nord("n2"))
	for _, h := range []string{"lista/n1", "lista/n2"} {
		for _, c := range []string{"8.05:PJE", "8.19:PJE", "8.26:ESAJ"} {
			bloq(t, e, h, c)
		}
	}
	eq(t, e.st.tipos(), []string{reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
}
