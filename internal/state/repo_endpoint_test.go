package state

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Resinat/Resin/internal/model"
)

func TestStateRepo_EndpointCRUD(t *testing.T) {
	repo := newTestStateRepo(t)
	first := model.Endpoint{
		ID:                   "endpoint-a",
		Port:                 32002,
		Enabled:              true,
		AllowManagement:      true,
		AllowProxy:           true,
		RequireProxyAuthInfo: true,
		AllowHTTPForward:     true,
		AllowHTTPReverse:     false,
		AllowSOCKS5:          true,
		CreatedAtNs:          100,
		UpdatedAtNs:          200,
	}
	second := model.Endpoint{
		ID:               "endpoint-b",
		Port:             32001,
		AllowManagement:  true,
		AllowHTTPReverse: false,
		CreatedAtNs:      300,
		UpdatedAtNs:      300,
	}

	if err := repo.InsertEndpoint(first); err != nil {
		t.Fatalf("InsertEndpoint(first): %v", err)
	}
	if err := repo.InsertEndpoint(second); err != nil {
		t.Fatalf("InsertEndpoint(second): %v", err)
	}

	loaded, err := repo.GetEndpoint(first.ID)
	if err != nil {
		t.Fatalf("GetEndpoint: %v", err)
	}
	if !reflect.DeepEqual(*loaded, first) {
		t.Fatalf("GetEndpoint = %+v, want %+v", *loaded, first)
	}

	items, err := repo.ListEndpoints()
	if err != nil {
		t.Fatalf("ListEndpoints: %v", err)
	}
	if len(items) != 2 || items[0].ID != second.ID || items[1].ID != first.ID {
		t.Fatalf("ListEndpoints order = %+v, want ports in ascending order", items)
	}

	duplicatePort := first
	duplicatePort.ID = "endpoint-c"
	if err := repo.InsertEndpoint(duplicatePort); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate port error = %v, want ErrConflict", err)
	}

	first.Port = 32003
	first.AllowManagement = false
	first.RequireProxyAuthInfo = false
	first.AllowHTTPReverse = true
	first.AllowSOCKS5 = false
	first.UpdatedAtNs = 400
	if err := repo.UpdateEndpoint(first); err != nil {
		t.Fatalf("UpdateEndpoint: %v", err)
	}
	loaded, err = repo.GetEndpoint(first.ID)
	if err != nil {
		t.Fatalf("GetEndpoint after update: %v", err)
	}
	if !reflect.DeepEqual(*loaded, first) {
		t.Fatalf("updated endpoint = %+v, want %+v", *loaded, first)
	}

	if err := repo.DeleteEndpoint(first.ID); err != nil {
		t.Fatalf("DeleteEndpoint: %v", err)
	}
	if _, err := repo.GetEndpoint(first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEndpoint after delete error = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteEndpoint(first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteEndpoint error = %v, want ErrNotFound", err)
	}
}

func TestStateRepo_EndpointAllowedCIDRsAndDestRulesRoundTrip(t *testing.T) {
	repo := newTestStateRepo(t)
	endpoint := model.Endpoint{ID: "e", Port: 32010, Enabled: true, AllowProxy: true,
		AllowedCIDRs: []string{"10.0.0.0/8", "2001:db8::/32"}, CreatedAtNs: 1, UpdatedAtNs: 1}
	if err := repo.InsertEndpoint(endpoint); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetEndpoint("e")
	if err != nil || !reflect.DeepEqual(got.AllowedCIDRs, endpoint.AllowedCIDRs) {
		t.Fatalf("got %+v err=%v", got, err)
	}

	rules, def, err := repo.ListDestRules()
	if err != nil || len(rules) != 0 || def != "" {
		t.Fatalf("initial: %v %q %v", rules, def, err)
	}
	in := []model.DestRule{
		{ID: "b", Pattern: "*.tjba.jus.br", Ports: []int{443, 8443}, Action: "bloquear", Description: "x"},
		{ID: "a", Pattern: "10.0.0.0/8", Ports: []int{}, Action: "direto"},
	}
	if err := repo.ReplaceDestRules(in, "bloquear"); err != nil {
		t.Fatal(err)
	}
	rules, def, err = repo.ListDestRules()
	if err != nil || def != "bloquear" || len(rules) != 2 || rules[0].ID != "b" || rules[1].ID != "a" ||
		!reflect.DeepEqual(rules[0].Ports, []int{443, 8443}) || len(rules[1].Ports) != 0 {
		t.Fatalf("roundtrip: %+v %q %v", rules, def, err)
	}
	if err := repo.ReplaceDestRules(nil, "pool"); err != nil {
		t.Fatal(err)
	}
	if rules, def, _ = repo.ListDestRules(); len(rules) != 0 || def != "pool" {
		t.Fatalf("after clear: %+v %q", rules, def)
	}
}
