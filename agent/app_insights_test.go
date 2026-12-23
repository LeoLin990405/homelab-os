package main

import "testing"

func TestClassifyAppCategory(t *testing.T) {
	installTestSite(t)
	cases := map[string]string{
		"api.openai.com":                    "ai",
		"claude.ai":                         "ai",
		"generativelanguage.googleapis.com": "ai",
		"rr3---sn-a5mekn6k.googlevideo.com": "streaming",
		"upos-sz-mirrorcos.bilivideo.com":   "streaming",
		"raw.githubusercontent.com":         "dev",
		"gateway.icloud.com":                "apple",
		"szshort.weixin.qq.com":             "social",
		"console.example":                   "homelab",
		"io.mi.com":                         "smart",
		"cache1.steamcontent.com":           "gaming",
		"random-unknown-host.example":       "other",
	}
	for host, want := range cases {
		if got := classifyAppCategory(host); got != want {
			t.Errorf("classifyAppCategory(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestAppInsightsAggregator(t *testing.T) {
	order := []int64{1000, 4600}
	labels := map[int64]string{1000: "10:00", 4600: "11:00"}
	agg := newAppInsightsAggregator(order, labels)
	agg.addDomain(1000, "api.openai.com", 4000, 1000, 5, "US2", "ChatGPT", true)
	agg.addDomain(1000, "rr1.googlevideo.com", 9000, 500, 2, "US3", "YouTube", true)
	agg.addClientDomain("192.0.2.119", "02:00:00:00:01:01", "api.openai.com", 4000, 1000, 5, true)
	agg.addClientDomain("192.0.2.105", "02:00:00:00:01:02", "rr1.googlevideo.com", 9000, 500, 2, true)

	out := agg.build(order, map[string]string{
		"192.0.2.119": "Test Laptop",
		"192.0.2.105": "iPad Pro",
	})
	if len(out.Categories) != 2 {
		t.Fatalf("got %d categories, want 2", len(out.Categories))
	}
	if out.Categories[0].ID != "streaming" || out.Categories[0].Total != 9500 {
		t.Fatalf("top category = %+v, want streaming 9500", out.Categories[0])
	}
	if len(out.Categories[1].TopClients) != 1 || out.Categories[1].TopClients[0].Label != "Test Laptop" {
		t.Fatalf("ai top clients = %+v", out.Categories[1].TopClients)
	}
	if out.Timeline[0].ByCategory["ai"] != 5000 || out.Timeline[0].ByCategory["streaming"] != 9500 {
		t.Fatalf("timeline[0] = %+v", out.Timeline[0])
	}
}
