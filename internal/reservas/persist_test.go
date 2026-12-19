package reservas_test

import (
	"context"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/reservas"
)

func novoManager(t *testing.T, e env) *reservas.Manager {
	t.Helper()
	m, err := reservas.New(e.be, e.st, reservas.Options{Now: e.ck.now})
	if err != nil {
		t.Fatal(err)
	}
	m.SetClock(e.ck.now)
	return m
}

func TestReservaSobreviveRestartEContaVaga(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 1, 1))
	if _, err := e.m.Reservar(ped(chaveESAJ, "c1")); err != nil { // ESAJ: 1 vaga por IP
		t.Fatal(err)
	}
	if len(e.st.rsv) != 1 {
		t.Fatalf("grant deve gravar síncrono: %v", e.st.rsv)
	}
	e.be.leases = map[string]string{} // lease zerado pelo restart
	m2 := novoManager(t, e)
	if h, _ := e.be.lease("c1"); h != "n1" {
		t.Fatalf("lease não religado: %q", h)
	}
	if _, err := m2.Reservar(ped(chaveESAJ, "c2")); err == nil || codigo(t, err).Status != 409 {
		t.Fatalf("vaga da reserva restaurada deve contar: %v", err)
	}
	r, err := m2.Reservar(ped(chaveESAJ, "c1")) // renova a mesma
	if err != nil || r.Saida != "n1" {
		t.Fatalf("renovação pós-restart: %+v %v", r, err)
	}
}

func TestReservaVencidaOuNodeInexistenteNaoVolta(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 1, 1), node("n2", 1, 1))
	if _, err := e.m.Reservar(ped(chaveESAJ, "c1")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Reservar(ped(chaveESAJ, "c2")); err != nil {
		t.Fatal(err)
	}
	e.be.mu.Lock()
	e.be.nodes = e.be.nodes[:1] // n2 sumiu
	e.be.mu.Unlock()
	novoManager(t, e)
	if len(e.st.rsv) != 1 {
		t.Fatalf("reserva de node inexistente deve ser descartada: %v", e.st.rsv)
	}
	e.ck.advance(2 * time.Minute) // ttl 60 s
	e.be.leases = map[string]string{}
	novoManager(t, e)
	if len(e.st.rsv) != 0 {
		t.Fatalf("vencida deve ser apagada: %v", e.st.rsv)
	}
	if h, _ := e.be.lease("c1"); h != "" {
		t.Fatalf("lease de reserva vencida: %q", h)
	}
}

func TestLiberarEExpiracaoApagamDoDB(t *testing.T) {
	e := setup(t, cfgYAML, node("n1", 1, 1), node("n2", 1, 1))
	for _, c := range []string{"c1", "c2"} {
		if _, err := e.m.Reservar(ped(chaveESAJ, c)); err != nil {
			t.Fatal(err)
		}
	}
	e.m.Liberar(chaveESAJ, "c1")
	if len(e.st.rsv) != 1 {
		t.Fatalf("DELETE deve sumir do db: %v", e.st.rsv)
	}
	e.ck.advance(2 * time.Minute)
	if _, err := e.m.Reservar(ped("8.05:PJE", "c9")); err != nil { // dispara limpar
		t.Fatal(err)
	}
	if len(e.st.rsv) != 1 { // só a c9
		t.Fatalf("expiração deve apagar do db: %v", e.st.rsv)
	}
}

func TestRenovacaoEHashGravadosNoFlush(t *testing.T) {
	o := optRot()
	o.RotacaoAuto = false
	e := setupOpt(t, o, cfgYAML, nord("n1"))
	r, err := e.m.Reservar(ped(chaveESAJ, "c1"))
	if err != nil {
		t.Fatal(err)
	}
	e.ck.advance(30 * time.Second)
	if _, err := e.m.Reservar(ped(chaveESAJ, "c1")); err != nil { // renova: assíncrono
		t.Fatal(err)
	}
	k := [2]string{chaveESAJ, "c1"}
	if e.st.rsv[k].ExpiraEmNs >= e.ck.now().Add(60*time.Second).UnixNano() {
		t.Fatal("renovação não deve gravar síncrona")
	}
	if _, err := e.m.TrocarIP(r.SaidaTag); err != nil {
		t.Fatal(err)
	}
	if e.st.rsv[k].NodeHash != "n1b" {
		t.Fatalf("troca de hash deve atualizar node_hash: %+v", e.st.rsv[k])
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.m.Run(ctx); close(done) }()
	cancel()
	<-done // Run faz flush final
	got := e.st.rsv[k]
	if got.ExpiraEmNs != e.ck.now().Add(60*time.Second).UnixNano() || got.IP != "9.9.10.0.0.1" {
		t.Fatalf("flush: %+v", got)
	}
}
