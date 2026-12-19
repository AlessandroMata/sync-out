package subscription

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	nordRecommendationsBase = "https://api.nordvpn.com/v1/servers/recommendations"
	// NordDefaultMaxConnections is the default number of NordVPN outbounds.
	NordDefaultMaxConnections = 10
	// NordMaxConnectionsLimit is the upper bound of max_connections.
	NordMaxConnectionsLimit = 10
	// NordDeadAfter is how long a circuit may stay open before the server is replaced.
	NordDeadAfter = 10 * time.Minute
	// NordPrivateKeyEnv supplies the private key when the subscription field is empty.
	NordPrivateKeyEnv = "RESIN_NORDVPN_PRIVATE_KEY"

	nordWireGuardPort = 51820
	nordLocalAddress  = "10.5.0.2/32"
	nordMTU           = 1380
)

// NordConfig is the managed NordVPN source configuration.
type NordConfig struct {
	PrivateKey     string
	CountryID      int
	MaxConnections int
}

// NordRecommendationsURL builds the recommendations API URL for cfg.
func NordRecommendationsURL(cfg NordConfig) string {
	return fmt.Sprintf("%s?filters[country_id]=%d&filters[servers_technologies][identifier]=wireguard_udp&limit=%d",
		nordRecommendationsBase, cfg.CountryID, cfg.MaxConnections*2)
}

type nordServer struct {
	Hostname     string `json:"hostname"`
	Station      string `json:"station"`
	Status       string `json:"status"`
	Technologies []struct {
		Identifier string `json:"identifier"`
		Metadata   []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"metadata"`
	} `json:"technologies"`
}

func (s nordServer) wireGuardPublicKey() string {
	for _, t := range s.Technologies {
		if t.Identifier != "wireguard_udp" {
			continue
		}
		for _, m := range t.Metadata {
			if m.Name == "public_key" {
				return m.Value
			}
		}
	}
	return ""
}

func nordOutbound(tag, station, publicKey, privateKey string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":            "wireguard",
		"tag":             tag,
		"server":          station,
		"server_port":     nordWireGuardPort,
		"local_address":   []string{nordLocalAddress},
		"private_key":     privateKey,
		"peer_public_key": publicKey,
		"mtu":             nordMTU,
	})
	return raw
}

// withPrivateKey returns raw with private_key replaced when it differs.
func withPrivateKey(raw json.RawMessage, key string) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m["private_key"] == key {
		return raw
	}
	m["private_key"] = key
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

// BuildNordBody builds a sing-box {"outbounds":[...]} document with at most
// cfg.MaxConnections wireguard outbounds. kept are healthy outbounds from the
// previous refresh (reused, so their node hash is stable); apiBody is the
// recommendations response used to fill the remaining slots; deadTags are
// servers that must not be picked again.
func BuildNordBody(cfg NordConfig, apiBody []byte, kept []ParsedNode, deadTags map[string]bool) ([]byte, error) {
	if cfg.PrivateKey == "" {
		return nil, fmt.Errorf("nordvpn: private key not configured")
	}
	var servers []nordServer
	if err := json.Unmarshal(apiBody, &servers); err != nil {
		return nil, fmt.Errorf("nordvpn: decode recommendations: %w", err)
	}

	used := make(map[string]bool)
	outbounds := make([]json.RawMessage, 0, cfg.MaxConnections)
	sort.Slice(kept, func(i, j int) bool { return kept[i].Tag < kept[j].Tag })
	for _, k := range kept {
		if len(outbounds) >= cfg.MaxConnections {
			break
		}
		used[k.Tag] = true
		outbounds = append(outbounds, withPrivateKey(k.RawOptions, cfg.PrivateKey))
	}
	for _, srv := range servers {
		if len(outbounds) >= cfg.MaxConnections {
			break
		}
		tag, _, _ := strings.Cut(srv.Hostname, ".")
		pub := srv.wireGuardPublicKey()
		if tag == "" || srv.Station == "" || pub == "" || used[tag] || deadTags[tag] {
			continue
		}
		if srv.Status != "" && srv.Status != "online" {
			continue
		}
		used[tag] = true
		outbounds = append(outbounds, nordOutbound(tag, srv.Station, pub, cfg.PrivateKey))
	}
	if len(outbounds) == 0 {
		return nil, fmt.Errorf("nordvpn: no usable servers returned")
	}
	return json.Marshal(map[string]any{"outbounds": outbounds})
}

// NordPick is a recommended server chosen for an IP swap.
type NordPick struct {
	Hostname  string
	Station   string
	PublicKey string
}

// PickNordServer returns the first online recommended server whose station is
// not in usedStations (stations already used by any node).
func PickNordServer(apiBody []byte, usedStations map[string]bool) (NordPick, error) {
	picks, err := PickNordServers(apiBody, usedStations, 1)
	if err != nil {
		return NordPick{}, err
	}
	return picks[0], nil
}

// PickNordServers returns up to max distinct online recommended servers (in API
// order) whose station is not in usedStations. It errors when none qualifies.
func PickNordServers(apiBody []byte, usedStations map[string]bool, max int) ([]NordPick, error) {
	var servers []nordServer
	if err := json.Unmarshal(apiBody, &servers); err != nil {
		return nil, fmt.Errorf("nordvpn: decode recommendations: %w", err)
	}
	var picks []NordPick
	seen := map[string]bool{}
	for _, srv := range servers {
		pub := srv.wireGuardPublicKey()
		if srv.Station == "" || pub == "" || usedStations[srv.Station] || seen[srv.Station] || (srv.Status != "" && srv.Status != "online") {
			continue
		}
		seen[srv.Station] = true
		picks = append(picks, NordPick{Hostname: srv.Hostname, Station: srv.Station, PublicKey: pub})
		if len(picks) >= max {
			break
		}
	}
	if len(picks) == 0 {
		return nil, fmt.Errorf("nordvpn: no free server in recommendations")
	}
	return picks, nil
}

// NordRetarget returns raw pointing at pick, keeping tag, private key and the
// rest of the options untouched. Handles both sing-box WireGuard shapes: the
// legacy outbound (server, server_port, peer_public_key) and the endpoint
// (peers[0].address/port/public_key). server_port/port stays 51820.
func NordRetarget(raw json.RawMessage, pick NordPick) (json.RawMessage, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("nordvpn: decode outbound: %w", err)
	}
	if peers, ok := m["peers"].([]any); ok && len(peers) > 0 {
		p, _ := peers[0].(map[string]any)
		if p == nil {
			p = map[string]any{}
		}
		p["address"] = pick.Station
		p["port"] = nordWireGuardPort
		p["public_key"] = pick.PublicKey
		peers[0] = p
		m["peers"] = peers
	} else {
		m["server"] = pick.Station
		m["server_port"] = nordWireGuardPort
		m["peer_public_key"] = pick.PublicKey
	}
	return json.Marshal(m)
}

// NordServerOf returns the server address of a WireGuard outbound in either shape.
func NordServerOf(raw []byte) string {
	var o struct {
		Server string `json:"server"`
		Peers  []struct {
			Address string `json:"address"`
		} `json:"peers"`
	}
	_ = json.Unmarshal(raw, &o)
	if o.Server == "" && len(o.Peers) > 0 {
		return o.Peers[0].Address
	}
	return o.Server
}

// NordCountryBrasil is the NordVPN country_id used when swapping local-list outbounds.
const NordCountryBrasil = 30

// RetargetLocalContent rewrites ONLY the WireGuard entry selected by match in a
// local sing-box JSON content ({"outbounds":[...]}, {"endpoints":[...]} or a
// bare array): server/peer (either shape, see NordRetarget) point to pick; tag,
// local_address, mtu etc. stay. When the entry has no private_key, fallbackKey
// fills it. Other entries and top-level keys are returned byte-identical. It
// returns the new content plus the old and new raw entry.
func RetargetLocalContent(content string, match func(json.RawMessage) bool, pick NordPick, fallbackKey string) (string, json.RawMessage, json.RawMessage, error) {
	var top map[string]json.RawMessage
	var bare []json.RawMessage
	data := []byte(content)
	keys := []string{"outbounds", "endpoints"}
	if err := json.Unmarshal(data, &top); err != nil {
		top = nil
		if err := json.Unmarshal(data, &bare); err != nil {
			return "", nil, nil, fmt.Errorf("conteúdo local não é JSON sing-box: %w", err)
		}
		keys = []string{""}
	}
	for _, key := range keys {
		outs := bare
		if top != nil {
			rawList, ok := top[key]
			if !ok {
				continue
			}
			if err := json.Unmarshal(rawList, &outs); err != nil {
				return "", nil, nil, fmt.Errorf("conteúdo local sem %s sing-box: %w", key, err)
			}
		}
		idx := -1
		for i, o := range outs {
			if match(o) {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		oldRaw := outs[idx]
		newRaw, err := NordRetarget(oldRaw, pick)
		if err != nil {
			return "", nil, nil, err
		}
		if fallbackKey != "" {
			newRaw = withPrivateKeyIfEmpty(newRaw, fallbackKey)
		}
		outs[idx] = newRaw
		var out []byte
		if top != nil {
			if top[key], err = json.Marshal(outs); err != nil {
				return "", nil, nil, err
			}
			out, err = json.Marshal(top)
		} else {
			out, err = json.Marshal(outs)
		}
		if err != nil {
			return "", nil, nil, err
		}
		return string(out), oldRaw, newRaw, nil
	}
	return "", nil, nil, fmt.Errorf("outbound não encontrado no conteúdo local")
}

func withPrivateKeyIfEmpty(raw json.RawMessage, key string) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	if k, _ := m["private_key"].(string); k != "" {
		return raw
	}
	return withPrivateKey(raw, key)
}
