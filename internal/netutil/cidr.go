package netutil

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// ParseCIDRs parses CIDR entries (IPv4/IPv6). A bare IP is accepted as a
// single-host prefix. Empty entries are rejected.
func ParseCIDRs(entries []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			return nil, fmt.Errorf("empty CIDR entry")
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			out = append(out, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q", entry)
		}
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

// AddrAllowed reports whether the remote address is inside any prefix.
// An empty prefix list allows everything.
func AddrAllowed(prefixes []netip.Prefix, remote net.Addr) bool {
	if len(prefixes) == 0 {
		return true
	}
	var ip netip.Addr
	if a, ok := remote.(*net.TCPAddr); ok {
		ip, _ = netip.AddrFromSlice(a.IP)
	} else {
		ap, err := netip.ParseAddrPort(remote.String())
		if err != nil {
			return false
		}
		ip = ap.Addr()
	}
	ip = ip.Unmap().WithZone("")
	for _, p := range prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
