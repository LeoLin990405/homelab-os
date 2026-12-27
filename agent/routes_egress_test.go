package main

import (
	"net"
	"testing"

	"homelab-agent/internal/mcp"
)

func TestClassifyIPType(t *testing.T) {
	tp, score, grade := classifyIPType("direct", "China Unicom", "Unicom", "")
	if tp != "家宽直连" || grade != "A" || score < 90 {
		t.Fatalf("unexpected direct classification: %s %d %s", tp, score, grade)
	}
	tp, score, grade = classifyIPType("proxy", "RackNerd LLC", "HostPapa", "colocrossing.com")
	if tp != "机房数据中心" || grade != "C" {
		t.Fatalf("unexpected datacenter classification: %s %d %s", tp, score, grade)
	}
	tp, score, grade = classifyIPType("residential", "Lumina Broadband UAB", "Lumina broadband UAB", "")
	if tp != "住宅 / ISP" || grade != "A" || score < 85 {
		t.Fatalf("unexpected residential classification: %s %d %s", tp, score, grade)
	}
}

func TestParseIPInfoOrg(t *testing.T) {
	asn, org := parseIPInfoOrg("AS36352 RackNerd LLC")
	if asn != 36352 || org != "RackNerd LLC" {
		t.Fatalf("unexpected parseIPInfoOrg: %d %q", asn, org)
	}
	asn, org = parseIPInfoOrg("Example Telecom")
	if asn != 0 || org != "Example Telecom" {
		t.Fatalf("unexpected fallback parseIPInfoOrg: %d %q", asn, org)
	}
}

func TestComputeNodeAlertsOnDemandStandby(t *testing.T) {
	standby := FleetNodeTelemetry{
		ID: "standby-box", Name: "Standby Box", Host: "standby.local",
		PowerMode: "on-demand", Online: false,
	}
	if alerts := computeNodeAlerts(standby); len(alerts) != 0 {
		t.Fatalf("expected 0 alerts for offline on-demand node, got %d", len(alerts))
	}

	alwaysOn := FleetNodeTelemetry{
		ID: "prod-box", Name: "Prod Box", Host: "prod.local",
		PowerMode: "always-on", Online: false,
	}
	alerts := computeNodeAlerts(alwaysOn)
	if len(alerts) != 1 || alerts[0].Kind != "offline" || alerts[0].Severity != "critical" {
		t.Fatalf("expected 1 critical offline alert for always-on node, got %+v", alerts)
	}
}

func TestValidatePublicPingTargetSSRF(t *testing.T) {
	for _, good := range []string{"claude.ai", "https://api.openai.com/v1/models", "1.1.1.1"} {
		if _, err := validatePublicPingTarget(good); err != nil {
			t.Fatalf("expected %q to be valid, got %v", good, err)
		}
	}
	for _, bad := range []string{"", "localhost", net.IPv4(127, 0, 0, 1).String(), net.IPv4(192, 168, 1, 1).String(), net.IPv4(10, 0, 0, 1).String(), net.IPv4(100, 64, 0, 1).String(), "foo.local", "bad host;id"} {
		if _, err := validatePublicPingTarget(bad); err == nil {
			t.Fatalf("expected %q to be rejected by SSRF guard", bad)
		}
	}
}

func TestBuildClaudeTrustAndDNSLeak(t *testing.T) {
	lanes := []mcp.EgressLaneResult{
		{ID: "direct", Online: true, CountryCode: "CN", IP: "198.51.100.1"},
		{ID: "proxy", Online: true, CountryCode: "US", IP: "198.51.100.2", IPType: "机房数据中心", PurityScore: 62},
		{ID: "residential", Online: true, CountryCode: "US", IP: "198.51.100.3", IPType: "住宅 / ISP", PurityScore: 92, ASN: 7922, Org: "Comcast"},
	}
	guards := mcp.EgressGuardrails{StunReject: true, ResiProxyListening: true}
	targets := []mcp.EgressTargetResult{
		{Name: "Anthropic API", Category: "ai", Lane: "residential", Reachable: true, HTTPStatus: 401, LatencyMs: 180},
		{Name: "Claude Web", Category: "ai", Lane: "residential", Reachable: true, HTTPStatus: 200, LatencyMs: 220},
	}
	dnsRep := buildDNSLeakReport(lanes, guards)
	if dnsRep.Leaking || dnsRep.ProxyCountry != "US" || dnsRep.DirectCountry != "CN" {
		t.Fatalf("unexpected DNS leak report: %+v", dnsRep)
	}
	trust := buildClaudeTrustReport(lanes, targets, guards, dnsRep)
	if trust.Score < 92 || trust.Grade != "A+" {
		t.Fatalf("expected A+ (>=92) for clean residential lane, got %d (%s)", trust.Score, trust.Grade)
	}
	if len(trust.Factors) < 6 {
		t.Fatalf("expected 6 trust factors, got %d", len(trust.Factors))
	}
}
