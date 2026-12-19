package reservas_test

import (
	"testing"

	"github.com/Resinat/Resin/internal/nodestats"
	"github.com/Resinat/Resin/internal/reservas"
)

// trio: n1 (preferido), n2, n3 — ESAJ tem 1 vaga por node.
func trio(t *testing.T) env {
	n1, n2, n3 := nord("n1"), nord("n2"), nord("n3")
	n2.Priority, n3.Priority = 20, 30
	return setup(t, cfgYAML, n1, n2, n3)
}

func reservar(t *testing.T, e env, conta string) *reservas.Reserva {
	t.Helper()
	r, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: conta, TTLSegundos: 600})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func setLease(e env, conta, hash string) {
	e.be.mu.Lock()
	e.be.leases[conta] = hash
	e.be.mu.Unlock()
}

func TestLeaseMovidaPeloRoteadorRealocaReserva(t *testing.T) {
	e := trio(t)
	if r := reservar(t, e, "a"); r.Saida != "n1" {
		t.Fatalf("reserva em %s", r.Saida)
	}
	e.be.setHealthy(0, false) // n1 caiu
	setLease(e, "a", "n3")    // o roteador realocou a lease
	e.m.VerificarLeases()
	rs := e.m.Reservas()
	if len(rs) != 1 || rs[0].Saida == "n1" || !rs[0].Coerente || rs[0].LeaseSaida != rs[0].Saida {
		t.Fatalf("reservas %+v", rs)
	}
	if h, _ := e.be.lease("a"); h != rs[0].Saida {
		t.Fatalf("lease %s != reserva %s", h, rs[0].Saida)
	}
	ev := e.st.ultimo()
	if ev.Tipo != reservas.EvReservaRealocada || ev.Conta != "a" || ev.Chave != chaveESAJ || ev.HashAntigo != "n1" ||
		ev.HashNovo != rs[0].Saida || ev.Motivo != reservas.MotivoSaidaIndisponivel {
		t.Fatalf("evento %+v", ev)
	}
	e.m.VerificarLeases() // idempotente
	if len(e.st.tipos()) != 1 {
		t.Fatalf("eventos extras: %v", e.st.tipos())
	}
}

func TestVarreduraReligaLeaseAoNodeDaReserva(t *testing.T) {
	e := trio(t)
	ra, rb := reservar(t, e, "nv-5"), reservar(t, e, "nv-6")
	if ra.Saida == rb.Saida {
		t.Fatal("reservas no mesmo node")
	}
	setLease(e, "nv-5", "n3") // as duas leases no mesmo node
	setLease(e, "nv-6", "n3")
	e.m.VerificarLeases()
	for conta, want := range map[string]string{"nv-5": ra.Saida, "nv-6": rb.Saida} {
		if h, _ := e.be.lease(conta); h != want {
			t.Fatalf("lease %s = %s, quer %s", conta, h, want)
		}
	}
	for _, r := range e.m.Reservas() {
		if !r.Coerente {
			t.Fatalf("incoerente: %+v", r)
		}
	}
	if len(e.st.tipos()) != 0 {
		t.Fatalf("religar não gera evento: %v", e.st.tipos())
	}
}

func TestLeaseSemVagaFicaOndeORoteadorPos(t *testing.T) {
	n1, n2 := nord("n1"), nord("n2")
	n2.Priority = 20
	e := setup(t, cfgYAML, n1, n2)
	reservar(t, e, "a") // n1
	reservar(t, e, "b") // n2
	e.be.setHealthy(0, false)
	setLease(e, "a", "n2")
	e.m.VerificarLeases()
	if h, _ := e.be.lease("a"); h != "n2" {
		t.Fatalf("lease deveria ficar no n2: %s", h)
	}
	ev := e.st.ultimo()
	if ev.Tipo != reservas.EvReservaRealocada || ev.Motivo != reservas.MotivoSemVaga || ev.Conta != "a" {
		t.Fatalf("evento %+v", ev)
	}
	for _, r := range e.m.Reservas() {
		if r.Conta == "a" && (r.Coerente || !r.SemVaga) {
			t.Fatalf("reserva a: %+v", r)
		}
	}
	e.m.VerificarLeases()
	if len(e.st.tipos()) != 1 {
		t.Fatalf("evento sem_vaga repetido: %v", e.st.tipos())
	}
}

func TestIPsVistosBloqueioPorIPVisto(t *testing.T) {
	e := setup(t, cfgYAML, nord("n1"), nord("n2"), nord("n3"))
	const ip = "203.0.113.77"
	nodestats.IPsVistosGlobal.Registrar("n1", ip)
	nodestats.IPsVistosGlobal.Registrar("n2", ip)
	r, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: ip, Chave: chaveESAJ, Minutos: 15})
	if err != nil || len(r.Bloqueados) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if got, err := e.m.Reservar(reservas.Pedido{Chave: chaveESAJ, Conta: "a", TTLSegundos: 60}); err != nil || got.Saida != "n3" {
		t.Fatalf("só n3 está livre: %+v %v", got, err)
	}
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "198.51.100.1", Chave: chaveESAJ}); codigo(t, err).Codigo != "saida_desconhecida" {
		t.Fatalf("IP nunca visto: %v", err)
	}
}
