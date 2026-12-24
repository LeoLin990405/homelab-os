package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestProbeFleetNodesHTTPAndTCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized) // Auth-protected panels still count as online.
	}))
	defer srv.Close()

	metricsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		boot := time.Now().Unix() - 3600
		fmt.Fprintf(w, "# HELP node_load1 1m load average.\n")
		fmt.Fprintf(w, "node_load1 0.42\n")
		fmt.Fprintf(w, "node_memory_MemTotal_bytes %d\n", 16*1024*1024*1024)
		fmt.Fprintf(w, "node_memory_MemAvailable_bytes %d\n", 12*1024*1024*1024)
		fmt.Fprintf(w, "node_filesystem_size_bytes{device=\"/dev/nvme0n1p2\",fstype=\"ext4\",mountpoint=\"/\"} %d\n", 200*1024*1024*1024)
		fmt.Fprintf(w, "node_filesystem_avail_bytes{device=\"/dev/nvme0n1p2\",fstype=\"ext4\",mountpoint=\"/\"} %d\n", 150*1024*1024*1024)
		fmt.Fprintf(w, "node_hwmon_temp_celsius{chip=\"nvme_nvme0\",sensor=\"temp1\"} 32.5\n")
		fmt.Fprintf(w, "node_hwmon_temp_celsius{chip=\"platform_coretemp_0\",sensor=\"temp1\"} 48.5\n")
		fmt.Fprintf(w, "node_boot_time_seconds %d\n", boot)
	}))
	defer metricsSrv.Close()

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

	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPortStr, _ := net.SplitHostPort(closedLn.Addr().String())
	closedPort, _ := strconv.Atoi(closedPortStr)
	_ = closedLn.Close()

	nodes := []config.FleetNodeConfig{
		{ID: "nas", Name: "NAS", Role: "Storage", Group: "Storage", Host: "127.0.0.1", URL: srv.URL, MetricsURL: metricsSrv.URL, WebURL: srv.URL, MAC: "02:00:00:00:01:99"},
		{ID: "srv", Name: "Server", Role: "Compute", Group: "Compute", Host: tcpHost, Port: tcpPort, WebURL: "javascript:alert(1)"},
		{ID: "down", Name: "Offline", Host: "127.0.0.1", Port: closedPort},
	}

	got := probeFleetNodes(context.Background(), nodes)
	if len(got) != 3 {
		t.Fatalf("expected 3 results, got %d", len(got))
	}
	if !got[0].Online || got[0].LatencyMs == nil || got[0].WebURL != srv.URL || got[0].MAC != "02:00:00:00:01:99" {
		t.Fatalf("expected HTTP auth-protected node online with safe webUrl: %+v", got[0])
	}
	if got[0].Load1 == nil || *got[0].Load1 != 0.42 || got[0].MemTotalGB == nil || *got[0].MemTotalGB != 16 || got[0].MemUsedGB == nil || *got[0].MemUsedGB != 4 {
		t.Fatalf("unexpected prometheus memory/load metrics: %+v", got[0])
	}
	if got[0].DiskTotalGB == nil || *got[0].DiskTotalGB != 200 || got[0].DiskUsedGB == nil || *got[0].DiskUsedGB != 50 {
		t.Fatalf("unexpected prometheus disk metrics: %+v", got[0])
	}
	if got[0].TempC == nil || *got[0].TempC != 48.5 || got[0].UptimeSec < 3590 {
		t.Fatalf("expected coretemp preference (48.5C) and uptime >= 3590s, got: %+v", got[0])
	}
	if !got[1].Online || got[1].LatencyMs == nil || got[1].WebURL != "" {
		t.Fatalf("expected TCP node online and unsafe webUrl stripped: %+v", got[1])
	}
	if got[2].Online || got[2].LatencyMs != nil {
		t.Fatalf("expected closed port node offline: %+v", got[2])
	}
}
