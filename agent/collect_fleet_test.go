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
		fmt.Fprintf(w, "node_filesystem_size_bytes{device=\"/dev/md127\",fstype=\"ext4\",mountpoint=\"/vol1\"} %d\n", 1000*1024*1024*1024)
		fmt.Fprintf(w, "node_filesystem_avail_bytes{device=\"/dev/md127\",fstype=\"ext4\",mountpoint=\"/vol1\"} %d\n", 100*1024*1024*1024)
		fmt.Fprintf(w, "node_hwmon_temp_celsius{chip=\"nvme_nvme0\",sensor=\"temp1\"} 55.9\n")
		fmt.Fprintf(w, "node_hwmon_temp_celsius{chip=\"nvme_nvme0\",sensor=\"temp3\"} 76.85\n")
		fmt.Fprintf(w, "node_hwmon_temp_celsius{chip=\"platform_coretemp_0\",sensor=\"temp1\"} 48.5\n")
		fmt.Fprintf(w, "node_systemd_unit_state{name=\"demo.service\",state=\"failed\",type=\"simple\"} 1\n")
		fmt.Fprintf(w, "node_systemd_unit_state{name=\"ok.service\",state=\"failed\",type=\"simple\"} 0\n")
		fmt.Fprintf(w, "node_boot_time_seconds %d\n", boot)
	}))
	defer metricsSrv.Close()

	darwinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "node_load1 1.25\n")
		fmt.Fprintf(w, "node_memory_total_bytes %d\n", 16*1024*1024*1024)
		fmt.Fprintf(w, "node_memory_active_bytes %d\n", 6*1024*1024*1024)
		fmt.Fprintf(w, "node_memory_wired_bytes %d\n", 2*1024*1024*1024)
		fmt.Fprintf(w, "node_memory_compressed_bytes %d\n", 1*1024*1024*1024)
	}))
	defer darwinSrv.Close()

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
		{ID: "nas", Name: "NAS", Role: "Storage", Group: "Storage", Host: "127.0.0.1", URL: srv.URL, MetricsURL: metricsSrv.URL, WebURL: srv.URL, MAC: "02:00:00:00:01:99", Volumes: []string{"/", "/vol1"}, Tags: []string{"nas"}},
		{ID: "mac", Name: "Mac", Role: "Desktop", Group: "Desktop", Host: "127.0.0.1", MetricsURL: darwinSrv.URL},
		{ID: "srv", Name: "Server", Role: "Compute", Group: "Compute", Host: tcpHost, Port: tcpPort, WebURL: "javascript:alert(1)"},
		{ID: "down", Name: "Offline", Host: "127.0.0.1", Port: closedPort},
	}

	got := probeFleetNodes(context.Background(), nodes)
	if len(got) != 4 {
		t.Fatalf("expected 4 results, got %d", len(got))
	}
	if !got[0].Online || got[0].LatencyMs == nil || got[0].WebURL != srv.URL || got[0].MAC != "02:00:00:00:01:99" {
		t.Fatalf("expected HTTP auth-protected node online with safe webUrl: %+v", got[0])
	}
	if got[0].Load1 == nil || *got[0].Load1 != 0.42 || got[0].MemTotalGB == nil || *got[0].MemTotalGB != 16 || got[0].MemUsedGB == nil || *got[0].MemUsedGB != 4 {
		t.Fatalf("unexpected prometheus memory/load metrics: %+v", got[0])
	}
	if len(got[0].Volumes) != 2 || got[0].Volumes[1].Mount != "/vol1" || got[0].Volumes[1].UsedPct != 90 {
		t.Fatalf("unexpected multi-volume metrics: %+v", got[0].Volumes)
	}
	if got[0].TempC == nil || *got[0].TempC != 48.5 || got[0].MaxTempC == nil || *got[0].MaxTempC != 55.9 || got[0].FailedUnits != 1 || got[0].UptimeSec < 3590 {
		t.Fatalf("expected coretemp=48.5, maxTemp=55.9 (nvme temp1 composite, ignoring temp3), failedUnits=1, got: %+v", got[0])
	}
	if !got[1].Online || got[1].MemTotalGB == nil || *got[1].MemTotalGB != 16 || got[1].MemUsedGB == nil || *got[1].MemUsedGB != 9 {
		t.Fatalf("expected Darwin metrics-only node online with 9/16G RAM, got: %+v", got[1])
	}
	if !got[2].Online || got[2].LatencyMs == nil || got[2].WebURL != "" {
		t.Fatalf("expected TCP node online and unsafe webUrl stripped: %+v", got[2])
	}
	if got[3].Online || got[3].LatencyMs != nil {
		t.Fatalf("expected closed port node offline: %+v", got[3])
	}
}

func TestRemoteFlapGraceHysteresis(t *testing.T) {
	cfg := config.FleetNodeConfig{
		ID:         "remote-vps-test",
		Host:       "198.51.100.10",
		MetricsURL: "http://198.51.100.10:9100/metrics",
	}
	now := time.Now().UnixMilli()
	prevOnline := FleetNodeTelemetry{ID: cfg.ID, Online: true, CheckedAt: now - 30_000}
	miss := FleetNodeTelemetry{ID: cfg.ID, Online: false, CheckedAt: now}

	first := applyRemoteFlapGrace(cfg, prevOnline, true, miss, now)
	if !first.Online {
		t.Fatalf("expected 1st transient miss to retain online state: %+v", first)
	}
	second := applyRemoteFlapGrace(cfg, first, true, miss, now+30_000)
	if second.Online {
		t.Fatalf("expected 2nd consecutive miss to report offline: %+v", second)
	}
	recovered := applyRemoteFlapGrace(cfg, second, true, FleetNodeTelemetry{ID: cfg.ID, Online: true, CheckedAt: now + 60_000}, now+60_000)
	if !recovered.Online {
		t.Fatalf("expected recovered node online: %+v", recovered)
	}
	afterRecover := applyRemoteFlapGrace(cfg, recovered, true, miss, now+90_000)
	if !afterRecover.Online {
		t.Fatalf("expected single miss after recovery to retain online state: %+v", afterRecover)
	}
}

func TestProbeFleetNodesWindowsExporter(t *testing.T) {
	boot := time.Now().Unix() - 7200
	winSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "windows_memory_physical_total_bytes %d\n", 16*1024*1024*1024)
		fmt.Fprintf(w, "windows_memory_physical_free_bytes %d\n", 10*1024*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_size_bytes{volume=\"C:\"} %d\n", 120*1024*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_free_bytes{volume=\"C:\"} %d\n", 45*1024*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_size_bytes{volume=\"D:\"} %d\n", 140*1024*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_free_bytes{volume=\"D:\"} %d\n", 130*1024*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_size_bytes{volume=\"HarddiskVolume1\"} %d\n", 300*1024*1024)
		fmt.Fprintf(w, "windows_logical_disk_free_bytes{volume=\"HarddiskVolume1\"} %d\n", 260*1024*1024)
		fmt.Fprintf(w, "windows_system_boot_time_timestamp %d\n", boot)
		fmt.Fprintf(w, "windows_system_processor_queue_length 1\n")
	}))
	defer winSrv.Close()

	got := probeFleetNodes(context.Background(), []config.FleetNodeConfig{
		{ID: "n305", Name: "Win11 N305", OS: "windows", Host: "127.0.0.1", MetricsURL: winSrv.URL},
	})
	if len(got) != 1 || !got[0].Online {
		t.Fatalf("expected windows node online: %+v", got)
	}
	if got[0].MemTotalGB == nil || *got[0].MemTotalGB != 16 || got[0].MemUsedGB == nil || *got[0].MemUsedGB != 6 {
		t.Fatalf("unexpected windows RAM: %+v", got[0])
	}
	if got[0].DiskTotalGB == nil || *got[0].DiskTotalGB != 120 || got[0].DiskUsedGB == nil || *got[0].DiskUsedGB != 75 {
		t.Fatalf("unexpected windows C: disk: %+v", got[0])
	}
	if len(got[0].Volumes) != 2 || got[0].Volumes[0].Mount != "C:" || got[0].Volumes[1].Mount != "D:" {
		t.Fatalf("expected C: and D: volumes only (no HarddiskVolume1): %+v", got[0].Volumes)
	}
	if got[0].UptimeSec < 7190 || got[0].Load1 == nil || *got[0].Load1 != 1 {
		t.Fatalf("unexpected windows uptime/load: %+v", got[0])
	}
}
