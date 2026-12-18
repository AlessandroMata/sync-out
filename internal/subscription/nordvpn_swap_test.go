package subscription

import (
	"encoding/json"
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
