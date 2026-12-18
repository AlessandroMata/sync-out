package reservas_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/api"
	"github.com/Resinat/Resin/internal/reservas"
)

const tiposYAML = `
tribunais:
  - {chave: "8.05:PJE", rotulo: "A", hosts: ["a.jus.br"], vagas_por_ip: 1, tipos_aceitos: [residencial, isp]}
  - {chave: "8.26:ESAJ", rotulo: "B", hosts: ["b.jus.br"], vagas_por_ip: 1}
`

func tnode(h, tipo string) reservas.NodeInfo {
	n := node(h, 10, 1)
	n.Tipo, n.Provedor = tipo, "remote"
	return n
}

func tiposEnv(t *testing.T, nodes ...reservas.NodeInfo) (env, http.Handler) {
	e := setup(t, tiposYAML, nodes...)
	mux := http.NewServeMux()
	api.RegisterReservasRoutes(mux, e.m, api.ScopedTokens{Admin: "adm", Central: "cen", Deploy: "dep"}, 1<<20)
	return e, mux
}

func TestConfigTiposAceitos(t *testing.T) {
	if _, err := reservas.ParseConfig([]byte(tiposYAML)); err != nil {
		t.Fatal(err)
	}
	bad := `tribunais: [{chave: "8.05:PJE", tipos_aceitos: [banana]}]`
	if _, err := reservas.ParseConfig([]byte(bad)); err == nil {
		t.Fatal("aceitou tipo inválido")
	}
	e := setup(t, tiposYAML, tnode("n1", "vpn"))
	// dry_run também valida
	_, err := e.m.AplicarConfig([]byte(bad), true)
	if c := codigo(t, err); c.Codigo != "config_invalida" || c.Status != 400 {
		t.Fatalf("dry_run inválido: %+v", c)
	}
	_, h := tiposEnv(t, tnode("n1", "vpn"))
	if w := do(h, "PUT", "/api/v1/tribunais/config?dry_run=1", "dep", bad); w.Code != 400 {
		t.Fatalf("PUT dry_run inválido: %d", w.Code)
	}
	if w := do(h, "PUT", "/api/v1/tribunais/config?dry_run=1", "dep", tiposYAML); w.Code != 200 {
		t.Fatalf("PUT dry_run válido: %d %s", w.Code, w.Body)
	}
}

func TestPedidoComTiposAceitosRecusado(t *testing.T) {
	_, h := tiposEnv(t, tnode("n1", "residencial"))
	w := do(h, "POST", "/api/v1/reservas", "cen", `{"chave":"8.05:PJE","conta":"c","ttl_segundos":60,"tipos_aceitos":["vpn"]}`)
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 400 || got["codigo"] != "campo_nao_aceito" || got["campo"] != "tipos_aceitos" {
		t.Fatalf("single: %d %s", w.Code, w.Body)
	}
	w = do(h, "POST", "/api/v1/reservas/lote", "cen", `[{"chave":"8.05:PJE","conta":"c","ttl_segundos":60,"tipos_aceitos":[]}]`)
	got = nil
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 400 || got["codigo"] != "campo_nao_aceito" || got["campo"] != "tipos_aceitos" {
		t.Fatalf("lote: %d %s", w.Code, w.Body)
	}
}

func TestFiltroPorTipoEMistura(t *testing.T) {
	e := setup(t, tiposYAML, tnode("n1", "vpn"), tnode("n2", "datacenter"), tnode("n3", "isp"), tnode("n4", "residencial"))
	ped := reservas.Pedido{Chave: "8.05:PJE", TTLSegundos: 60}
	seen := map[string]string{}
	for _, c := range []string{"a", "b"} {
		ped.Conta = c
		r, err := e.m.Reservar(ped)
		if err != nil {
			t.Fatal(err)
		}
		if r.Tipo != "isp" && r.Tipo != "residencial" {
			t.Fatalf("tipo fora do aceito: %+v", r)
		}
		seen[r.Saida] = r.Tipo
	}
	if len(seen) != 2 || seen["n3"] != "isp" || seen["n4"] != "residencial" {
		t.Fatalf("esperava n3 e n4: %v", seen)
	}
	// chave sem tipos_aceitos aceita qualquer tipo
	r, err := e.m.Reservar(reservas.Pedido{Chave: "8.26:ESAJ", Conta: "z", TTLSegundos: 60})
	if err != nil || r.Tipo == "" {
		t.Fatalf("sem filtro: %+v %v", r, err)
	}
	// ambos do tipo ocupados => sem_vaga (há saída do tipo no ar)
	ped.Conta = "c"
	_, err = e.m.Reservar(ped)
	if c := codigo(t, err); c.Codigo != "sem_vaga" {
		t.Fatalf("esperava sem_vaga, veio %+v", c)
	}
}

func TestSemSaidaDoTipo(t *testing.T) {
	e := setup(t, tiposYAML, tnode("n1", "vpn"), tnode("n2", "datacenter"), tnode("n3", "isp"))
	e.be.setHealthy(2, false) // única isp caiu
	_, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: "c", TTLSegundos: 60})
	if c := codigo(t, err); c.Codigo != "sem_saida_do_tipo" || c.Status != 409 {
		t.Fatalf("got %+v", c)
	}
}

func TestSaidasEstadoEIdEstavel(t *testing.T) {
	e, h := tiposEnv(t, tnode("n1", "isp"), tnode("n2", "vpn"), tnode("n3", "datacenter"))
	e.be.setHealthy(2, false)
	if _, err := e.m.Reservar(reservas.Pedido{Chave: "8.05:PJE", Conta: "c", TTLSegundos: 60}); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "POST", "/api/v1/bloqueios", "cen", `{"saida":"n2","chave":"8.26:ESAJ","minutos":10,"motivo":"captcha"}`); w.Code != 201 {
		t.Fatal(w.Body)
	}
	if w := do(h, "GET", "/api/v1/saidas", "dep", ""); w.Code != 403 {
		t.Fatalf("escopo deploy: %d", w.Code)
	}
	w := do(h, "GET", "/api/v1/saidas", "cen", "")
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	var out struct{ Items []reservas.Saida }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	by := map[string]reservas.Saida{}
	for _, s := range out.Items {
		by[s.Saida] = s
	}
	n1, n2, n3 := by["tag-n1"], by["tag-n2"], by["tag-n3"]
	if len(out.Items) != 3 || n1.Hash != "n1" || n1.Estado != "no_ar" || n1.Tipo != "isp" || n1.Maquina != "m1" ||
		n1.Provedor != "remote" || n1.IP == "" || n1.ReservasAtivas != 1 {
		t.Fatalf("n1: %+v", n1)
	}
	if n2.Estado != "bloqueado" || len(n2.Bloqueios) != 1 || n2.Bloqueios[0].Chave != "8.26:ESAJ" ||
		n2.Bloqueios[0].Motivo != "captcha" || n2.Bloqueios[0].SegundosRestantes != 600 {
		t.Fatalf("n2: %+v", n2)
	}
	if n3.Estado != "caiu" || n3.Bloqueios == nil {
		t.Fatalf("n3: %+v", n3)
	}
	// id estável entre chamadas
	w2 := do(h, "GET", "/api/v1/saidas", "cen", "")
	if !strings.Contains(w2.Body.String(), `"saida":"tag-n1"`) {
		t.Fatal(w2.Body)
	}
}

func TestStatusSaidasElegiveis(t *testing.T) {
	e := setup(t, tiposYAML, tnode("n1", "isp"), tnode("n2", "residencial"), tnode("n3", "vpn"), tnode("n4", "isp"))
	e.be.setHealthy(3, false)
	if _, err := e.m.Bloquear(reservas.BloqueioPedido{Saida: "n2", Chave: "8.05:PJE", Minutos: 5}); err != nil {
		t.Fatal(err)
	}
	e.ck.advance(time.Second)
	for _, s := range e.m.Status() {
		switch s.Chave {
		case "8.05:PJE": // isp/residencial no ar sem bloqueio: só n1
			if s.SaidasElegiveis != 1 || len(s.TiposAceitos) != 2 {
				t.Fatalf("PJE: %+v", s)
			}
		case "8.26:ESAJ": // qualquer tipo, no ar: n1,n2,n3
			if s.SaidasElegiveis != 3 || s.TiposAceitos == nil || len(s.TiposAceitos) != 0 {
				t.Fatalf("ESAJ: %+v", s)
			}
		}
	}
}
