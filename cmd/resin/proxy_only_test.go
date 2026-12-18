package main

import (
	"github.com/Resinat/Resin/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxyOnlyEndpoint_RefusesAPIAcceptsProxy(t *testing.T) {
	ep := newProxyOnlyEndpoint(2261, []string{"10.0.0.0/8"})
	mux := newEndpointInboundMux(
		func() model.Endpoint { return ep },
		"", tagHandler("forward", 200), tagHandler("reverse", 200), tagHandler("api", 200), tagHandler("token", 200),
	)
	for _, path := range []string{"/", "/api/v1/subscriptions"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: code %d, want 404", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodConnect, "example.com:443", nil)
	mux.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("X-Route") != "forward" {
		t.Fatalf("CONNECT: %d %q", w.Code, w.Header().Get("X-Route"))
	}
	if len(ep.AllowedCIDRs) != 1 || ep.AllowManagement {
		t.Fatalf("endpoint %+v", ep)
	}
}
