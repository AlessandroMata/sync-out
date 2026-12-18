package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Resinat/Resin/internal/subscription"
)

func TestSubscriptionResponse_NeverExposesNordPrivateKey(t *testing.T) {
	cp, subMgr, _ := newCleanupSubscriptionTestService()
	sub := subscription.NewSubscription("n1", "nord", "", true, false)
	sub.SetSourceType(subscription.SourceTypeNordVPN)
	sub.SetNord(subscription.NordConfig{PrivateKey: "SUPER-SECRET-KEY", CountryID: 30, MaxConnections: 5})
	subMgr.Register(sub)

	resp := cp.subToResponse(sub)
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SUPER-SECRET-KEY") {
		t.Fatalf("private key leaked: %s", raw)
	}
	if !resp.PrivateKeyConfigured || resp.CountryID != 30 || resp.MaxConnections != 5 {
		t.Fatalf("resp %+v", resp)
	}
}

func TestBuildNordConfig_Validation(t *testing.T) {
	t.Setenv(subscription.NordPrivateKeyEnv, "")
	k, c, m := "key", 30, 11
	if _, err := buildNordConfig(subscription.NordConfig{}, nil, &c, nil); err == nil {
		t.Fatal("expected missing key error")
	}
	if _, err := buildNordConfig(subscription.NordConfig{}, &k, &c, &m); err == nil {
		t.Fatal("expected max_connections error")
	}
	cfg, err := buildNordConfig(subscription.NordConfig{}, &k, &c, nil)
	if err != nil || cfg.MaxConnections != 10 || cfg.PrivateKey != "key" {
		t.Fatalf("cfg %+v err %v", cfg, err)
	}
	t.Setenv(subscription.NordPrivateKeyEnv, "envkey")
	if _, err := buildNordConfig(subscription.NordConfig{}, nil, &c, nil); err != nil {
		t.Fatalf("env key should satisfy: %v", err)
	}
}
