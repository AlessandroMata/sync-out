package subscription

import (
	"encoding/json"
	"strings"
	"testing"
)

const nordSwapAPI = `[
 {"hostname":"br1.nordvpn.com","station":"1.1.1.1","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK1"}]}]},
 {"hostname":"br2.nordvpn.com","station":"2.2.2.2","status":"offline","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK2"}]}]},
 {"hostname":"br3.nordvpn.com","station":"3.3.3.3","status":"online","technologies":[{"identifier":"openvpn_udp"}]},
 {"hostname":"br4.nordvpn.com","station":"4.4.4.4","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PK4"}]}]}
]`

func TestPickNordServerSkipsUsedOfflineAndNoWireGuard(t *testing.T) {
	p, err := PickNordServer([]byte(nordSwapAPI), map[string]bool{"1.1.1.1": true})
	if err != nil || p.Station != "4.4.4.4" || p.PublicKey != "PK4" || p.Hostname != "br4.nordvpn.com" {
		t.Fatalf("pick=%+v err=%v", p, err)
	}
	if _, err := PickNordServer([]byte(nordSwapAPI), map[string]bool{"1.1.1.1": true, "4.4.4.4": true}); err == nil {
		t.Fatal("esperava erro sem servidor livre")
	}
	if _, err := PickNordServer([]byte("nope"), nil); err == nil {
		t.Fatal("esperava erro de JSON")
	}
}

func TestNordRetargetKeepsTagAndKey(t *testing.T) {
	raw := nordOutbound("br9", "9.9.9.9", "OLD", "PRIV")
	out, err := NordRetarget(raw, NordPick{Station: "4.4.4.4", PublicKey: "PK4"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["tag"] != "br9" || m["private_key"] != "PRIV" || m["server"] != "4.4.4.4" || m["peer_public_key"] != "PK4" || m["type"] != "wireguard" {
		t.Fatalf("outbound: %v", m)
	}
}

func TestRetargetLocalContentRewritesOnlyTarget(t *testing.T) {
	content := `{"log":{"level":"warn"},"outbounds":[
 {"type":"wireguard","tag":"br127","server":"9.9.9.1","server_port":51820,"local_address":["10.5.0.2/32"],"private_key":"K127","peer_public_key":"OLD1","mtu":1380},
 {"type":"wireguard","tag":"br130","server":"9.9.9.2","server_port":51820,"local_address":["10.5.0.2/32"],"private_key":"K130","peer_public_key":"OLD2","mtu":1380}]}`
	var all struct{ Outbounds []json.RawMessage }
	_ = json.Unmarshal([]byte(content), &all)
	untouched := all.Outbounds[1]
	match := func(r json.RawMessage) bool { return nordTag(r) == "br127" }
	// estação em uso por qualquer node (1.1.1.1) é excluída da escolha
	pick, err := PickNordServer([]byte(nordSwapAPI), map[string]bool{"1.1.1.1": true, "9.9.9.1": true, "9.9.9.2": true})
	if err != nil || pick.Station != "4.4.4.4" {
		t.Fatalf("pick=%+v err=%v", pick, err)
	}
	out, oldRaw, newRaw, err := RetargetLocalContent(content, match, pick, "ENV")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Log       map[string]string `json:"log"`
		Outbounds []json.RawMessage `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Outbounds) != 2 || doc.Log["level"] != "warn" {
		t.Fatalf("doc=%+v err=%v", doc, err)
	}
	var m map[string]any
	_ = json.Unmarshal(doc.Outbounds[0], &m)
	if m["tag"] != "br127" || m["server"] != "4.4.4.4" || m["peer_public_key"] != "PK4" || m["private_key"] != "K127" || m["mtu"] != float64(1380) {
		t.Fatalf("outbound: %v", m)
	}
	if string(doc.Outbounds[1]) != string(untouched) {
		t.Fatalf("outro outbound alterado: %s", doc.Outbounds[1])
	}
	if string(newRaw) != string(doc.Outbounds[0]) || nodeServerOf(oldRaw) != "9.9.9.1" {
		t.Fatalf("old=%s new=%s", oldRaw, newRaw)
	}
	// private_key ausente cai no fallback (env)
	_, _, nr, err := RetargetLocalContent(`{"outbounds":[{"type":"wireguard","tag":"a","server":"x"}]}`,
		func(json.RawMessage) bool { return true }, pick, "ENV")
	if err != nil || !strings.Contains(string(nr), `"private_key":"ENV"`) {
		t.Fatalf("nr=%s err=%v", nr, err)
	}
	if _, _, _, err := RetargetLocalContent(content, func(json.RawMessage) bool { return false }, pick, ""); err == nil {
		t.Fatal("esperava erro: outbound não encontrado")
	}
}

func nordTag(r json.RawMessage) string {
	var o struct{ Tag string }
	_ = json.Unmarshal(r, &o)
	return o.Tag
}

func nodeServerOf(r json.RawMessage) string {
	var o struct{ Server string }
	_ = json.Unmarshal(r, &o)
	return o.Server
}
