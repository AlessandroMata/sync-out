package netutil

import (
	"net"
	"testing"
)

func TestParseCIDRsAndAddrAllowed(t *testing.T) {
	prefixes, err := ParseCIDRs([]string{"10.0.0.0/8", "2001:db8::/32", "192.168.1.5"})
	if err != nil {
		t.Fatalf("ParseCIDRs: %v", err)
	}
	cases := []struct {
		addr string
		want bool
	}{
		{"10.1.2.3:1000", true},
		{"11.1.2.3:1000", false},
		{"[2001:db8::1]:80", true},
		{"[2001:db9::1]:80", false},
		{"192.168.1.5:9", true},
		{"192.168.1.6:9", false},
		{"[::ffff:10.1.2.3]:9", true}, // v4-mapped
	}
	for _, c := range cases {
		tcp, _ := net.ResolveTCPAddr("tcp", c.addr)
		if got := AddrAllowed(prefixes, tcp); got != c.want {
			t.Errorf("AddrAllowed(%s) = %v, want %v", c.addr, got, c.want)
		}
	}
	tcp, _ := net.ResolveTCPAddr("tcp", "8.8.8.8:1")
	if !AddrAllowed(nil, tcp) {
		t.Error("empty list must allow everything")
	}
}

func TestParseCIDRsRejectsInvalid(t *testing.T) {
	for _, bad := range []string{"", "nope", "10.0.0.0/33", "2001:db8::/129", "10.0.0.256"} {
		if _, err := ParseCIDRs([]string{bad}); err == nil {
			t.Errorf("ParseCIDRs(%q) should fail", bad)
		}
	}
}
