package topology

import (
	"strings"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/subscription"
)

func nordAPI(hosts ...string) []byte {
	var parts []string
	for _, h := range hosts {
		parts = append(parts, `{"hostname":"`+h+`.nordvpn.com","station":"10.0.0.1","status":"online","technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"PUB-`+h+`"}]}]}`)
	}
	return []byte("[" + strings.Join(parts, ",") + "]")
}

func nordSubNodeTags(sub *subscription.Subscription) map[string]bool {
	tags := map[string]bool{}
	sub.ManagedNodes().RangeNodes(func(_ node.Hash, n subscription.ManagedNode) bool {
		tags[n.Tags[0]] = true
		return true
	})
	return tags
}

func TestScheduler_NordVPN_ReplacesDeadNode(t *testing.T) {
	subMgr := NewSubscriptionManager()
	sub := subscription.NewSubscription("n1", "nord", "", true, false)
	sub.SetSourceType(subscription.SourceTypeNordVPN)
	sub.SetNord(subscription.NordConfig{PrivateKey: "PRIV", CountryID: 30, MaxConnections: 2})
	subMgr.Register(sub)
	pool := newTestPool(subMgr)

	var requested string
	api := nordAPI("br1", "br2", "br3")
	sched := newTestScheduler(subMgr, pool, func(url string) ([]byte, error) {
		requested = url
		return api, nil
	})

	sched.UpdateSubscription(sub)
	if !strings.Contains(requested, "filters[country_id]=30") || !strings.HasSuffix(requested, "limit=4") {
		t.Fatalf("url %s", requested)
	}
	if tags := nordSubNodeTags(sub); len(tags) != 2 || !tags["br1"] || !tags["br2"] {
		t.Fatalf("initial tags %v (err=%s)", tags, sub.GetLastError())
	}

	// br1 circuit open for 5 minutes: not dead yet, kept.
	setCircuit := func(tag string, age time.Duration) {
		sub.ManagedNodes().RangeNodes(func(h node.Hash, n subscription.ManagedNode) bool {
			if n.Tags[0] == tag {
				e, _ := pool.GetEntry(h)
				e.CircuitOpenSince.Store(time.Now().Add(-age).UnixNano())
			}
			return true
		})
	}
	setCircuit("br1", 5*time.Minute)
	sched.UpdateSubscription(sub)
	if tags := nordSubNodeTags(sub); !tags["br1"] || !tags["br2"] || len(tags) != 2 {
		t.Fatalf("after 5min tags %v", tags)
	}

	// 11 minutes: replaced by br3, never above max_connections.
	setCircuit("br1", 11*time.Minute)
	sched.UpdateSubscription(sub)
	tags := nordSubNodeTags(sub)
	if len(tags) != 2 || tags["br1"] || !tags["br2"] || !tags["br3"] {
		t.Fatalf("after 11min tags %v (err=%s)", tags, sub.GetLastError())
	}
}

func TestScheduler_NordVPN_MissingKeyFails(t *testing.T) {
	t.Setenv(subscription.NordPrivateKeyEnv, "")
	subMgr := NewSubscriptionManager()
	sub := subscription.NewSubscription("n2", "nord", "", true, false)
	sub.SetSourceType(subscription.SourceTypeNordVPN)
	sub.SetNord(subscription.NordConfig{CountryID: 30, MaxConnections: 1})
	subMgr.Register(sub)
	sched := newTestScheduler(subMgr, newTestPool(subMgr), makeMockFetcher(nordAPI("br1"), nil))
	sched.UpdateSubscription(sub)
	if sub.GetLastError() == "" {
		t.Fatal("expected error without private key")
	}
}
