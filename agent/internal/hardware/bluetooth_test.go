package hardware

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const fakeHADevices = `{"data":{"devices":[
 {"identifiers":[["xiaomi_home","cn_900000902"]],"name":"插座","name_by_user":"床头插座","area_id":"room1","model":"plug.test"},
 {"identifiers":[["xiaomi_home","cn_blt_fixture01"]],"name":"温度计","area_id":"room1"},
 {"identifiers":[["xiaomi_home","cn_900000901"]],"name":"网关"}
]}}`

func btFixture(t *testing.T) []byte {
	t.Helper()
	b, e := os.ReadFile("../../testdata/bluetooth-fictional.txt")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func fakeHA(t *testing.T, devices string) string {
	t.Helper()
	dir := t.TempDir()
	for file, data := range map[string]string{
		"core.device_registry": devices,
		"core.area_registry":   `{"data":{"areas":[{"area_id":"room1","name":"示例房间"}]}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBluetoothFictionalFrames(t *testing.T) {
	raw := btFixture(t)
	s := ParseBluetooth(raw)
	if !s.Available || len(s.Gateways) != 2 || len(s.Devices) != 3 || s.Gateways[0].Firmware != "0.0.1_fixture" || s.Gateways[1].Firmware != "" {
		t.Fatal(s)
	}
	mesh, ble, prop := s.Devices[0], s.Devices[1], s.Devices[2]
	if mesh.Type != "mesh" || mesh.Hops == nil || *mesh.Hops != 0 || *mesh.RSSI != -69 || mesh.Heartbeat.Unix() != 1797374024 {
		t.Fatal(mesh)
	}
	if ble.Type != "ble" || ble.Gateway != "900000901" || *ble.RSSI != -49 || ble.Hops != nil || ble.MAC != "02:00:00:00:FE:01" || *ble.Product != 99999 || len(ble.Properties) != 1 {
		t.Fatal(ble)
	}
	r := ble.Properties[0]
	if r.SIID != 3 || r.PIID != 1 || string(r.Value) != "14.9" || r.At.Format(time.RFC3339Nano) != "2026-12-16T06:33:40.493+08:00" {
		t.Fatal(r)
	}
	if prop.Heartbeat != nil || prop.RSSI != nil || prop.Type != "" || string(prop.Properties[0].Value) != "false" {
		t.Fatal(prop)
	}
	for _, sample := range []string{"", "junk", "truncated js = {", `bad js = {"params":{}}`} {
		s := ParseBluetooth([]byte(sample))
		if s.Available || s.Reason == "" || s.Devices != nil {
			t.Fatal(s)
		}
	}
	repeated := ParseBluetooth([]byte(strings.Repeat(string(raw), 12)))
	if len(repeated.Devices[1].Properties) != 5 {
		t.Fatal("unbounded property history")
	}
}

func TestBluetoothLeasedEndpointAndAlias(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait() })

	aliasPath := filepath.Join(t.TempDir(), "aliases.json")
	haDir := fakeHA(t, fakeHADevices)
	raw := btFixture(t)
	var reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	fakeSSH := func(script string) []string { return []string{"-o", "BatchMode=yes", "ap.example", script} }

	var store BluetoothStore
	deps := BluetoothDeps{
		Ctx: func() context.Context { return ctx },
		StartWorker: func(fn func()) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				fn()
			}()
		},
		SSHArgs:   fakeSSH,
		AliasPath: func() string { return aliasPath },
		HADir:     func() string { return haDir },
		Run: func(ctx context.Context, c ToolCmd) ([]byte, error) {
			if c.Name != "/usr/bin/ssh" || c.Class != "ap-log" || c.Timeout != 5*time.Second || c.MaxOut != BTLogLimit || !slices.Equal(c.Args, fakeSSH(BTTailCmd)) {
				t.Error("unexpected command")
			}
			if reads.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
				return raw, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}

	mux := http.NewServeMux()
	store.RegisterRoutes(mux, deps)
	get := func() BTSnapshot {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/bluetooth/devices", nil))
		var s BTSnapshot
		if json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Error("missing snapshot")
		}
		return s
	}
	done := make(chan BTSnapshot, 2)
	go func() { done <- get() }()
	<-started
	go func() { done <- get() }()
	close(release)
	for i := 0; i < 2; i++ {
		if s := <-done; !s.Available || s.Devices[1].Name != "温度计" {
			t.Fatal(s)
		}
	}
	post := func(body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/bluetooth/alias", strings.NewReader(body)))
		return w.Code
	}
	if post(`{"did":"../bad","alias":"x"}`) != 400 || post(`{"did":"blt.fixture01"}`) != 400 {
		t.Fatal("invalid alias accepted")
	}
	if post(`{"did":"blt.fixture01","alias":"虚构温度计"}`) != 200 || get().Devices[1].Alias != "虚构温度计" {
		t.Fatal("alias not visible")
	}
	var restored BluetoothStore
	restored.aliasMu.Lock()
	err := restored.loadAliasesLocked(aliasPath)
	aliases := maps.Clone(restored.aliases)
	restored.aliasMu.Unlock()
	if err != nil || len(aliases) != 1 || aliases["blt.fixture01"] != "虚构温度计" {
		t.Fatal("alias not persistent")
	}
	if post(`{"did":"blt.fixture01","alias":""}`) != 200 || get().Devices[1].Alias != "" || get().Devices[1].Name != "温度计" || reads.Load() != 1 {
		t.Fatal("lease duplicated a read or failed to clear alias")
	}
}

func TestBluetoothLeaseExpiryAndFailedRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()

	calls := 0
	var store BluetoothStore
	deps := BluetoothDeps{
		Ctx: func() context.Context { return ctx },
		StartWorker: func(fn func()) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				fn()
			}()
		},
		Run: func(context.Context, ToolCmd) ([]byte, error) { calls++; return nil, errors.New("fixture failure") },
	}
	store.mu.Lock()
	store.until = time.Now().Add(-time.Millisecond)
	store.mu.Unlock()
	store.Loop(deps)
	if calls != 0 {
		t.Fatal("expired lease read the AP")
	}
	s, err := store.View(ctx, deps)
	if err != nil || s.Available || s.Reason == "" || s.Devices != nil || s.Gateways != nil || calls != 1 {
		t.Fatal(s, err)
	}
}

func TestBluetoothMissingAndPrivateFields(t *testing.T) {
	for _, value := range []string{`"opaque-fixture-value"`, `"private location"`} {
		if BTReadingValue(json.RawMessage(value)) != nil {
			t.Fatal("opaque text left in snapshot")
		}
	}
	for _, value := range []string{`"locked"`, `false`, `0`} {
		if string(BTReadingValue(json.RawMessage(value))) != value {
			t.Fatal("measured state lost")
		}
	}
	s := ParseBluetooth(btFixture(t))
	if s.Devices[2].LastSeen == nil || s.Devices[2].Heartbeat != nil {
		t.Fatal("property timestamp misrepresented as a heartbeat")
	}
}
