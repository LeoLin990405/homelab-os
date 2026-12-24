package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"homelab-agent/internal/config"
)

func TestProbeFleetNodesHTTPAndTCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized) // Auth-protected panels still count as online.
	}))
	defer srv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpHost, tcpPortStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	tcpPort, _ := strconv.Atoi(tcpPortStr)

	// Closed local port for offline check.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPortStr, _ := net.SplitHostPort(closedLn.Addr().String())
	closedPort, _ := strconv.Atoi(closedPortStr)
	_ = closedLn.Close()

	nodes := []config.FleetNodeConfig{
		{ID: "nas", Name: "NAS", Role: "Storage", Group: "Storage", Host: "127.0.0.1", URL: srv.URL, WebURL: srv.URL},
		{ID: "srv", Name: "Server", Role: "Compute", Group: "Compute", Host: tcpHost, Port: tcpPort, WebURL: "javascript:alert(1)"},
		{ID: "down", Name: "Offline", Host: "127.0.0.1", Port: closedPort},
	}

	got := probeFleetNodes(context.Background(), nodes)
	if len(got) != 3 {
		t.Fatalf("expected 3 results, got %d", len(got))
	}
	if !got[0].Online || got[0].LatencyMs == nil || got[0].WebURL != srv.URL {
		t.Fatalf("expected HTTP auth-protected node online with safe webUrl: %+v", got[0])
	}
	if !got[1].Online || got[1].LatencyMs == nil || got[1].WebURL != "" {
		t.Fatalf("expected TCP node online and unsafe webUrl stripped: %+v", got[1])
	}
	if got[2].Online || got[2].LatencyMs != nil {
		t.Fatalf("expected closed port node offline: %+v", got[2])
	}
}
