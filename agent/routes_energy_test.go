package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/energy"
)

func writeServerWSFrame(bw *bufio.Writer, fin bool, opcode byte, payload []byte) error {
	b0 := opcode & 0x0f
	if fin {
		b0 |= 0x80
	}
	if err := bw.WriteByte(b0); err != nil {
		return err
	}
	n := len(payload)
	switch {
	case n < 126:
		if err := bw.WriteByte(byte(n)); err != nil {
			return err
		}
	case n <= 65535:
		if err := bw.WriteByte(126); err != nil {
			return err
		}
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(n))
		if _, err := bw.Write(ext[:]); err != nil {
			return err
		}
	default:
		if err := bw.WriteByte(127); err != nil {
			return err
		}
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		if _, err := bw.Write(ext[:]); err != nil {
			return err
		}
	}
	if _, err := bw.Write(payload); err != nil {
		return err
	}
	return bw.Flush()
}

func startFakeZ2MWSServer(t *testing.T, frames [][]byte, hitCount *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
		if key == "" {
			http.Error(w, "missing ws key", http.StatusBadRequest)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		hitCount.Add(1)
		sum := sha1.Sum([]byte(key + energy.RFC6455GUID))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)
		_ = rw.Flush()

		// Send a Ping frame first to verify client Pong handling.
		_ = writeServerWSFrame(rw.Writer, true, 9, []byte("hb"))

		for i, msg := range frames {
			if i == 1 && len(msg) > 20 {
				// Send frame 1 as two fragmented frames (opcode=1 fin=false + opcode=0 fin=true).
				mid := len(msg) / 2
				_ = writeServerWSFrame(rw.Writer, false, 1, msg[:mid])
				_ = writeServerWSFrame(rw.Writer, true, 0, msg[mid:])
				continue
			}
			_ = writeServerWSFrame(rw.Writer, true, 1, msg)
		}
		// Cleanly close so tests finish instantaneously without waiting for idle timeout.
		_ = writeServerWSFrame(rw.Writer, true, 8, nil)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func buildEnergyTestAgent(t *testing.T, wsURL string) (*Agent, servicesRoutes) {
	t.Helper()
	globalEnergyStore.Reset()
	t.Cleanup(globalEnergyStore.Reset)

	dir := t.TempDir()
	site := config.Default()
	site.HostName = "lab-router-gw1"
	if wsURL != "" {
		site.Energy = &config.EnergyConfig{
			Z2MWsURL:        wsURL,
			TariffRmbPerKwh: 0.68,
			Currency:        "¥",
			PlugAliases: map[string]string{
				"smart_plug_04": "Rack Main Strip #04",
			},
		}
	}
	site.Normalize()
	if raw, err := json.MarshalIndent(site, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "site.json"), raw, 0o600); err != nil {
			t.Fatalf("write site.json: %v", err)
		}
	}

	a := &Agent{}
	ctx, cancel := context.WithCancel(context.Background())
	a.life.ctx = ctx
	t.Cleanup(func() {
		cancel()
		a.life.workers.Wait()
	})
	a.life.cfg.DataDir = dir
	a.life.site = site
	return a, servicesRoutes{a: a}
}

func TestEnergyUnconfiguredAndAuthRoutes(t *testing.T) {
	readTok := &auth.TokenInfo{ID: "r", Name: "R", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "o", Name: "O", Scopes: []string{auth.ScopeOps}}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/energy", readTok) {
		t.Fatal("GET /api/v2/energy must allow ScopeRead")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/energy/config", readTok) {
		t.Fatal("POST /api/v2/energy/config must deny ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/energy/config", opsTok) {
		t.Fatal("POST /api/v2/energy/config must allow ScopeOps")
	}

	_, h := buildEnergyTestAgent(t, "")
	rec := httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy", nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("unconfigured energy want 200, got %d", rec.Code)
	}
	var resp energy.FleetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode unconfigured energy: %v", err)
	}
	if resp.Configured || resp.Online || resp.BridgeState != "unconfigured" || resp.TariffRmbPerKwh != 0.68 {
		t.Fatalf("unexpected unconfigured energy payload: %+v", resp)
	}
}

func TestEnergyWSBurstDeltasCacheAndConfig(t *testing.T) {
	// Include 2 power-metering plugs (one large bridge/devices JSON > 126 bytes to exercise 16-bit WS frame length)
	// plus 1 battery-powered temperature sensor (with mV voltage, must be excluded from plugs!).
	devicesPayload, _ := json.Marshal(map[string]any{
		"topic": "bridge/devices",
		"payload": []map[string]any{
			{"friendly_name": "smart_plug_04", "ieee_address": "0x0200000000000004", "model_id": "ZNCZ15LM", "manufacturer": "LUMI", "definition": map[string]any{"model": "ZNCZ15LM", "vendor": "Aqara", "description": "Smart plug with power monitoring"}},
			{"friendly_name": "smart_plug_02", "ieee_address": "0x0200000000000002", "model_id": "ZNCZ04LM", "manufacturer": "LUMI", "definition": map[string]any{"model": "ZNCZ04LM", "vendor": "Aqara", "description": "Secondary rack plug"}},
			{"friendly_name": "temp_sensor_01", "ieee_address": "0x0200000000000099", "model_id": "WSDCGQ11LM", "manufacturer": "LUMI"},
		},
	})
	frames := [][]byte{
		[]byte(`{"topic":"bridge/state","payload":{"state":"online"}}`),
		devicesPayload,
		[]byte(`{"topic":"smart_plug_02","payload":{"state":"ON","power":100.0,"voltage":230,"current":0.45,"energy":200.5,"device_temperature":25,"linkquality":180,"power_outage_count":1}}`),
		[]byte(`{"topic":"smart_plug_04","payload":{"state":"ON","power":300.0,"voltage":234,"current":1.30,"energy":645.15,"device_temperature":22,"linkquality":214,"power_outage_count":2}}`),
		[]byte(`{"topic":"temp_sensor_01","payload":{"temperature":24.1,"humidity":45,"battery":98,"voltage":3045,"linkquality":150}}`),
		[]byte(`{"topic":"smart_plug_04/availability","payload":{"state":"online"}}`),
	}

	var hits atomic.Int32
	wsSrv := startFakeZ2MWSServer(t, frames, &hits)
	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/api"
	a, h := buildEnergyTestAgent(t, wsURL)

	// Seed history with an older sample from earlier today & 3h ago to verify real todayKwh, last24hKwh, and peakPower24hW.
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	earlierToday := todayStart.Add(1 * time.Minute)
	if earlierToday.After(now.Add(-2 * time.Minute)) {
		earlierToday = now.Add(-2 * time.Minute)
	}
	seed := []energy.PersistedSample{
		{At: now.Add(-8 * 24 * time.Hour).UnixMilli(), TotalPowerW: 999.0, TotalEnergyKwh: 100.0}, // >7d, must be pruned
		{At: earlierToday.UnixMilli(), TotalPowerW: 512.5, TotalEnergyKwh: 840.65, PlugEnergy: map[string]float64{"smart_plug_04": 642.15, "smart_plug_02": 198.5}},
	}
	seedRaw, _ := json.Marshal(seed)
	if err := os.WriteFile(filepath.Join(a.life.cfg.DataDir, "energy-history.json"), seedRaw, 0o600); err != nil {
		t.Fatalf("seed history: %v", err)
	}

	// 1. Live fetch
	rec := httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy", nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/energy want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp energy.FleetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode energy response: %v", err)
	}
	if !resp.Configured || !resp.Online || resp.BridgeState != "online" {
		t.Fatalf("unexpected status: %+v", resp)
	}
	if len(resp.Plugs) != 2 {
		t.Fatalf("expected exactly 2 power plugs (battery sensor excluded), got %d: %+v", len(resp.Plugs), resp.Plugs)
	}
	if resp.Plugs[0].ID != "smart_plug_04" || resp.Plugs[0].Alias != "Rack Main Strip #04" || resp.Plugs[0].SharePct != 75.0 || resp.Plugs[0].Model != "ZNCZ15LM" || resp.Plugs[0].Vendor != "Aqara" {
		t.Fatalf("top plug mismatch: %+v", resp.Plugs[0])
	}
	if resp.Plugs[0].TodayKwh != 3.0 || resp.Plugs[1].TodayKwh != 2.0 {
		t.Fatalf("per-plug todayKwh mismatch: plug0=%.2f plug1=%.2f", resp.Plugs[0].TodayKwh, resp.Plugs[1].TodayKwh)
	}
	if resp.Summary.TotalPowerW != 400.0 || resp.Summary.AvgVoltageV != 232.0 || resp.Summary.TotalCurrentA != 1.75 || resp.Summary.TotalEnergyKwh != 845.65 {
		t.Fatalf("summary totals mismatch: %+v", resp.Summary)
	}
	if resp.Summary.TodayKwh != 5.0 || resp.Summary.Last24hKwh != 5.0 || resp.Summary.PeakPower24hW != 512.5 {
		t.Fatalf("summary deltas/peak mismatch: %+v", resp.Summary)
	}
	if resp.Summary.EstDailyKwh != 9.6 || resp.Summary.EstMonthlyKwh != 288.0 || resp.Summary.EstDailyCost != 6.53 {
		t.Fatalf("summary estimates mismatch: %+v", resp.Summary)
	}
	// Verify >7d history sample was pruned and new sample persisted
	if len(resp.History) != 2 {
		t.Fatalf("expected 2 history samples after >7d prune, got %d: %+v", len(resp.History), resp.History)
	}

	// 2. Second GET within 15s hits cache (no extra WS hit)
	rec = httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy", nil)))
	if hits.Load() != 1 {
		t.Fatalf("expected 1 WS hit (cached), got %d", hits.Load())
	}

	// 3. ?refresh=1 bypasses cache
	rec = httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy?refresh=1", nil)))
	if hits.Load() != 2 {
		t.Fatalf("expected 2 WS hits after refresh=1, got %d", hits.Load())
	}

	// 4. POST /api/v2/energy/config validation & persistence
	rec = httptest.NewRecorder()
	h.handleV2EnergyConfig(rec, withReadAuth(httptest.NewRequest(http.MethodPost, "/api/v2/energy/config", bytes.NewBufferString(`{"tariffRmbPerKwh":0.75}`))))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token energy/config want 403, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.handleV2EnergyConfig(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/energy/config", bytes.NewBufferString(`{"tariffRmbPerKwh":99}`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range tariff want 400, got %d", rec.Code)
	}
	longAlias := strings.Repeat("a", 49)
	rec = httptest.NewRecorder()
	h.handleV2EnergyConfig(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/energy/config", bytes.NewBufferString(`{"plugAliases":{"smart_plug_02":"`+longAlias+`"}}`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("overlong alias want 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.handleV2EnergyConfig(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/energy/config", bytes.NewBufferString(`{"tariffRmbPerKwh":0.80,"plugAliases":{"smart_plug_02":"NAS Rack Strip #02"}}`))))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid energy/config want 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Subsequent GET reflects invalidated cache, new tariff 0.80, and preserved+updated aliases.
	rec = httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy", nil)))
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode post-config energy: %v", err)
	}
	if resp.TariffRmbPerKwh != 0.80 || resp.Plugs[1].Alias != "NAS Rack Strip #02" || resp.Plugs[0].Alias != "Rack Main Strip #04" {
		t.Fatalf("updated tariff/aliases not reflected: tariff=%.2f plugs=%+v", resp.TariffRmbPerKwh, resp.Plugs)
	}
	page := a.toolbox().audit.query(auditQuery{Category: "energy", Until: time.Now().Add(time.Minute).UnixMilli(), Limit: 20})
	if len(page.Events) < 1 {
		t.Fatalf("expected >=1 audit event for energy/config update, got %d", len(page.Events))
	}
}

func TestEnergyHistoryCap500Downsample(t *testing.T) {
	now := time.Now()
	in := make([]energy.PersistedSample, 0, 700)
	for i := 0; i < 700; i++ {
		in = append(in, energy.PersistedSample{
			At:             now.Add(-time.Duration(700-i) * time.Minute).UnixMilli(),
			TotalPowerW:    float64(300 + i%50),
			TotalEnergyKwh: float64(500 + i),
		})
	}
	out := energy.PruneAndCapSamples(in, now)
	if len(out) != energy.HistoryMaxLen {
		t.Fatalf("expected downsampled history len=%d, got %d", energy.HistoryMaxLen, len(out))
	}
	if out[len(out)-1].TotalEnergyKwh != in[len(in)-1].TotalEnergyKwh {
		t.Fatal("most recent sample must be preserved after downsampling")
	}
}

func TestEnergyCascadedPlugDeduplication(t *testing.T) {
	frames := [][]byte{
		[]byte(`{"topic":"bridge/state","payload":{"state":"online"}}`),
		[]byte(`{"topic":"tiny_plug_02","payload":{"state":"ON","power":260.0,"voltage":232,"current":1.15,"energy":400.0}}`),
		[]byte(`{"topic":"smart_plug_04","payload":{"state":"ON","power":228.0,"voltage":232,"current":1.00,"energy":350.0}}`),
		[]byte(`{"topic":"smart_plug_05","payload":{"state":"ON","power":102.0,"voltage":232,"current":0.45,"energy":150.0}}`),
		[]byte(`{"topic":"orphan_child","payload":{"state":"ON","power":20.0,"voltage":232,"current":0.10,"energy":10.0}}`),
	}
	var hits atomic.Int32
	wsSrv := startFakeZ2MWSServer(t, frames, &hits)
	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/api"
	a, h := buildEnergyTestAgent(t, wsURL)
	a.life.site.Energy.PlugAliases["tiny_plug_02"] = "Rack Root #02"
	a.life.site.Energy.PlugParents = map[string]string{
		"smart_plug_04": "tiny_plug_02",
		"smart_plug_05": "smart_plug_04",
		"orphan_child":  "missing_parent",
	}

	rec := httptest.NewRecorder()
	h.handleV2Energy(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/energy?refresh=1", nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/energy want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp energy.FleetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode energy response: %v", err)
	}
	// Total must sum only root plugs (tiny_plug_02=260W + orphan_child=20W = 280W);
	// smart_plug_04 and smart_plug_05 are cascaded children and excluded from totals.
	if resp.Summary.TotalPowerW != 280.0 || resp.Summary.TotalEnergyKwh != 410.0 || resp.Summary.TotalCurrentA != 1.25 {
		t.Fatalf("deduplicated totals mismatch: %+v", resp.Summary)
	}
	if resp.Summary.RootPlugCount != 2 || resp.Summary.ExcludedPlugCount != 2 || resp.Summary.PlugCount != 4 {
		t.Fatalf("root/excluded plug counts mismatch: %+v", resp.Summary)
	}
	byID := make(map[string]energy.PlugItem, len(resp.Plugs))
	for _, p := range resp.Plugs {
		byID[p.ID] = p
	}
	if byID["tiny_plug_02"].ExcludedFromTotal {
		t.Fatal("root plug tiny_plug_02 must not be excluded")
	}
	if !byID["smart_plug_04"].ExcludedFromTotal || byID["smart_plug_04"].ParentAlias != "Rack Root #02" {
		t.Fatalf("smart_plug_04 cascade metadata mismatch: %+v", byID["smart_plug_04"])
	}
	if !byID["smart_plug_05"].ExcludedFromTotal || byID["smart_plug_05"].ParentID != "smart_plug_04" {
		t.Fatalf("smart_plug_05 cascade metadata mismatch: %+v", byID["smart_plug_05"])
	}
	if byID["orphan_child"].ExcludedFromTotal {
		t.Fatal("orphan_child whose parent is absent must safely fall back to included")
	}
}
