package reservas_test

import (
	"testing"

	"github.com/Resinat/Resin/internal/reservas"
)

const poolsYAML = `
tribunais:
  - {chave: "8.05:PJE", rotulo: "A", hosts: ["a.jus.br"], vagas_por_ip: 1, pools_aceitos: [domestico]}
  - {chave: "8.26:ESAJ", rotulo: "B", hosts: ["b.jus.br"], vagas_por_ip: 1}
`

// PoolExiste: o pool existe quando algum node o usa (substitui o registro real).
func (f *fakeBackend) PoolExiste(nome string) bool {
	for _, n := range f.nodes {
		if n.Pool == nome {
			return true
		}
	}
	return false
}

func pnode(h, tipo, pool string, numero int) reservas.NodeInfo {
	n := tnode(h, tipo)
	n.Pool, n.Numero = pool, numero
	return n
}

func TestReservaFiltraPorPool(t *testing.T) {
	e := setup(t, poolsYAML, pnode("n1", "vpn", "", 1), pnode("n2", "residencial", "domestico", 2), pnode("n3", "residencial", "domestico", 3))
	seen := map[string]int{}
	for _, c := range []string{"a", "b"} {
		r, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: c, TTLSegundos: 60})
		if err != nil {
			t.Fatal(err)
		}
		seen[r.Saida] = r.Numero
	}
	if len(seen) != 2 || seen["n2"] != 2 || seen["n3"] != 3 {
		t.Fatalf("esperava n2 e n3 com numero: %v", seen)
	}
	// chave sem pools_aceitos aceita qualquer pool, inclusive sem pool
	if _, err := e.m.Reservar(reservas.Pedido{Chave: "8.26:ESAJ", Conta: "z", TTLSegundos: 60}); err != nil {
		t.Fatal(err)
	}
	// pool cheio => sem_vaga (há saída do pool no ar)
	_, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: "c", TTLSegundos: 60})
	if c := codigo(t, err); c.Codigo != "sem_vaga" {
		t.Fatalf("esperava sem_vaga, veio %+v", c)
	}
}

func TestSemSaidaDoPool(t *testing.T) {
	e := setup(t, poolsYAML, pnode("n1", "vpn", "", 1), pnode("n2", "residencial", "domestico", 2))
	e.be.setHealthy(1, false) // única do pool caiu
	_, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: "c", TTLSegundos: 60})
	if c := codigo(t, err); c.Codigo != "sem_saida_do_pool" || c.Status != 409 {
		t.Fatalf("got %+v", c)
	}
}

func TestConfigPoolDesconhecido(t *testing.T) {
	e := setup(t, poolsYAML, pnode("n1", "vpn", "", 1), pnode("n2", "residencial", "domestico", 2))
	bad := `tribunais: [{chave: "8.05:PJE", pools_aceitos: [fantasma]}]`
	for _, dry := range []bool{true, false} {
		_, err := e.m.AplicarConfig([]byte(bad), dry)
		if c := codigo(t, err); c.Codigo != "config_invalida" || c.Status != 400 {
			t.Fatalf("dry=%v: %+v", dry, c)
		}
	}
	if _, err := reservas.ParseConfig([]byte(`tribunais: [{chave: "8.05:PJE", pools_aceitos: ["Bad Name"]}]`)); err == nil {
		t.Fatal("aceitou nome de pool inválido")
	}
	if _, err := e.m.AplicarConfig([]byte(poolsYAML), true); err != nil {
		t.Fatalf("config válida recusada: %v", err)
	}
}

func TestSaidasETribunaisExpoemPoolENumero(t *testing.T) {
	e := setup(t, poolsYAML, pnode("n1", "vpn", "", 1), pnode("n2", "residencial", "domestico", 2))
	var found bool
	for _, s := range e.m.Saidas() {
		if s.Hash == "n2" {
			found = true
			if s.Pool != "domestico" || s.Numero != 2 {
				t.Fatalf("saida: %+v", s)
			}
		}
	}
	if !found {
		t.Fatal("n2 ausente em Saidas")
	}
	for _, st := range e.m.Status() {
		if st.Chave == "8.05:PJE" {
			if len(st.PoolsAceitos) != 1 || st.PoolsAceitos[0] != "domestico" || st.SaidasElegiveis != 1 {
				t.Fatalf("status: %+v", st)
			}
		}
	}
}
