package main

import "testing"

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
