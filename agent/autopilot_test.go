package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/autopilot"
)

type mockAutopilotProber struct {
	mu       sync.Mutex
	liveness map[int]autopilot.LivenessResult
	warm     map[int]autopilot.WarmProbeResult
	fallback map[int]autopilot.WarmProbeResult
	liveHits map[int]int
	warmHits map[int]int
}

func newMockProber() *mockAutopilotProber {
	return &mockAutopilotProber{
		liveness: make(map[int]autopilot.LivenessResult),
		warm:     make(map[int]autopilot.WarmProbeResult),
		fallback: make(map[int]autopilot.WarmProbeResult),
		liveHits: make(map[int]int),
		warmHits: make(map[int]int),
	}
}

func (m *mockAutopilotProber) ProbeLiveness(_ context.Context, port int, _ string) autopilot.LivenessResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.liveHits[port]++
	if r, ok := m.liveness[port]; ok {
		return r
	}
	return autopilot.LivenessResult{OK: true, LatencyMs: 150, Status: 204}
}

func (m *mockAutopilotProber) ProbeWarm(_ context.Context, port int, useFallback bool) autopilot.WarmProbeResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.warmHits[port]++
	if useFallback {
		if r, ok := m.fallback[port]; ok {
			return r
		}
	}
	if r, ok := m.warm[port]; ok {
		return r
	}
	return autopilot.WarmProbeResult{Valid: true, Reused: true, Target: "vultr", TTFBMs: 160, BodyMbps: 12.0, TotalMs: 490, Bytes: 640 * 1024}
}

type mockMihomoConn struct {
	ID     string   `json:"id"`
	Start  string   `json:"start"`
	Chains []string `json:"chains"`
	Host   string   `json:"host"`
}

type mockMihomoServer struct {
	mu         sync.Mutex
	groups     map[string]autopilot.GroupInfo
	conns      []mockMihomoConn
	puts       []string
	deletes    []string
	failPutFor map[string]bool
	putHook    func(group, target string)
	srv        *httptest.Server
}

func newMockMihomoServer() *mockMihomoServer {
	ms := &mockMihomoServer{
		groups: map[string]autopilot.GroupInfo{
			"🇺🇸 US1":            {Name: "🇺🇸 US1", Type: "Selector", Now: "🇺🇸 US1 Reality", All: []string{"🇺🇸 US1 Reality", "🇺🇸 US1 AnyTLS"}},
			"🇺🇸 US2":            {Name: "🇺🇸 US2", Type: "Selector", Now: "🇺🇸 US2 Reality", All: []string{"🇺🇸 US2 Reality", "🇺🇸 US2 AnyTLS"}},
			"🇺🇸 US3":            {Name: "🇺🇸 US3", Type: "Selector", Now: "🇺🇸 US3 Reality", All: []string{"🇺🇸 US3 Reality", "🇺🇸 US3 AnyTLS"}},
			"🇺🇸 US4":            {Name: "🇺🇸 US4", Type: "Selector", Now: "🇺🇸 US4 Reality", All: []string{"🇺🇸 US4 Reality", "🇺🇸 US4 AnyTLS"}},
			"Core":              {Name: "Core", Type: "Selector", Now: "🇺🇸 US1", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3", "🇺🇸 US-Public"}},
			"Bulk":              {Name: "Bulk", Type: "Selector", Now: "🇺🇸 US3", All: []string{"🇺🇸 US3", "🇺🇸 US4", "🇺🇸 US2", "🇺🇸 US1", "🇺🇸 US-Public"}},
			"Follow":            {Name: "Follow", Type: "Selector", Now: "🇺🇸 US1", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3"}},
			"Pinned":            {Name: "Pinned", Type: "Selector", Now: "🇺🇸 US2", All: []string{"🇺🇸 US2"}},
			"Probe-US1-Reality": {Name: "Probe-US1-Reality", Type: "Selector", Now: "🇺🇸 US1 Reality", All: []string{"🇺🇸 US1 Reality"}},
			"Probe-US1-AnyTLS":  {Name: "Probe-US1-AnyTLS", Type: "Selector", Now: "🇺🇸 US1 AnyTLS", All: []string{"🇺🇸 US1 AnyTLS"}},
			"Probe-US2-Reality": {Name: "Probe-US2-Reality", Type: "Selector", Now: "🇺🇸 US2 Reality", All: []string{"🇺🇸 US2 Reality"}},
			"Probe-US2-AnyTLS":  {Name: "Probe-US2-AnyTLS", Type: "Selector", Now: "🇺🇸 US2 AnyTLS", All: []string{"🇺🇸 US2 AnyTLS"}},
			"Probe-US3-Reality": {Name: "Probe-US3-Reality", Type: "Selector", Now: "🇺🇸 US3 Reality", All: []string{"🇺🇸 US3 Reality"}},
			"Probe-US3-AnyTLS":  {Name: "Probe-US3-AnyTLS", Type: "Selector", Now: "🇺🇸 US3 AnyTLS", All: []string{"🇺🇸 US3 AnyTLS"}},
			"Probe-US4-Reality": {Name: "Probe-US4-Reality", Type: "Selector", Now: "🇺🇸 US4 Reality", All: []string{"🇺🇸 US4 Reality"}},
			"Probe-US4-AnyTLS":  {Name: "Probe-US4-AnyTLS", Type: "Selector", Now: "🇺🇸 US4 AnyTLS", All: []string{"🇺🇸 US4 AnyTLS"}},
		},
		failPutFor: make(map[string]bool),
	}
	ms.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			ms.mu.Lock()
			cp := make(map[string]autopilot.GroupInfo, len(ms.groups))
			for k, v := range ms.groups {
				cp[k] = v
			}
			ms.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": cp})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			gName, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/proxies/"))
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			ms.mu.Lock()
			hook := ms.putHook
			fail := ms.failPutFor[gName]
			if !fail {
				if g, ok := ms.groups[gName]; ok {
					g.Now = body.Name
					ms.groups[gName] = g
				}
				ms.puts = append(ms.puts, gName+"->"+body.Name)
			}
			ms.mu.Unlock()
			if hook != nil {
				hook(gName, body.Name)
			}
			if fail {
				http.Error(w, "injected failure", http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			ms.mu.Lock()
			list := make([]map[string]any, 0, len(ms.conns))
			for _, c := range ms.conns {
				list = append(list, map[string]any{
					"id":       c.ID,
					"start":    c.Start,
					"chains":   c.Chains,
					"metadata": map[string]any{"host": c.Host},
				})
			}
			ms.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"connections": list})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
			cid, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/connections/"))
			ms.mu.Lock()
			ms.deletes = append(ms.deletes, cid)
			ms.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "v1.19.35", "mode": "rule"})
		}
	}))
	return ms
}

func (ms *mockMihomoServer) newTestAgent(t *testing.T) *Agent {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{
		life: agentLifecycle{
			cfg:        Config{DataDir: dir, MihomoURL: ms.srv.URL},
			ctx:        ctx,
			cancel:     cancel,
			httpClient: &http.Client{Timeout: 3 * time.Second},
		},
		sub: agentSubsystems{
			traffic:   NewTrafficCollector(dir),
			autopilot: NewProxyAutopilot(dir, testAutopilotTopology(t)),
		},
		rates: agentRateState{
			wanLatencyMs: 8.5,
		},
		cache: agentTelemetryCaches{
			cachedPorts: []PortTelemetry{{ID: "eth0"}},
		},
		ops: agentOpsLocks{
			proxyTestSem: make(chan struct{}, 1),
		},
	}
	t.Cleanup(func() {
		cancel()
		a.life.workers.Wait()
	})
	return a
}

// Test-only bridge methods for root integration tests (reliability_test.go, p0_security_test.go, tools_test.go).
func (ap *ProxyAutopilot) startupCycle(ctx context.Context, a *Agent) {
	if ap.mode != "" {
		_ = ap.Engine.SetMode(ap.mode)
	}
	if a != nil {
		deps := a.autopilotDeps(ap.onEvent)
		if ap.prober != nil {
			deps.Prober = ap.prober
		}
		ap.Engine.SetDeps(deps)
	}
	if ap.Engine.StartupCycle(ctx) {
		ap.cycleSeq++
	}
	ap.probing.Store(ap.Engine.Snapshot().Probing)
}

func (ap *ProxyAutopilot) runCycle(ctx context.Context, a *Agent, includeStandby, doPeriodicWarm, doDueWarmOnly bool) {
	if a != nil {
		deps := a.autopilotDeps(ap.onEvent)
		if ap.prober != nil {
			deps.Prober = ap.prober
		}
		ap.Engine.SetDeps(deps)
	}
	ap.Engine.RunCycle(ctx, includeStandby, doPeriodicWarm, doDueWarmOnly)
	snap := ap.Engine.Snapshot()
	ap.mu.Lock()
	ap.frozen = snap.Frozen
	ap.freezeReason = snap.FreezeReason
	ap.mu.Unlock()
}

func (ap *ProxyAutopilot) appendEventLocked(ev AutopilotDecisionEvent) {
	if ap.onEvent != nil {
		ap.onEvent(ev)
	}
}
