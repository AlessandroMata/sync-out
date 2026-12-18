package main

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/state"
)

func TestEndpointRuntimeManager_RemoveReleasesPortBeforeReturn(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve test port: %v", err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	if err := probe.Close(); err != nil {
		t.Fatalf("release test port: %v", err)
	}

	manager := newEndpointRuntimeManager("127.0.0.1", "", nil, nil, nil, nil, nil, nil)
	endpoint := model.Endpoint{ID: "custom", Port: port, Enabled: true}
	if err := manager.ApplyEndpoint(endpoint); err != nil {
		t.Fatalf("first ApplyEndpoint: %v", err)
	}
	manager.RemoveEndpoint(endpoint.ID)
	if err := manager.ApplyEndpoint(endpoint); err != nil {
		t.Fatalf("ApplyEndpoint immediately after RemoveEndpoint: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestRestorePersistedEndpoints_SkipsDisabledListeners(t *testing.T) {
	ports := reserveTestPorts(t, 2)
	root := t.TempDir()
	engine, closer, err := state.PersistenceBootstrap(filepath.Join(root, "state"), filepath.Join(root, "cache"))
	if err != nil {
		t.Fatalf("PersistenceBootstrap: %v", err)
	}
	t.Cleanup(func() { _ = closer.Close() })

	for _, endpoint := range []model.Endpoint{
		{ID: "enabled", Port: ports[0], Enabled: true},
		{ID: "disabled", Port: ports[1], Enabled: false},
	} {
		if err := engine.InsertEndpoint(endpoint); err != nil {
			t.Fatalf("InsertEndpoint(%s): %v", endpoint.ID, err)
		}
	}

	manager := newEndpointRuntimeManager("127.0.0.1", "", nil, nil, nil, nil, nil, nil)
	if err := restorePersistedEndpoints(engine, manager); err != nil {
		t.Fatalf("restorePersistedEndpoints: %v", err)
	}
	if status := manager.EndpointStatus("enabled"); status.State != "starting" {
		t.Fatalf("enabled endpoint status = %+v, want starting", status)
	}
	if status := manager.EndpointStatus("disabled"); status.State != "inactive" {
		t.Fatalf("disabled endpoint status = %+v, want inactive", status)
	}

	disabledListener, err := net.Listen("tcp", formatListenAddress("127.0.0.1", ports[1]))
	if err != nil {
		t.Fatalf("disabled endpoint port should remain available: %v", err)
	}
	_ = disabledListener.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func reserveTestPorts(t *testing.T, count int) []int {
	t.Helper()
	listeners := make([]net.Listener, 0, count)
	for range count {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve test port: %v", err)
		}
		listeners = append(listeners, listener)
	}
	ports := make([]int, 0, count)
	for _, listener := range listeners {
		ports = append(ports, listener.Addr().(*net.TCPAddr).Port)
		if err := listener.Close(); err != nil {
			t.Fatalf("release test port: %v", err)
		}
	}
	return ports
}

func TestEndpointAllowedCIDRsDropsOutsiders(t *testing.T) {
	port := reserveTestPorts(t, 1)[0]
	manager := newEndpointRuntimeManager("127.0.0.1", "", nil, nil, nil, nil, nil, nil)
	endpoint := model.Endpoint{ID: "fw", Port: port, Enabled: true, AllowedCIDRs: []string{"10.0.0.0/8"}}
	if err := manager.ApplyEndpoint(endpoint); err != nil {
		t.Fatalf("ApplyEndpoint: %v", err)
	}
	_ = manager.Start()
	defer manager.Shutdown(context.Background())

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("expected connection closed without reply")
	}
	conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for manager.EndpointStatus("fw").BlockedConnections != 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := manager.EndpointStatus("fw").BlockedConnections; got != 1 {
		t.Fatalf("BlockedConnections = %d, want 1", got)
	}

	// Live update: allow loopback; connection must now stay open.
	endpoint.AllowedCIDRs = []string{"127.0.0.0/8", "::1/128"}
	if err := manager.ApplyEndpoint(endpoint); err != nil {
		t.Fatalf("re-ApplyEndpoint: %v", err)
	}
	conn, err = net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := conn.Read(make([]byte, 1)); err == nil || !isTimeout(err) {
		t.Fatalf("allowed client should not be dropped, err=%v", err)
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
