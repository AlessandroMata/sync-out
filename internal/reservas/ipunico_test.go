package reservas_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/api"
	"github.com/Resinat/Resin/internal/reservas"
)

var ctx = context.Background()

const ipRepetido = "5.5.5.5"

// ipuEnv: n1 (prio 10) e n2 (prio 20); ESAJ tem 1 vaga por node, então a→n1 e b→n2.
// compartilha(h) diz se a saída de hash h mede o IP repetido; senão mede um IP próprio.
func ipuEnv(t *testing.T, o reservas.Options, compartilha func(h string) bool, n1, n2 reservas.NodeInfo) env {
	t.Helper()
	var e env
	o.IPUnicoEspera = time.Millisecond
	o.Medir = func(_ context.Context, conta string) (string, error) {
		h, _ := e.be.lease(conta)
		if compartilha(h) {
			return ipRepetido, nil
		}
		return fmt.Sprintf("7.7.%d.%s", len(h), h[1:2]), nil
	}
	n2.Priority = 20
	e = setupOpt(t, o, cfgYAML, n1, n2)
	for _, c := range []string{"a", "b"} {
		if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: c, TTLSegundos: 3600}); err != nil {
			t.Fatal(err)
		}
	}
	if h, _ := e.be.lease("a"); h != n1.Hash {
		t.Fatalf("a deveria cair no n1, caiu em %s", h)
	}
	return e
}

func ate(prefixo string, n int) func(string) bool {
	return func(h string) bool { return len(h) == 2 || (strings.HasPrefix(h, prefixo) && len(h) <= n) }
}

func contar(e env, tipo, saida string) int {
	e.st.mu.Lock()
	defer e.st.mu.Unlock()
	n := 0
	for _, ev := range e.st.evs {
		if ev.Tipo == tipo && (saida == "" || ev.Saida == saida) {
			n++
		}
	}
	return n
}

func nordN(h string, numero int) reservas.NodeInfo { n := nord(h); n.Numero = numero; return n }

func TestMedicaoPeloProxyDaConta(t *testing.T) {
	var reqs atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("publica.a:tok"))
		if r.Header.Get("Proxy-Authorization") != want || r.URL.String() != "http://cf.test/cdn-cgi/trace" {
			t.Errorf("pedido inesperado: %s %s auth=%q", r.Method, r.URL, r.Header.Get("Proxy-Authorization"))
		}
		fmt.Fprint(w, "fl=1\nip=1.2.3.4\nts=1\n")
	}))
	defer proxy.Close()
	o := optRot()
	o.MedirProxy, o.MedirToken, o.MedirURL = proxy.URL, "tok", "http://cf.test/cdn-cgi/trace"
	e := setupOpt(t, o, cfgYAML, nord("n1"))
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 600}); err != nil {
		t.Fatal(err)
	}
	e.m.MedirContas(ctx, "") // só "a" tem reserva: nenhuma outra conta é medida
	if reqs.Load() != 1 {
		t.Fatalf("pedidos ao proxy = %d, quer 1", reqs.Load())
	}
	s := e.m.Saidas()[0]
	if s.IPConta == nil || s.IPConta.IP != "1.2.3.4" || s.IPConta.Conta != "a" || s.IPConta.Origem != "proprio" || !s.Unico {
		t.Fatalf("saída %+v ip_conta %+v", s, s.IPConta)
	}
	if s.IP == "1.2.3.4" {
		t.Fatalf("o IP do probe não deve ser trocado pelo da conta")
	}
}

func TestMedicaoFalhaNaoContaComoDuplicidade(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	if _, err := e.m.IPMedido(reservas.IPMedidoPedido{Conta: "b", IP: "6.6.6.6"}); err != nil {
		t.Fatal(err)
	}
	// medição própria que falha: a medição anterior de b (6.6.6.6) permanece, sem duplicar nada
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvIPDuplicado, "") != 0 {
		t.Fatalf("eventos: %v", e.st.tipos())
	}
}

func TestPostIPMedido(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), nordN("n2", 2))
	mux := http.NewServeMux()
	api.RegisterReservasRoutes(mux, e.m, api.ScopedTokens{Admin: "adm", Central: "cen"}, 1<<20)
	post := func(tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/ip-medido", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := post("cen", `{"conta":"b","ip":"9.9.9.9","medido_em":"2026-12-18T15:00:00Z"}`); w.Code != 201 ||
		!strings.Contains(w.Body.String(), `"saida":"lista/n2"`) || !strings.Contains(w.Body.String(), `"origem":"central"`) {
		t.Fatalf("201 esperado: %d %s", w.Code, w.Body)
	}
	if w := post("cen", `{"conta":"zzz","ip":"9.9.9.9"}`); w.Code != 404 {
		t.Fatalf("conta sem reserva: %d %s", w.Code, w.Body)
	}
	if w := post("cen", `{"conta":"b","ip":"nao-e-ip"}`); w.Code != 400 {
		t.Fatalf("ip inválido: %d", w.Code)
	}
	if w := post("errado", `{"conta":"b","ip":"9.9.9.9"}`); w.Code != 403 {
		t.Fatalf("token errado: %d", w.Code)
	}
	for _, s := range e.m.Saidas() {
		if s.Saida == "lista/n2" && (s.IPConta == nil || s.IPConta.IP != "9.9.9.9" || s.IPConta.Origem != "central") {
			t.Fatalf("ip_conta %+v", s.IPConta)
		}
	}
}

func TestDuplicidadeSoEventoSemRotacaoAuto(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	e := ipuEnv(t, o, ate("n2", 99), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	for _, s := range e.m.Saidas() {
		if s.Unico {
			t.Fatalf("%s deveria estar com IP repetido", s.Saida)
		}
	}
	e.m.VerificarIPUnico(ctx)
	e.m.VerificarIPUnico(ctx) // dedup 1/h
	eq(t, e.st.tipos(), []string{reservas.EvIPDuplicado})
	if ev := e.st.ultimo(); ev.IPAntigo != ipRepetido || ev.Conta != "a,b" {
		t.Fatalf("evento %+v", ev)
	}
}

func TestMedicaoVelhaNaoConta(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	e.ck.advance(6 * time.Minute)
	e.m.VerificarIPUnico(ctx)
	if len(e.st.tipos()) != 0 {
		t.Fatalf("medição com mais de 5 min não vale: %v", e.st.tipos())
	}
}

func TestTrocaASaidaComMenosReservas(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 2), nordN("n1", 1), nordN("n2", 2))
	for _, c := range []string{"c", "d"} { // PJE: 2 vagas, cai no n1 (prio 10): n1 fica com 3 reservas, n2 com 1
		if _, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: c, TTLSegundos: 3600}); err != nil {
			t.Fatal(err)
		}
	}
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvRotacaoConcluida, "lista/n2") != 1 || contar(e, reservas.EvRotacaoConcluida, "lista/n1") != 0 {
		t.Fatalf("deveria trocar só a n2 (menos reservas): %v", e.st.tipos())
	}
}

func TestEmpateTrocaONumeroMaior(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n1", 2), nordN("n1", 5), nordN("n2", 2)) // 1 reserva cada; n1 tem o número maior
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvRotacaoConcluida, "lista/n1") != 1 {
		t.Fatalf("empate: troca a de número maior (n1): %v", e.st.tipos())
	}
}

func TestRepeteAteFicarUnicoSemConsumirTetos(t *testing.T) {
	// n2 continua repetindo nas 2 primeiras trocas (hash "n2b", "n2bb"); na 3ª fica único
	e := ipuEnv(t, optRot(), ate("n2", 4), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if n := contar(e, reservas.EvRotacaoConcluida, "lista/n2"); n != 3 {
		t.Fatalf("trocas = %d, quer 3: %v", n, e.st.tipos())
	}
	if contar(e, reservas.EvIPUnicoFalhou, "") != 0 {
		t.Fatalf("não deveria falhar: %v", e.st.tipos())
	}
	if ev := e.st.ultimo(); ev.Motivo != "ip_unico" {
		t.Fatalf("motivo %q", ev.Motivo)
	}
	for _, s := range e.m.Saidas() {
		if !s.Unico {
			t.Fatalf("%s ainda repetida", s.Saida)
		}
	}
	// 3 trocas seguidas não consomem 1/30min por node nem 3/h
	if e.m.TetoNode("lista/n2") || e.m.TetoGlobal() {
		t.Fatalf("o fluxo ip único consumiu os tetos da rotação por bloqueio")
	}
}

func TestTetoDeTentativasEPausa(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), nordN("n2", 2)) // n2 nunca fica único
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if n := contar(e, reservas.EvRotacaoConcluida, "lista/n2"); n != 6 {
		t.Fatalf("trocas = %d, quer 6 (RESIN_IPUNICO_MAX_TENTATIVAS)", n)
	}
	if contar(e, reservas.EvIPUnicoFalhou, "lista/n2") != 1 {
		t.Fatalf("faltou ip_unico_falhou: %v", e.st.tipos())
	}
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx) // n2 está em pausa de 30 min: não troca de novo
	if n := contar(e, reservas.EvRotacaoConcluida, "lista/n2"); n != 6 {
		t.Fatalf("n2 em pausa foi trocada de novo: %d", n)
	}
}

func TestIPProibidoRotacionaNordvpn(t *testing.T) {
	o := optRot()
	o.IPsProibidos = []string{ipRepetido}
	e := ipuEnv(t, o, func(h string) bool { return h == "n2" }, nordN("n1", 1), nordN("n2", 2)) // só n2 mede o IP proibido
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvIPProibido, "lista/n2") != 1 || contar(e, reservas.EvRotacaoConcluida, "lista/n2") != 1 {
		t.Fatalf("eventos: %v", e.st.tipos())
	}
	if contar(e, reservas.EvIPDuplicado, "") != 0 {
		t.Fatalf("proibido sozinho não é duplicado: %v", e.st.tipos())
	}
}

func TestIPProibidoDesabilitaSaidaNaoNordvpn(t *testing.T) {
	o := optRot()
	o.IPsProibidos = []string{ipRepetido}
	n2 := nordN("n2", 2)
	n2.Provedor = "manual"
	e := ipuEnv(t, o, func(h string) bool { return h == "n2" }, nordN("n1", 1), n2)
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvIPProibido, "") != 1 || contar(e, reservas.EvRotacaoIniciada, "") != 0 {
		t.Fatalf("eventos: %v", e.st.tipos())
	}
	if !e.st.ativo("n2", chaveESAJ) || !e.st.ativo("n2", "8.05:PJE") {
		t.Fatalf("saída não-nordvpn com IP proibido deveria ficar bloqueada em todos os tribunais")
	}
}

func TestNaoMexeNaDiretaNemEmNaoNordvpn(t *testing.T) {
	n2 := nordN("n2", 2)
	n2.Provedor = "manual" // duplicada, mas não nordvpn
	e := ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), n2)
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvRotacaoConcluida, "lista/n2") != 0 {
		t.Fatalf("mexeu em saída não nordvpn: %v", e.st.tipos())
	}
	if contar(e, reservas.EvRotacaoConcluida, "lista/n1") != 1 { // a nordvpn do par é a trocada
		t.Fatalf("deveria trocar a n1: %v", e.st.tipos())
	}

	d := nordN("n2", 2)
	d.Tag = "lista/direta-242"
	e = ipuEnv(t, optRot(), ate("n2", 99), nordN("n1", 1), d)
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvRotacaoConcluida, "lista/direta-242") != 0 {
		t.Fatalf("mexeu na direta-242: %v", e.st.tipos())
	}
}

func TestTrocaRespeitaOMutex(t *testing.T) {
	e := ipuEnv(t, optRot(), ate("n2", 2), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	solta := e.m.LockTroca() // outra troca em andamento
	feito := make(chan struct{})
	go func() { e.m.VerificarIPUnico(ctx); close(feito) }()
	select {
	case <-feito:
		t.Fatal("trocou com o mutex de troca ocupado")
	case <-time.After(150 * time.Millisecond):
	}
	if contar(e, reservas.EvRotacaoIniciada, "") != 0 {
		t.Fatalf("rotação iniciou sem o mutex: %v", e.st.tipos())
	}
	solta()
	select {
	case <-feito:
	case <-time.After(5 * time.Second):
		t.Fatal("não concluiu depois de liberar o mutex")
	}
	if contar(e, reservas.EvRotacaoConcluida, "lista/n2") != 1 {
		t.Fatalf("eventos: %v", e.st.tipos())
	}
}

func TestSemRotacaoAutoNaoTroca(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	e := ipuEnv(t, o, ate("n2", 99), nordN("n1", 1), nordN("n2", 2))
	e.m.MedirContas(ctx, "")
	e.m.VerificarIPUnico(ctx)
	if contar(e, reservas.EvRotacaoIniciada, "") != 0 {
		t.Fatalf("RESIN_ROTACAO_AUTO=false não deve rotacionar: %v", e.st.tipos())
	}
}
