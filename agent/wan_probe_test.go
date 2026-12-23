package main

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"homelab-agent/internal/config"
	gw "homelab-agent/internal/gateway"
)

func TestWANProbeHostsNeverUseTheLAN(t *testing.T) {
	t.Setenv("HOMELAB_WAN_PROBE_TARGET", "198.51.100.99:53")
	site := &config.SiteConfig{ProbeTargets: config.ProbeTargets{
		PingHosts:    []string{"203.0.113.5:53", "169.254.1.1", "fd00::1", "127.0.0.1:53", "-f", "router.example", "203.0.113.5"},
		ExternalHost: "home.example", // resolves to the router itself inside the LAN
		ExtraTCP:     []string{"192.0.2.2:80"},
	}}
	if got, want := wanProbeHosts(site), []string{"203.0.113.5", "198.51.100.99", "1.1.1.1", "8.8.8.8"}; !slices.Equal(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
	t.Setenv("HOMELAB_WAN_PROBE_TARGET", "")
	if got := wanProbeHosts(nil); !slices.Equal(got, wanProbeSpares) {
		t.Fatalf("defaults = %v", got)
	}
}

func TestCarrierGateway(t *testing.T) {
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	lan := "br-lan\t001FA8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"
	for name, tc := range map[string]struct{ routes, want string }{
		"pppoe":            {head + "pppoe-wan\t00000000\t417100CB\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" + lan, "203.0.113.65"},
		"routing modem":    {head + "eth0\t00000000\t0101A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" + lan, ""},
		"lowest metric":    {head + "a\t00000000\t057100CB\t0003\t0\t0\t100\t00000000\t0\t0\t0\nb\t00000000\t067100CB\t0003\t0\t0\t20\t00000000\t0\t0\t0\n", "203.0.113.6"},
		"half the address": {head + "a\t00000000\t057100CB\t0003\t0\t0\t0\t00000080\t0\t0\t0\n", ""},
		"no default route": {head + lan, ""},
	} {
		if got := carrierGateway(tc.routes); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestPingLine(t *testing.T) {
	hosts := []string{"203.0.113.1", "203.0.113.2"}
	routed, unrouted := func(string) bool { return false }, func(string) bool { return true }
	always := func(ms float64, state string) gw.PingFunc {
		return func(context.Context, string) (float64, string) { return ms, state }
	}
	var calls atomic.Int32
	for name, tc := range map[string]struct {
		ping    gw.PingFunc
		noRoute func(string) bool
		want    wanMeasurement
	}{
		"answers": {always(5.2, gw.PingOK), routed, wanMeasurement{true, true, 5.2}},
		"one lost packet is no outage": {func(context.Context, string) (float64, string) {
			if calls.Add(1) == 1 {
				return 0, gw.PingTimeout
			}
			return 6, gw.PingOK
		}, routed, wanMeasurement{true, true, 6}},
		"only the spare answers": {func(_ context.Context, h string) (float64, string) {
			if h == hosts[1] {
				return 64, gw.PingOK
			}
			return 0, gw.PingTimeout
		}, routed, wanMeasurement{true, true, 64}},
		"all silent":             {always(0, gw.PingTimeout), routed, wanMeasurement{Measured: true}},
		"dial-up down, no route": {always(0, gw.PingUnavailable), unrouted, wanMeasurement{Measured: true}},
		"ping cannot run":        {always(0, gw.PingUnavailable), routed, wanMeasurement{}},
		"one lost, the other not asked": {func(_ context.Context, h string) (float64, string) {
			if h == hosts[1] {
				return 0, gw.PingUnavailable
			}
			return 0, gw.PingTimeout
		}, routed, wanMeasurement{}},
		"unreadable reply": {always(0, gw.PingUnparsed), routed, wanMeasurement{}},
	} {
		if got := pingLine(context.Background(), hosts, tc.ping, tc.noRoute); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}
