package traffic

import (
	"context"
	"testing"
	"time"
)

func TestBuildSecurityRadarBaselineBlockedAndPublicIPs(t *testing.T) {
	tc := NewCollectorWithMode(t.TempDir(), false)
	now := time.Now().Truncate(time.Minute)

	// Populate 75 prior minutes (5 fifteen-minute slots >= 4 required) + 1 recent spike minute
	tc.Mu.Lock()
	for i := 95; i >= 20; i-- {
		m := now.Add(-time.Duration(i) * time.Minute).Unix()
		bk := NewActiveBucket(m)
		bk.Clients["192.0.2.119"] = &ClientBucketStat{DirectDown: 1024 * 1024, Conns: 2}
		tc.Sealed[m] = bk
	}
	recent := now.Add(-2 * time.Minute).Unix()
	rb := NewActiveBucket(recent)
	rb.Clients["192.0.2.119"] = &ClientBucketStat{
		ProxyDown: 120 * 1024 * 1024,
		ProxyUp:   5 * 1024 * 1024,
		Conns:     12,
	}
	rb.Clients["192.0.2.150"] = &ClientBucketStat{
		DirectUp:   60 * 1024 * 1024,
		DirectDown: 10 * 1024 * 1024,
		Conns:      4,
	}
	rb.Domains["ads.tracker.example"] = &DomainBucketStat{
		Egress: "REJECT", Rule: "RULE-SET,adblock", Conns: 7,
	}
	rb.Domains["zero-conn.example"] = &DomainBucketStat{
		Egress: "REJECT", Rule: "REJECT", Conns: 0, // must NOT fabricate 1 hit
	}
	rb.Domains["allowed-ad-rule.example"] = &DomainBucketStat{
		Egress: "DIRECT", Rule: "RULE-SET,adblock-allow", Conns: 5, // non-REJECT must NOT count
	}
	rb.DstIPs["1.1.1.1"] = &DstIPBucketStat{
		Down: 5 * 1024 * 1024, Conns: 3, Egress: "DIRECT", Proto: "UDP",
	}
	rb.DstIPs["192.0.2.2"] = &DstIPBucketStat{
		Down: 9 * 1024 * 1024, Conns: 1, Egress: "DIRECT", Proto: "TCP",
	}
	rb.DstIPs["::ffff:192.0.2.2"] = &DstIPBucketStat{
		Down: 9 * 1024 * 1024, Conns: 1, Egress: "DIRECT", Proto: "TCP",
	}
	tc.Sealed[recent] = rb
	tc.Mu.Unlock()

	res := tc.BuildSecurityRadar(
		context.Background(),
		"24h",
		map[string]string{"192.0.2.119": "MacBook Pro", "192.0.2.150": "Camera"},
		map[string]string{},
		map[string]string{},
		map[string]IPVendorInfo{
			"1.1.1.1": {IP: "1.1.1.1", Vendor: "Cloudflare", VendorID: "cloudflare", CertDomain: "one.one.one.one", Source: "tls443"},
		},
		false,
		0,
		map[string]int{"192.0.2.119": 80},
	)

	if !res.OK {
		t.Fatalf("expected ok")
	}
	if len(res.Alerts) < 3 {
		t.Fatalf("expected >= 3 alerts (spike + upload + fanout), got %+v", res.Alerts)
	}
	if len(res.BlockedDomains) != 1 || res.BlockedDomains[0].Domain != "ads.tracker.example" || res.BlockedHits != 7 {
		t.Fatalf("unexpected blocked domains: %+v", res.BlockedDomains)
	}
	if len(res.DirectPublicIPs) != 1 || res.DirectPublicIPs[0].IP != "1.1.1.1" || !res.DirectPublicIPs[0].Identified {
		t.Fatalf("unexpected public IPs: %+v", res.DirectPublicIPs)
	}
}

func TestBuildSecurityRadarNoFalseSpikeWhenHistoryShort(t *testing.T) {
	tc := NewCollectorWithMode(t.TempDir(), false)
	now := time.Now().Truncate(time.Minute)

	// Only 30 prior minutes (< 60 required) with steady 100MB/15m traffic: MUST NOT fire spike alert.
	tc.Mu.Lock()
	for i := 45; i >= 16; i-- {
		m := now.Add(-time.Duration(i) * time.Minute).Unix()
		bk := NewActiveBucket(m)
		bk.Clients["192.0.2.119"] = &ClientBucketStat{DirectDown: 7 * 1024 * 1024, Conns: 2}
		tc.Sealed[m] = bk
	}
	recent := now.Add(-2 * time.Minute).Unix()
	rb := NewActiveBucket(recent)
	rb.Clients["192.0.2.119"] = &ClientBucketStat{DirectDown: 100 * 1024 * 1024, Conns: 2}
	tc.Sealed[recent] = rb
	tc.Mu.Unlock()

	res := tc.BuildSecurityRadar(context.Background(), "24h", nil, nil, nil, nil, false, 0, nil)
	for _, al := range res.Alerts {
		if al.Kind == "spike" {
			t.Fatalf("unexpected false spike alert with short history: %+v", al)
		}
	}
}
