package main

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDirectionalRates(t *testing.T) {
	now := time.Now()
	var s []RateSample
	for i := 0; i < rateCapacity+10; i++ {
		s = appendRate(s, now.Add(time.Duration(i)*2*time.Second), 2, 300, 8010, 100, 10)
	}
	if len(s) != rateCapacity || s[0].At != now.Add(20*time.Second).UnixMilli() || s[0].Up != 100 || s[0].Down != 4000 {
		t.Fatal("wrong history window", len(s))
	}
	if appendRate(s, now, 7, 10, 20, 1, 1) != nil || appendRate(s, now, 2, 5, 20, 10, 10) != nil {
		t.Fatal("unexpected sample across gap or counter reset")
	}
}

func TestRateHistory(t *testing.T) {
	installTestSite(t)
	dir := t.TempDir()
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: dir, StaticDir: dir}}, sub: agentSubsystems{traffic: NewTrafficCollector(dir)}}
	now := time.Now().UnixMilli()
	snap := TelemetrySnapshot{Timestamp: now, Traffic24h: &trafficTotals{Total: 900, Proxy: 400}}
	for i := rateCapacity - 1; i >= 0; i-- {
		snap.WANRates = append(snap.WANRates, RateSample{At: now - int64(i*2000), Up: 7, Down: 11})
		snap.Mihomo.Rates = append(snap.Mihomo.Rates, RateSample{At: now - int64(i*2000), Up: 4, Down: 6})
		snap.Mihomo.ProxyRates = append(snap.Mihomo.ProxyRates, RateSample{At: now - int64(i*2000), Up: 1, Down: 2})
	}
	a.cache.cachedTelem.Store(encodeTelemetry(snap))
	handler := a.routes()
	for _, q := range []string{"", "compact=1", "history=1", "compact=1&history=1"} {
		want := ratePollSize
		if strings.Contains(q, "history") {
			want = rateCapacity
		}
		req := httptest.NewRequest("GET", "/api/v1/telemetry?"+q, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = "console.example"
		req.Header.Set("Origin", "http://console.example")
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		z, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		var got TelemetrySnapshot
		if err := json.NewDecoder(z).Decode(&got); err != nil {
			t.Fatal(err)
		}
		z.Close()
		if got.Compact != strings.Contains(q, "compact") || len(got.WANRates) != want || len(got.Mihomo.Rates) != want ||
			len(got.Mihomo.ProxyRates) != want || got.Mihomo.ProxyRates[want-1] != (RateSample{At: now, Up: 1, Down: 2}) ||
			got.Traffic24h == nil || *got.Traffic24h != *snap.Traffic24h ||
			got.WANRates[want-1].At != now || got.WANRates[0].Up != 7 || got.Mihomo.Rates[0].Down != 6 {
			t.Fatal("unexpected window", q)
		}
	}
	a.saveRates()
	a.restoreRates()
	warm := (opsBridge{a}).readMihomoCached()
	if len(a.rates.wanRates) != rateCapacity || len(warm.Rates) != rateCapacity ||
		len(warm.ProxyRates) != rateCapacity || !warm.ProxyRatePending || warm.ProxyRates[0].Down != 2 {
		t.Fatal("lost or mixed rate history on upgrade")
	}
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer core.Close()
	a.life.cfg.MihomoURL, a.life.httpClient = core.URL, core.Client()
	a.sub.traffic.direct = nil // Never touch live DNS/conntrack during a fixture test.
	a.sub.traffic.pollOnce(a)
	if m := (opsBridge{a}).readMihomoCached(); m.Online || len(m.Rates) != rateCapacity ||
		len(m.ProxyRates) != rateCapacity || !m.ProxyRatePending || len(a.sub.traffic.rates) != 0 {
		t.Fatal("initial offline poll lost the restored history or fabricated a live interval")
	}
	online := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"connections":[],"downloadTotal":1000,"uploadTotal":1000}`))
	}))
	defer online.Close()
	a.life.cfg.MihomoURL, a.life.httpClient = online.URL, online.Client()
	a.sub.traffic.pollOnce(a)
	if m := (opsBridge{a}).readMihomoCached(); !m.Online || !m.ProxyRatePending || len(m.ProxyRates) != rateCapacity || len(a.sub.traffic.rates) != 0 {
		t.Fatal("restart baseline must not publish a synthetic interval")
	}
	a.sub.traffic.lastPoll = time.Now().Add(-2 * time.Second)
	a.sub.traffic.pollOnce(a)
	if m := (opsBridge{a}).readMihomoCached(); m.ProxyRatePending || len(m.ProxyRates) != rateCapacity ||
		m.ProxyRates[rateCapacity-2].Down != 2 || m.ProxyRates[rateCapacity-1].Down != 0 || len(a.sub.traffic.rates) != 1 {
		t.Fatal("first measured interval did not follow the restored graph")
	}
	// A legacy file has only the core total. Never substitute it for the proxy.
	snap.Mihomo.ProxyRates = nil
	a.cache.cachedTelem.Store(encodeTelemetry(snap))
	a.saveRates()
	a.restoreRates()
	if m := (opsBridge{a}).readMihomoCached(); len(m.ProxyRates) != 0 || m.ProxyRatePending || len(m.Rates) != rateCapacity {
		t.Fatal("legacy core totals leaked into proxy-only history")
	}
	stale := []RateSample{{At: now - 120000}}
	a.cache.cachedTelem.Store(encodeTelemetry(TelemetrySnapshot{WANRates: stale, Mihomo: MihomoTelemetry{ProxyRates: stale}}))
	a.saveRates()
	a.restoreRates()
	if len(a.rates.wanRates) != 0 || len((opsBridge{a}).readMihomoCached().ProxyRates) != 0 {
		t.Fatal("restored stale cache")
	}
}

func TestDelayScope(t *testing.T) {
	for _, bad := range []string{"", "null", "[]", `{"group":null}`, `{"group":""}`, `{"group":{}}`, `{"wrong":"self"}`, `{}{}`} {
		if _, ok := delayScope(strings.NewReader(bad)); ok {
			t.Fatalf("would expand malformed scope: %s", bad)
		}
	}
	var mu sync.Mutex
	calls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/group/fail/delay" {
			w.WriteHeader(502)
		}
		w.Write([]byte(`{"node":123}`))
	}))
	defer server.Close()
	a := &Agent{
		life: agentLifecycle{
			cfg: Config{MihomoURL: server.URL},
		},
		sub: agentSubsystems{
			traffic: NewTrafficCollector(t.TempDir()),
		},
		mihomo: agentMihomoState{
			mihomoVersion:  "v1",
			mihomoMetaTime: time.Now(),
			mihomoProxies: map[string]json.RawMessage{
				"🇺🇸 US-Own": json.RawMessage(`{"type":"Fallback","all":["US1"]}`),
				"Proxy":     json.RawMessage(`{"type":"Selector","all":["US1"]}`),
				"fail":      json.RawMessage(`{"type":"LoadBalance","all":["US1"]}`),
			},
		},
	}
	scope, ok := delayScope(strings.NewReader(`{"group":"🇺🇸 US-Own"}`))
	if m, failed := a.testDelays(t.Context(), scope); !ok || failed != 0 || m["node"] != 123 {
		t.Fatal("group request failed")
	}
	mu.Lock()
	if len(calls) != 1 || calls["/group/🇺🇸 US-Own/delay"] != 1 {
		t.Error(calls)
	}
	mu.Unlock()
	scope, ok = delayScope(strings.NewReader("{}"))
	if !ok || scope != "" {
		t.Fatal("explicit all request rejected")
	}
	if m, failed := a.testDelays(t.Context(), scope); len(m) != 1 || failed != 1 {
		t.Fatal("all groups should report partial failure")
	}
	mu.Lock()
	if len(calls) != 3 || calls["/group/🇺🇸 US-Own/delay"] != 2 || calls["/group/Proxy/delay"] != 1 || calls["/group/fail/delay"] != 1 {
		t.Error(calls)
	}
	mu.Unlock()
	if m, failed := a.testDelays(t.Context(), "fail"); len(m) != 0 || failed != 1 {
		t.Fatal("failed request reported success")
	}
}

func TestCollectorUsesCoreTotals(t *testing.T) {
	tx, rx := 1000, 2000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/connections" {
			t.Error(r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"downloadTotal": rx, "uploadTotal": tx, "connections": []any{}})
	}))
	defer server.Close()
	tc := NewTrafficCollector(t.TempDir())
	tc.direct = nil
	a := &Agent{life: agentLifecycle{cfg: Config{MihomoURL: server.URL}, httpClient: server.Client()}, sub: agentSubsystems{traffic: tc}, mihomo: agentMihomoState{mihomoRSSMB: 123.5}}
	tc.pollOnce(a)
	if len(tc.LatestSummary().Rates) != 0 {
		t.Fatal("cold start must be empty")
	}
	tx += 800
	rx += 8000
	tc.lastPoll = time.Now().Add(-2 * time.Second)
	tc.pollOnce(a)
	m := (opsBridge{a}).readMihomoCached()
	if len(m.Rates) != 1 || m.Rates[0].Up > 400 || m.Rates[0].Up < 370 || m.Rates[0].Down < 3700 || m.MemorySource != "rss" || m.MemoryMB != 123.5 {
		t.Fatal(m)
	}
	tx = 0
	rx = 0
	tc.lastPoll = time.Now().Add(-2 * time.Second)
	tc.pollOnce(a)
	if len(tc.LatestSummary().Rates) != 0 {
		t.Fatal("reset spiked")
	}
}

func TestObservedWAN(t *testing.T) {
	a := &Agent{}
	a.recordWAN(0, SystemTelemetry{WanOnline: true})
	h := a.recordWAN(1000, SystemTelemetry{WanOnline: false})
	if len(h) != 1 || h[0].Samples != 2 || h[0].Online != 1 {
		t.Fatal(h)
	}
	if h = a.recordWAN(25*3600000, SystemTelemetry{}); len(h) != 1 || h[0].Hour != 25 {
		t.Fatal(h)
	}
}

func TestProxyGraphOnlyCountsObservedProxyDeltas(t *testing.T) {
	calls := 0
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 4 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		i := uint64(calls)
		total := i * 2000000
		if calls == 7 {
			total = 0
		}
		rows := []liveConnection{
			{ID: "p", Chains: []string{"Node", "Group"}, Upload: min(i, 2) * 2400, Download: min(i, 2) * 8600},
			{ID: "d", Chains: []string{"DIRECT"}, Upload: i * 5200, Download: i * 220000},
			{ID: "r", Chains: []string{"REJECT"}, Download: i * 3000},
			{ID: "rd", Chains: []string{"REJECT-DROP"}, Upload: i * 3000},
			{ID: "u", Upload: i * 5500, Download: i * 6000},
			{ID: "blank", Chains: []string{""}, Download: i * 20000},
		}
		json.NewEncoder(w).Encode(map[string]any{"downloadTotal": total, "uploadTotal": total, "connections": rows})
	}))
	defer core.Close()
	tc := NewTrafficCollector(t.TempDir())
	tc.direct = nil
	a := &Agent{life: agentLifecycle{cfg: Config{MihomoURL: core.URL}, httpClient: core.Client()}, sub: agentSubsystems{traffic: tc}}
	poll := func() MihomoTelemetry {
		tc.lastPoll = time.Now().Add(-2 * time.Second)
		tc.pollOnce(a)
		return (opsBridge{a}).readMihomoCached()
	}
	if len(poll().ProxyRates) != 0 {
		t.Fatal("missing baseline")
	}
	one := poll()
	if len(one.ProxyRates) != 1 || len(one.Rates) != 1 {
		t.Fatal("missing proxy sample")
	}
	p := one.ProxyRates[0]
	if p.Up < 1050 || p.Up > 1200 || p.Down < 3800 || p.Down > 4300 || p.At != one.Rates[0].At || p.Down >= one.Rates[0].Down {
		t.Fatal("included direct, rejected or estimated bytes", p, one.Rates[0])
	}
	if len(tc.rates) != 1 || tc.rates[0].ProxyDownBps < 3800 || tc.rates[0].ProxyDownBps > 4300 ||
		one.ProxyRateMbps < .038 || one.ProxyRateMbps > .045 || tc.current.ProxyDown <= 8600 {
		t.Fatal("live proxy and minute accounting must remain separate", tc.rates, one.ProxyRateMbps, tc.current.ProxyDown)
	}
	// Explicit direct deltas are exactly 220000 / 5200 bytes. Inferring a
	// direct route for empty or rejected chains would change both ratios.
	point := tc.rates[0]
	if diff := point.DirectDownBps*5200 - point.DirectUpBps*220000; diff < -0.001 || diff > 0.001 ||
		point.DirectDownBps < 100000 || point.DirectDownBps > 110000 || one.DirectRateMbps > .901 {
		t.Fatal("unassigned or rejected bytes counted as live DIRECT", point, one.DirectRateMbps)
	}
	if tc.current.DirectDown+tc.current.ProxyDown != 2000000 || tc.current.DirectUp+tc.current.ProxyUp != 2000000 {
		t.Fatal("live classification changed accounting totals")
	}
	idle := poll()
	if len(idle.ProxyRates) != 2 || idle.ProxyRates[1].Up != 0 || idle.ProxyRates[1].Down != 0 || idle.Rates[1].Down == 0 {
		t.Fatal("direct-only interval must show real proxy zero")
	}
	if off := poll(); off.Online || len(off.ProxyRates) != 0 {
		t.Fatal("stale proxy rate when offline")
	}
	if len(poll().ProxyRates) != 0 || len(poll().ProxyRates) != 1 {
		t.Fatal("invalid recovery baseline")
	}
	if len(poll().ProxyRates) != 0 || len(tc.rates) != 3 {
		t.Fatal("counter reset must leave no sample")
	}
}

func TestTrafficHeaderUsesSame24hWindowAsAnalytics(t *testing.T) {
	tc := NewTrafficCollector(t.TempDir())
	now := time.Now().Truncate(time.Minute)
	if tc.totals24h(now) != nil {
		t.Fatal("invented totals")
	}
	for _, delta := range []time.Duration{-25 * time.Hour, -23 * time.Hour, -10 * time.Minute} {
		at := now.Add(delta).Unix()
		tc.sealed[at] = freezeMinute(&TrafficMinuteBucket{MinuteUnix: at, ProxyDown: 25, ProxyUp: 11, DirectDown: 12, DirectUp: 4})
	}
	tc.current = &TrafficMinuteBucket{MinuteUnix: now.Unix(), ProxyUp: 9, DirectDown: 18}
	got := tc.totals24h(now)
	raw, _ := tc.query(t.Context(), "24h", "", "", "", "", nil, nil, nil)
	summary := raw["summary"].(map[string]any)
	if got == nil || got.Total != 131 || got.Proxy != 81 ||
		got.Total != summary["totalUp"].(uint64)+summary["totalDown"].(uint64) ||
		got.Proxy != summary["proxyUp"].(uint64)+summary["proxyDown"].(uint64) {
		t.Fatal("inconsistent 24h totals", got)
	}
}
