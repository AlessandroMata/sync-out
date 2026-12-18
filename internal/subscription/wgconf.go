package subscription

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
)

type wgConf struct {
	name, privateKey, publicKey, presharedKey, endpoint string
	addresses                                           []string
	mtu                                                 int
	hasPeer                                             bool
}

func looksLikeWireGuardConf(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "[interface]") && strings.Contains(lower, "[peer]")
}

// parseWireGuardConf parses one or more concatenated wg-quick configs into
// wireguard outbounds. A "# name: X" comment names the next [Interface] block
// (or the current one when placed inside its [Interface] section).
func parseWireGuardConf(text string) ([]ParsedNode, error) {
	var (
		confs       []*wgConf
		cur         *wgConf
		section     string
		pendingName string
	)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			c := strings.TrimSpace(strings.TrimLeft(line, "#;"))
			if len(c) > 5 && strings.EqualFold(c[:4], "name") && (c[4] == ':' || c[4] == '=') {
				name := strings.TrimSpace(c[5:])
				if section == "interface" && cur != nil && cur.name == "" {
					cur.name = name
				} else {
					pendingName = name
				}
			}
			continue
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if section == "interface" {
				cur = &wgConf{name: pendingName}
				pendingName = ""
				confs = append(confs, cur)
			}
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || cur == nil {
			continue
		}
		key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
		switch section {
		case "interface":
			switch key {
			case "privatekey":
				cur.privateKey = val
			case "address":
				for _, a := range strings.Split(val, ",") {
					if a = strings.TrimSpace(a); a != "" {
						cur.addresses = append(cur.addresses, a)
					}
				}
			case "mtu":
				cur.mtu, _ = strconv.Atoi(val)
			}
		case "peer":
			if cur.hasPeer && key == "publickey" && cur.publicKey != "" {
				continue // only the first peer is used
			}
			switch key {
			case "publickey":
				cur.publicKey = val
				cur.hasPeer = true
			case "presharedkey":
				cur.presharedKey = val
			case "endpoint":
				if cur.endpoint == "" {
					cur.endpoint = val
				}
			}
		}
	}

	nodes := make([]ParsedNode, 0, len(confs))
	for i, c := range confs {
		node, err := c.outbound()
		if err != nil {
			return nil, fmt.Errorf("wireguard conf #%d: %w", i+1, err)
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func (c *wgConf) outbound() (ParsedNode, error) {
	switch {
	case c.privateKey == "":
		return ParsedNode{}, fmt.Errorf("missing PrivateKey")
	case c.publicKey == "":
		return ParsedNode{}, fmt.Errorf("missing PublicKey")
	case c.endpoint == "":
		return ParsedNode{}, fmt.Errorf("missing Endpoint")
	case len(c.addresses) == 0:
		return ParsedNode{}, fmt.Errorf("missing Address")
	}
	host, portStr, err := net.SplitHostPort(c.endpoint)
	if err != nil {
		return ParsedNode{}, fmt.Errorf("invalid Endpoint %q", c.endpoint)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return ParsedNode{}, fmt.Errorf("invalid Endpoint port %q", portStr)
	}
	addrs := make([]string, len(c.addresses))
	for i, a := range c.addresses {
		if !strings.Contains(a, "/") {
			if strings.Contains(a, ":") {
				a += "/128"
			} else {
				a += "/32"
			}
		}
		addrs[i] = a
	}
	tag := c.name
	if tag == "" {
		tag = "wg-" + host
	}
	out := map[string]any{
		"type":            "wireguard",
		"tag":             tag,
		"server":          host,
		"server_port":     port,
		"local_address":   addrs,
		"private_key":     c.privateKey,
		"peer_public_key": c.publicKey,
	}
	if c.presharedKey != "" {
		out["pre_shared_key"] = c.presharedKey
	}
	if c.mtu > 0 {
		out["mtu"] = c.mtu
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ParsedNode{}, err
	}
	return ParsedNode{Tag: tag, RawOptions: raw}, nil
}
