package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Resinat/Resin/internal/subscription"
)

func TestSubscriptionResponse_NeverExposesNordPrivateKey(t *testing.T) {
	cp, subMgr, _ := newCleanupSubscriptionTestService()
	sub := subscription.NewSubscription("n1", "nord", "", true, false)
	sub.SetSourceType(subscription.SourceTypeNordVPN)
	t.Setenv(subscription.NordPrivateKeyEnv, "SUPER-SECRET-KEY")
	sub.SetNord(subscription.NordConfig{CountryID: 30, MaxConnections: 5})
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
	c, m := 30, 11
	if _, err := buildNordConfig(subscription.NordConfig{}, &c, nil); err == nil {
		t.Fatal("expected missing env key error")
	}
	t.Setenv(subscription.NordPrivateKeyEnv, "envkey")
	if _, err := buildNordConfig(subscription.NordConfig{}, &c, &m); err == nil {
		t.Fatal("expected max_connections error")
	}
	cfg, err := buildNordConfig(subscription.NordConfig{}, &c, nil)
	if err != nil || cfg.MaxConnections != 10 || cfg.PrivateKey != "" {
		t.Fatalf("cfg %+v err %v", cfg, err)
	}
}

func TestNordPrivateKey_RejectedViaAPI(t *testing.T) {
	t.Setenv(subscription.NordPrivateKeyEnv, "envkey")
	cp, subMgr, _ := newCleanupSubscriptionTestService()
	sub := subscription.NewSubscription("n2", "nord", "", true, false)
	sub.SetSourceType(subscription.SourceTypeNordVPN)
	sub.SetNord(subscription.NordConfig{CountryID: 30, MaxConnections: 5})
	subMgr.Register(sub)

	_, err := cp.UpdateSubscription("n2", json.RawMessage(`{"private_key":"x"}`))
	var se *ServiceError
	if !errors.As(err, &se) || se.Code != "chave_so_por_env" {
		t.Fatalf("patch err = %v", err)
	}
	k, name, st := "x", "n", subscription.SourceTypeNordVPN
	_, err = cp.CreateSubscription(CreateSubscriptionRequest{Name: &name, SourceType: &st, PrivateKey: &k})
	if !errors.As(err, &se) || se.Code != "chave_so_por_env" {
		t.Fatalf("create err = %v", err)
	}
}
