package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/subscription"
	"github.com/Resinat/Resin/internal/topology"
)

const trocaAPI = `[
 {"hostname":"br1.nordvpn.com","station":"5.5.5.1","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK1"}]}]},
 {"hostname":"br2.nordvpn.com","station":"5.5.5.2","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK2"}]}]},
 {"hostname":"br3.nordvpn.com","station":"5.5.5.3","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK3"}]}]},
 {"hostname":"br4.nordvpn.com","station":"5.5.5.4","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK4"}]}]}]`

// trocaFake drives TrocarIP with fake probe/reconnect/sleep.
type trocaFake struct {
	be         *ReservasBackend
	sub        *subscription.Subscription
	cp         *ControlPlaneService
	h          node.Hash
	oldContent string
	sleeps     []time.Duration
	reconnects []node.Hash
	probes     []string // server probed, in order
	failLeft   map[string]int
	reconnect  bool // old server answers only after a reconnect
}

func newTrocaFake(t *testing.T, failLeft map[string]int) *trocaFake {
	t.Helper()
	cp, sub, _ := newPoolsTestCP(t)
	raw := []byte(`{"type":"wireguard","tag":"br127","server":"9.9.9.9","server_port":51820,"local_address":["10.5.0.2/32"],"private_key":"K","peer_public_key":"OLD","mtu":1380}`)
	h := addRoutableNodeForSubscription(t, cp.Pool, sub, raw, "203.0.113.9")
	sub.SetSourceType(subscription.SourceTypeLocal)
	sub.SetProvedor(subscription.SourceTypeNordVPN)
	content := `{"outbounds":[` + string(raw) + `]}`
	sub.SetContent(content)
	sub.SetFetchConfig("", int64(time.Minute))
	cp.Scheduler = &topology.SubscriptionScheduler{Fetcher: func(string) ([]byte, error) { return []byte(trocaAPI), nil }}
	f := &trocaFake{cp: cp, sub: sub, h: h, oldContent: content, failLeft: failLeft}
	f.be = NewReservasBackend(cp)
	f.be.sleep = func(d time.Duration) { f.sleeps = append(f.sleeps, d) }
	f.be.reconnect = func(h node.Hash) bool { f.reconnects = append(f.reconnects, h); f.reconnect = true; return true }
	f.be.probeEgress = func(h node.Hash) (string, error) {
		e, ok := cp.Pool.GetEntry(h)
		if !ok {
			return "", fmt.Errorf("node not found")
		}
		srv := nodeServer(e.RawOptions)
		f.probes = append(f.probes, srv)
		if srv == "9.9.9.9" {
			if !f.reconnect {
				return "", fmt.Errorf("handshake pendente")
			}
			return "203.0.113.9", nil
		}
		if f.failLeft[srv] != 0 {
			if f.failLeft[srv] > 0 {
				f.failLeft[srv]--
			}
			return "", fmt.Errorf("context deadline exceeded")
		}
		return "198.51.100." + srv[len(srv)-1:], nil
	}
	return f
}

func (f *trocaFake) servers() string {
	var s []string
	f.cp.Pool.Range(func(_ node.Hash, e *node.NodeEntry) bool { s = append(s, nodeServer(e.RawOptions)); return true })
	return strings.Join(s, ",")
}

func TestTrocarIP_RetentaProbeAteHandshake(t *testing.T) {
	f := newTrocaFake(t, map[string]int{"5.5.5.1": 2})
	r, err := f.be.TrocarIP(f.h.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if r.ServidorNovo != "5.5.5.1" || r.IPNovo != "198.51.100.1" || r.HashNovo == f.h.Hex() {
		t.Fatalf("troca %+v", r)
	}
	if fmt.Sprint(f.sleeps) != "[3s 5s]" || len(f.reconnects) != 0 {
		t.Fatalf("sleeps=%v reconnects=%v", f.sleeps, f.reconnects)
	}
}

func TestTrocarIP_ProximoServidorQuandoProbeEsgota(t *testing.T) {
	f := newTrocaFake(t, map[string]int{"5.5.5.1": -1})
	r, err := f.be.TrocarIP(f.h.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if r.ServidorNovo != "5.5.5.2" || r.IPNovo != "198.51.100.2" {
		t.Fatalf("troca %+v", r)
	}
	if fmt.Sprint(f.sleeps) != "[3s 5s 8s]" {
		t.Fatalf("sleeps=%v", f.sleeps)
	}
	if n := strings.Count(strings.Join(f.probes, ","), "5.5.5.1"); n != 4 {
		t.Fatalf("probes do 1º servidor = %d (%v)", n, f.probes)
	}
	if got := f.servers(); !strings.Contains(got, "5.5.5.2") || strings.Contains(got, "5.5.5.1") || strings.Contains(got, "9.9.9.9") {
		t.Fatalf("pool = %s", got)
	}
	if !strings.Contains(f.sub.Content(), "5.5.5.2") {
		t.Fatalf("content = %s", f.sub.Content())
	}
}

func TestTrocarIP_RollbackReconectaNodeAntigo(t *testing.T) {
	f := newTrocaFake(t, map[string]int{"5.5.5.1": -1, "5.5.5.2": -1, "5.5.5.3": -1})
	_, err := f.be.TrocarIP(f.h.Hex())
	if err == nil || !strings.Contains(err.Error(), "revertido") {
		t.Fatalf("err = %v", err)
	}
	if got := f.servers(); strings.Contains(got, "5.5.5.") || !strings.Contains(got, "9.9.9.9") {
		t.Fatalf("pool = %s", got)
	}
	if f.sub.Content() != f.oldContent {
		t.Fatalf("content = %s", f.sub.Content())
	}
	if _, ok := f.sub.ManagedNodes().LoadNode(f.h); !ok {
		t.Fatal("node antigo fora da lista gerenciada")
	}
	if len(f.reconnects) != 1 || f.reconnects[0] != f.h {
		t.Fatalf("reconnects = %v", f.reconnects)
	}
	// 3 servidores x 4 probes + probe do antigo após o reconnect (1ª tentativa ok)
	if len(f.probes) != 13 || f.probes[12] != "9.9.9.9" {
		t.Fatalf("probes = %v", f.probes)
	}
}

func TestTrocarIP_SemServidorLivreNaoMexeNoNode(t *testing.T) {
	f := newTrocaFake(t, nil)
	f.be.probeEgress = nil
	f.cp.Scheduler.Fetcher = func(string) ([]byte, error) { return []byte(`[]`), nil }
	f.be.probeEgress = func(node.Hash) (string, error) { return "", nil }
	if _, err := f.be.TrocarIP(f.h.Hex()); err == nil {
		t.Fatal("esperava erro")
	}
	if f.servers() == "" || !strings.Contains(f.servers(), "9.9.9.9") || len(f.reconnects) != 0 {
		t.Fatalf("pool = %s", f.servers())
	}
}

// addOutroNode adds a second routable node of the subscription egressing via ip.
func (f *trocaFake) addOutroNode(t *testing.T, tag, server, ip string) {
	t.Helper()
	raw := []byte(`{"type":"wireguard","tag":"` + tag + `","server":"` + server + `","server_port":51820,"local_address":["10.5.0.3/32"],"private_key":"K","peer_public_key":"X","mtu":1380}`)
	addRoutableNodeForSubscription(t, f.cp.Pool, f.sub, raw, ip)
}

func TestTrocarIP_RejeitaServidorComIPDeOutraSaida(t *testing.T) {
	f := newTrocaFake(t, nil)
	f.addOutroNode(t, "br131", "8.8.8.8", "198.51.100.1") // 5.5.5.1 sairia por este mesmo IP
	r, err := f.be.TrocarIP(f.h.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if r.ServidorNovo != "5.5.5.2" || r.IPNovo != "198.51.100.2" {
		t.Fatalf("troca %+v", r)
	}
	if got := f.servers(); strings.Contains(got, "5.5.5.1") || !strings.Contains(got, "8.8.8.8") {
		t.Fatalf("pool = %s", got)
	}
}

func TestTrocarIP_TodosServidoresComIPRepetidoReverte(t *testing.T) {
	f := newTrocaFake(t, nil)
	for i, s := range []string{"8.8.8.1", "8.8.8.2", "8.8.8.3"} {
		f.addOutroNode(t, fmt.Sprintf("dup%d", i), s, "198.51.100."+fmt.Sprint(i+1))
	}
	_, err := f.be.TrocarIP(f.h.Hex())
	if err == nil || !strings.Contains(err.Error(), "revertido") || !strings.Contains(err.Error(), "já usado") {
		t.Fatalf("err = %v", err)
	}
	if got := f.servers(); strings.Contains(got, "5.5.5.") || !strings.Contains(got, "9.9.9.9") {
		t.Fatalf("pool = %s", got)
	}
}
