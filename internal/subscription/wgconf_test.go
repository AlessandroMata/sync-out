package subscription

import (
	"encoding/json"
	"testing"
)

const wgConfA = `[Interface]
PrivateKey = privA=
Address = 10.2.0.2/32, fd00::2
DNS = 10.2.0.1
MTU = 1280

[Peer]
PublicKey = pubA=
PresharedKey = pskA=
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = vpn.example.com:51820
`

const wgConfB = `[Interface]
PrivateKey = privB=
Address = 10.9.0.2

[Peer]
PublicKey = pubB=
Endpoint = 1.2.3.4:443
`

func TestParseWireGuardConf_Single(t *testing.T) {
	nodes, err := ParseGeneralSubscription([]byte(wgConfA))
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes=%v err=%v", nodes, err)
	}
	if nodes[0].Tag != "wg-vpn.example.com" {
		t.Fatalf("tag %q", nodes[0].Tag)
	}
	var ob map[string]any
	_ = json.Unmarshal(nodes[0].RawOptions, &ob)
	if ob["type"] != "wireguard" || ob["server"] != "vpn.example.com" || ob["server_port"] != float64(51820) ||
		ob["private_key"] != "privA=" || ob["peer_public_key"] != "pubA=" || ob["pre_shared_key"] != "pskA=" || ob["mtu"] != float64(1280) {
		t.Fatalf("outbound %v", ob)
	}
	addrs := ob["local_address"].([]any)
	if len(addrs) != 2 || addrs[0] != "10.2.0.2/32" || addrs[1] != "fd00::2/128" {
		t.Fatalf("addresses %v", addrs)
	}
}

func TestParseWireGuardConf_MultipleWithNames(t *testing.T) {
	text := "# name: office\n" + wgConfA + "\n# name: home\n" + wgConfB + "\n" + wgConfB
	nodes, err := ParseGeneralSubscription([]byte(text))
	if err != nil || len(nodes) != 3 {
		t.Fatalf("nodes=%v err=%v", nodes, err)
	}
	if nodes[0].Tag != "office" || nodes[1].Tag != "home" || nodes[2].Tag != "wg-1.2.3.4" {
		t.Fatalf("tags %q %q %q", nodes[0].Tag, nodes[1].Tag, nodes[2].Tag)
	}
}

func TestParseWireGuardConf_MissingFieldIsError(t *testing.T) {
	_, err := ParseGeneralSubscription([]byte("[Interface]\nPrivateKey = x\nAddress = 10.0.0.2\n[Peer]\nPublicKey = y\n"))
	if err == nil {
		t.Fatal("expected error for missing Endpoint")
	}
}
