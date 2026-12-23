package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func float64Ptr(v float64) *float64 { return &v }
func intPtr(v int) *int             { return &v }

func TestSystemTelemetryUnmeasuredSerializesNull(t *testing.T) {
	raw, err := json.Marshal(SystemTelemetry{})
	if err != nil {
		t.Fatalf("marshal SystemTelemetry: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	for _, key := range []string{"cpuPct", "memUsedGb", "memTotalGb", "tempC", "load1", "wanLatencyMs", "conntrackCount", "fanRpm"} {
		val, exists := fields[key]
		if !exists {
			t.Fatalf("expected key %q to be present (not omitted), json=%s", key, string(raw))
		}
		if string(val) != "null" {
			t.Fatalf("expected unmeasured %q to serialize as null, got %s", key, string(val))
		}
	}
	coresRaw, exists := fields["cpuCores"]
	if !exists {
		t.Fatalf("expected key cpuCores to be present, json=%s", string(raw))
	}
	if string(coresRaw) != "[null,null,null,null]" {
		t.Fatalf("expected unmeasured cpuCores to serialize as [null,null,null,null], got %s", string(coresRaw))
	}
}

func TestSystemTelemetryMeasuredZeroDistinctFromNull(t *testing.T) {
	sys := SystemTelemetry{
		CPUPct:         float64Ptr(0),
		CPUCores:       [4]*float64{float64Ptr(0), nil, float64Ptr(12.5), float64Ptr(0)},
		MemUsedGB:      float64Ptr(0),
		MemTotalGB:     float64Ptr(0),
		TempC:          float64Ptr(0),
		Load1:          float64Ptr(0),
		WanOnline:      true,
		WanLatencyMs:   float64Ptr(0),
		ConntrackCount: intPtr(0),
		FanRPM:         intPtr(0),
	}
	raw, err := json.Marshal(sys)
	if err != nil {
		t.Fatalf("marshal SystemTelemetry: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	for _, key := range []string{"cpuPct", "memUsedGb", "memTotalGb", "tempC", "load1", "wanLatencyMs", "conntrackCount", "fanRpm"} {
		if string(fields[key]) != "0" {
			t.Fatalf("expected measured zero %q to serialize as 0, got %s", key, string(fields[key]))
		}
	}
	if string(fields["cpuCores"]) != "[0,null,12.5,0]" {
		t.Fatalf("expected cpuCores [0,null,12.5,0], got %s", string(fields["cpuCores"]))
	}
}

func TestTelemetryHonestyNullableMemoryAndConntrack(t *testing.T) {
	// Zero-value SystemTelemetry must emit null (never 0) for MemUsedGB, MemTotalGB, ConntrackCount.
	raw, err := json.Marshal(SystemTelemetry{})
	if err != nil {
		t.Fatalf("marshal empty SystemTelemetry: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, k := range []string{"memUsedGb", "memTotalGb", "conntrackCount"} {
		if got := string(m[k]); got != "null" {
			t.Fatalf("unmeasured %s serialized as %s, want null", k, got)
		}
	}

	// Unmeasured ConntrackSnapshot (zero SampledAt) -> nil ConntrackCount -> JSON null.
	if got := conntrackCountPtr(nil); got != nil {
		t.Fatalf("conntrackCountPtr(nil) = %v, want nil", *got)
	}
	if got := conntrackCountPtr(&ConntrackSnapshot{Total: 0}); got != nil {
		t.Fatalf("conntrackCountPtr(unmeasured) = %v, want nil", *got)
	}
	measured := conntrackCountPtr(&ConntrackSnapshot{Total: 0, SampledAt: time.Now()})
	if measured == nil || *measured != 0 {
		t.Fatalf("conntrackCountPtr(measured 0) = %v, want *0", measured)
	}

	// readSystem(-1) leaves ConntrackCount nil, readSystem(0) populates *0.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}, ctx: ctx, cancel: cancel}}
	if s := a.readSystem(-1); s.ConntrackCount != nil {
		t.Fatalf("readSystem(-1).ConntrackCount = %v, want nil", *s.ConntrackCount)
	}
	if s := a.readSystem(0); s.ConntrackCount == nil || *s.ConntrackCount != 0 {
		t.Fatalf("readSystem(0).ConntrackCount = %v, want *0", s.ConntrackCount)
	}
}

func TestPortTelemetryUnmeasuredVsMeasuredZero(t *testing.T) {
	downRaw, err := json.Marshal(PortTelemetry{ID: "eth0", Status: "down"})
	if err != nil {
		t.Fatalf("marshal down port: %v", err)
	}
	var downFields map[string]json.RawMessage
	if err := json.Unmarshal(downRaw, &downFields); err != nil {
		t.Fatalf("unmarshal down port: %v", err)
	}
	for _, key := range []string{"speedMbps", "rxMbps", "txMbps"} {
		val, exists := downFields[key]
		if !exists {
			t.Fatalf("expected key %q to be present, json=%s", key, string(downRaw))
		}
		if string(val) != "null" {
			t.Fatalf("expected down port %q to serialize as null, got %s", key, string(val))
		}
	}

	upPort := PortTelemetry{
		ID:         "eth0",
		Status:     "up-1g",
		SpeedMbps:  intPtr(1000),
		RxMbps:     float64Ptr(0),
		TxMbps:     float64Ptr(0),
		RatesValid: true,
	}
	upRaw, err := json.Marshal(upPort)
	if err != nil {
		t.Fatalf("marshal up port: %v", err)
	}
	var upFields map[string]json.RawMessage
	if err := json.Unmarshal(upRaw, &upFields); err != nil {
		t.Fatalf("unmarshal up port: %v", err)
	}
	if string(upFields["speedMbps"]) != "1000" {
		t.Fatalf("expected speedMbps 1000, got %s", string(upFields["speedMbps"]))
	}
	if string(upFields["rxMbps"]) != "0" || string(upFields["txMbps"]) != "0" {
		t.Fatalf("expected measured zero rxMbps/txMbps to serialize as 0, got rx=%s tx=%s", string(upFields["rxMbps"]), string(upFields["txMbps"]))
	}
}

func TestReadCPUTempCPtrNilWhenUnavailable(t *testing.T) {
	dir := t.TempDir()
	z0 := filepath.Join(dir, "thermal_zone0")
	if err := os.MkdirAll(z0, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(z0, "type"), []byte("acpitz\n"), 0o644)
	_ = os.WriteFile(filepath.Join(z0, "temp"), []byte("49000\n"), 0o644)

	if got := readCPUTempCPtr(filepath.Join(dir, "thermal_zone*")); got != nil {
		t.Fatalf("expected nil when x86_pkg_temp is absent, got %.1f", *got)
	}

	z1 := filepath.Join(dir, "thermal_zone1")
	if err := os.MkdirAll(z1, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(z1, "type"), []byte("x86_pkg_temp\n"), 0o644)
	_ = os.WriteFile(filepath.Join(z1, "temp"), []byte("41500\n"), 0o644)

	got := readCPUTempCPtr(filepath.Join(dir, "thermal_zone*"))
	if got == nil || *got != 41.5 {
		t.Fatalf("expected 41.5 from x86_pkg_temp, got %v", got)
	}
}

func TestWANLatencyNullableWhenUnmeasuredOrOffline(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{
		life: agentLifecycle{
			cfg:    Config{DataDir: dir},
			ctx:    ctx,
			cancel: cancel,
		},
		sub: agentSubsystems{
			notify: newNotifier(""),
		},
	}

	// Never probed yet -> WanLatencyMs must be nil
	sys0 := a.readSystem(0)
	if sys0.WanLatencyMs != nil {
		t.Fatalf("expected nil WanLatencyMs before first probe, got %v", *sys0.WanLatencyMs)
	}

	// Offline probe -> WanLatencyMs must remain nil
	now := time.Now()
	a.recordWAN(now.UnixMilli(), SystemTelemetry{WanOnline: false, WanLatencyMs: nil})
	a.life.workers.Wait()
	sysOff := a.readSystem(0)
	if sysOff.WanLatencyMs != nil {
		t.Fatalf("expected nil WanLatencyMs when WAN probe is offline, got %v", *sysOff.WanLatencyMs)
	}

	// Online probe with real measured 0.0ms -> WanLatencyMs must be non-nil 0
	a.recordWAN(now.Add(time.Second).UnixMilli(), SystemTelemetry{WanOnline: true, WanLatencyMs: float64Ptr(0)})
	a.life.workers.Wait()
	sysZero := a.readSystem(0)
	if sysZero.WanLatencyMs == nil || *sysZero.WanLatencyMs != 0 {
		t.Fatalf("expected non-nil 0 WanLatencyMs when measured online, got %v", sysZero.WanLatencyMs)
	}
}
