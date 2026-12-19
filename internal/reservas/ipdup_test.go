package reservas_test

import (
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/reservas"
)

// mesmoIP makes n share the egress IP of o.
func mesmoIP(n, o reservas.NodeInfo) reservas.NodeInfo { n.IP = o.IP; return n }

func TestIPCompartilhadoVagaSomaDoisNodes(t *testing.T) {
	n1 := nord("n1")
	n2 := mesmoIP(nord("n2"), n1)
	e := setup(t, cfgYAML, n1, n2) // ESAJ: 1 vaga por IP
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "b", TTLSegundos: 60}); codigo(t, err).Codigo != "sem_vaga" {
		t.Fatalf("2ª reserva no mesmo IP deveria falhar: %v", err)
	}
	// com um IP distinto livre, a 2ª reserva passa
	e3 := setup(t, cfgYAML, n1, n2, nord("n3"))
	for _, c := range []string{"a", "b"} {
		if _, err := e3.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: c, TTLSegundos: 60}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e3.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "c", TTLSegundos: 60}); codigo(t, err).Codigo != "sem_vaga" {
		t.Fatalf("3ª reserva (2 IPs distintos) deveria falhar: %v", err)
	}
}

func TestIPCompartilhadoBloqueioVaiParaIrmao(t *testing.T) {
	n1 := nord("n1")
	n2 := mesmoIP(nord("n2"), n1)
	e := setup(t, cfgYAML, n1, n2)
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "lista/n1", Chave: chaveESAJ, Minutos: 15}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 60}); codigo(t, err).Codigo != "bloqueado" {
		t.Fatalf("irmão deveria estar bloqueado: %v", err)
	}
	for _, s := range e.m.Saidas() {
		if s.Estado != "bloqueado" || len(s.IPCompartilhadoCom) != 1 {
			t.Fatalf("saída %+v", s)
		}
	}
	// blacklist: o IP aparece uma vez, com as duas saídas
	bl := e.m.Blacklist("", "", "")
	if len(bl.Items) != 1 || len(bl.Items[0].Saidas) != 2 || bl.Resumo.IPsBarrados != 1 {
		t.Fatalf("blacklist %+v", bl)
	}
	// bloquear o irmão só estende o mesmo bloqueio
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "lista/n2", Chave: chaveESAJ, Minutos: 30}); err != nil {
		t.Fatal(err)
	}
	if bl = e.m.Blacklist("", "", ""); len(bl.Items) != 1 {
		t.Fatalf("bloqueio duplicado: %+v", bl.Items)
	}
	// desbloquear pelo irmão libera o IP
	_ = e.m.Desbloquear("lista/n2", chaveESAJ)
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 60}); err != nil {
		t.Fatal(err)
	}
}

func TestIPCompartilhadoUsoDiarioSoma(t *testing.T) {
	yml := `
padrao: {vagas_por_ip: 1, teto_diario_por_ip: 2, descanso_minutos: 15, intervalo_s: 5}
tribunais:
  - {chave: "8.26:ESAJ", rotulo: "TJSP-eSAJ", hosts: ["esaj.tjsp.jus.br"]}
`
	n1 := nord("n1")
	e := setup(t, yml, n1, mesmoIP(nord("n2"), n1))
	for _, c := range []string{"a", "b"} {
		if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: c, TTLSegundos: 1}); err != nil {
			t.Fatal(err)
		}
		e.ck.advance(2 * time.Second)
	}
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "c", TTLSegundos: 60}); codigo(t, err).Codigo != "teto_diario" {
		t.Fatalf("teto diário do IP deveria valer para os dois nodes: %v", err)
	}
}

func TestIPCompartilhadoSaidasElegiveisPorIP(t *testing.T) {
	n1 := nord("n1")
	e := setup(t, cfgYAML, n1, mesmoIP(nord("n2"), n1), nord("n3"))
	for _, st := range e.m.Status() {
		if st.Chave == chaveESAJ && st.SaidasElegiveis != 2 {
			t.Fatalf("saidas_elegiveis = %d, quer 2 (IPs distintos)", st.SaidasElegiveis)
		}
	}
}

func TestIPDuplicadoEventoComDedup(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	n1 := nord("n1")
	e := setupOpt(t, o, cfgYAML, n1, mesmoIP(nord("n2"), n1))
	e.m.VerificarDuplicados()
	e.m.VerificarDuplicados()
	eq(t, e.st.tipos(), []string{reservas.EvIPDuplicado}) // dedup 1/h; sem rotação (auto desligado)
	if ev := e.st.ultimo(); ev.Saida != "lista/n1" || ev.IPAntigo != n1.IP {
		t.Fatalf("evento %+v", ev)
	}
	e.ck.advance(61 * time.Minute)
	e.m.VerificarDuplicados()
	eq(t, e.st.tipos(), []string{reservas.EvIPDuplicado, reservas.EvIPDuplicado})
}

func TestIPDuplicadoCorrecaoAutomaticaTrocaNodeComMenosReservas(t *testing.T) {
	n1 := nord("n1")
	n2 := mesmoIP(nord("n2"), n1)
	n2.Priority = 20 // a reserva cai no n1
	e := setupOpt(t, optRot(), cfgYAML, n1, n2)
	if _, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 600}); err != nil {
		t.Fatal(err)
	}
	e.m.VerificarDuplicados()
	eq(t, e.st.tipos(), []string{reservas.EvIPDuplicado, reservas.EvRotacaoIniciada, reservas.EvRotacaoConcluida})
	if ev := e.st.ultimo(); ev.Saida != "lista/n2" || ev.Motivo != "ip_duplicado" {
		t.Fatalf("trocou a saída errada: %+v", ev)
	}
	e.m.VerificarDuplicados() // IPs agora distintos: nada a fazer
	if len(e.st.tipos()) != 3 {
		t.Fatalf("eventos extras: %v", e.st.tipos())
	}
}

func TestIPDuplicadoCorrecaoRespeitaTetoPorNode(t *testing.T) {
	n1 := nord("n1")
	e := setupOpt(t, optRot(), cfgYAML, n1, mesmoIP(nord("n2"), n1))
	if _, err := e.m.TrocarIP("lista/n2"); err != nil { // n2 trocado agora: teto por node
		t.Fatal(err)
	}
	e.be.mu.Lock()
	e.be.nodes[1].IP = n1.IP // volta a duplicar
	e.be.mu.Unlock()
	e.m.VerificarDuplicados()
	// n2 está no teto; n1 (menos reservas empatado) é trocado
	if ev := e.st.ultimo(); ev.Tipo != reservas.EvRotacaoConcluida || ev.Saida != "lista/n1" {
		t.Fatalf("evento %+v", ev)
	}
}
