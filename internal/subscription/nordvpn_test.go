package subscription

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const nordFixture = `[
 {"hostname":"br130.nordvpn.com","station":"10.0.0.130","status":"online","technologies":[
   {"identifier":"openvpn_udp","metadata":[]},
   {"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PUB130="}]}]},
 {"hostname":"br131.nordvpn.com","station":"10.0.0.131","status":"online","technologies":[
   {"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PUB131="}]}]},
 {"hostname":"br132.nordvpn.com","station":"10.0.0.132","status":"offline","technologies":[
   {"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PUB132="}]}]},
 {"hostname":"br133.nordvpn.com","station":"10.0.0.133","status":"online","technologies":[
   {"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PUB133="}]}]}
]`

func fetchNordFixture(t *testing.T) (body []byte, gotQuery string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, nordFixture)
	}))
	t.Cleanup(srv.Close)
	url := strings.Replace(NordRecommendationsURL(NordConfig{CountryID: 30, MaxConnections: 3}), nordRecommendationsBase, srv.URL, 1)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(resp.Body)
	return body, gotQuery
}

func TestNordRecommendationsURL(t *testing.T) {
	u := NordRecommendationsURL(NordConfig{CountryID: 30, MaxConnections: 4})
	want := "https://api.nordvpn.com/v1/servers/recommendations?filters[country_id]=30&filters[servers_technologies][identifier]=wireguard_udp&limit=8"
	if u != want {
		t.Fatalf("got %s", u)
	}
}

func TestBuildNordBody_BuildsOutbounds(t *testing.T) {
	api, query := fetchNordFixture(t)
	if !strings.Contains(query, "limit=6") {
		t.Fatalf("query %q", query)
	}
	body, err := BuildNordBody(NordConfig{PrivateKey: "PRIV", CountryID: 30, MaxConnections: 2}, api, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := ParseGeneralSubscription(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].Tag != "br130" || nodes[1].Tag != "br131" {
		t.Fatalf("nodes: %+v", nodes)
	}
	var ob map[string]any
	if err := json.Unmarshal(nodes[0].RawOptions, &ob); err != nil {
		t.Fatal(err)
	}
	if ob["type"] != "wireguard" || ob["server"] != "10.0.0.130" || ob["server_port"] != float64(51820) ||
		ob["private_key"] != "PRIV" || ob["peer_public_key"] != "PUB130=" || ob["mtu"] != float64(1380) ||
		ob["local_address"].([]any)[0] != "10.5.0.2/32" {
		t.Fatalf("outbound: %v", ob)
	}
}

func TestBuildNordBody_SkipsOfflineAndDead_ReplacesDead(t *testing.T) {
	api, _ := fetchNordFixture(t)
	kept := []ParsedNode{{Tag: "br131", RawOptions: nordOutbound("br131", "10.0.0.131", "PUB131=", "OLD")}}
	// br130 died (excluded), br132 offline -> br133 fills the free slot.
	body, err := BuildNordBody(NordConfig{PrivateKey: "NEW", MaxConnections: 2}, api, kept, map[string]bool{"br130": true})
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := ParseGeneralSubscription(body)
	if len(nodes) != 2 || nodes[0].Tag != "br131" || nodes[1].Tag != "br133" {
		t.Fatalf("nodes: %+v", nodes)
	}
	if !strings.Contains(string(nodes[0].RawOptions), `"private_key":"NEW"`) {
		t.Fatalf("kept node not rekeyed: %s", nodes[0].RawOptions)
	}
}

func TestBuildNordBody_Errors(t *testing.T) {
	if _, err := BuildNordBody(NordConfig{MaxConnections: 1}, []byte(nordFixture), nil, nil); err == nil {
		t.Fatal("expected missing key error")
	}
	if _, err := BuildNordBody(NordConfig{PrivateKey: "k", MaxConnections: 1}, []byte(`[]`), nil, nil); err == nil {
		t.Fatal("expected no servers error")
	}
}
