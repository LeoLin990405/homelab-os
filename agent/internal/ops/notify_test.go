package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type panelTransport func(*http.Request) (*http.Response, error)

func (f panelTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func configuredNotifier(t *testing.T) *Notifier {
	t.Helper()
	n := NewNotifier(filepath.Join(t.TempDir(), "notify.json"))
	enabled := true
	if e := n.Save(NotifyUpdate{Enabled: &enabled, Webhook: "https://sink.invalid/fixture"}); e != nil {
		t.Fatal(e)
	}
	return n
}

func TestNotifyWriteOnlyConfigAndAudit(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "notify.json")
	n := NewNotifier(path)
	al := NewAuditLog(d, nil)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	al.StartWorker(ctx, &wg)
	defer func() { cancel(); wg.Wait() }()

	mux := http.NewServeMux()
	RegisterNotifyRoutes(mux, NotifyRouteDeps{
		Notifier: n,
		RecordAudit: func(cat, lvl, sum string, f map[string]string) {
			al.Record(ctx, &wg, cat, lvl, sum, f)
		},
	})

	call := func(method, routePath, body string, want int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, routePath, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
		}
		raw := w.Body.String()
		for _, secret := range []string{"sink.invalid", "12345:fixture", "-77777"} {
			if strings.Contains(raw, secret) {
				t.Fatal("credential exposed")
			}
		}
		var v map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	const route = "/api/v1/notify"
	if v := call("GET", route, "", 200); v["enabled"] != false || v["last"] != nil {
		t.Fatal("unexpected default")
	}
	call("POST", route+"/test", "", 409)
	v := call("POST", route, `{"enabled":true,"events":{"device":false},"webhook":"https://sink.invalid/fixture","token":"12345:fixture","chat":"-77777"}`, 200)
	if v["webhookConfigured"] != true || v["telegramConfigured"] != true {
		t.Fatal("missing channels")
	}
	call("POST", route, `{"events":{"wan":false},"token":"","webhook":"","chat":""}`, 200)
	call("POST", route, `{"webhook":"file:///invalid"}`, 400)
	call("POST", route, `{"events":{"invalid":true}}`, 400)
	call("POST", route, `{"token":"bad"}{}`, 400)
	call("POST", route+"/test", "", 202)

	c := NewNotifier(path).config.Load()
	if !c.Enabled || c.Events["wan"] || c.Events["device"] || c.Token != "12345:fixture" || c.Webhook != "https://sink.invalid/fixture" {
		t.Fatal("blank update or restart lost config")
	}
	info, e := os.Stat(path)
	if e != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("wrong config mode")
	}
	cancel()
	wg.Wait()
	files, _ := filepath.Glob(filepath.Join(d, "audit", "*.jsonl"))
	if len(files) != 1 {
		t.Fatal("missing audit trail")
	}
	raw, _ := os.ReadFile(files[0])
	s := string(raw)
	if !strings.Contains(s, "更新通知配置") || !strings.Contains(s, "发送测试通知") || strings.Contains(s, "sink.invalid") || strings.Contains(s, "12345:fixture") || strings.Contains(s, "-77777") {
		t.Fatal("invalid audit redaction")
	}
}

func TestNotifyQueueSilenceTransitionsAndCapacity(t *testing.T) {
	n := configuredNotifier(t)
	var streak FailureStreak
	for _, ok := range []bool{false, false, true, false, false} {
		streak.Observe(n, "fixture", "测试采集", ok)
	}
	if len(n.pending) != 0 {
		t.Fatal("premature alert")
	}
	for _, ok := range []bool{false, false, true, true} {
		streak.Observe(n, "fixture", "测试采集", ok)
	}
	var heat DiskHeat
	for _, c := range []float64{45, 46, 47, 0, 45} {
		heat.Observe(n, "NVMe", c)
	}
	for _, label := range []string{"采集连续失败", "采集已恢复", "磁盘温度超阈值", "磁盘温度恢复"} {
		e, ok := n.Next()
		if !ok || e.Msg.Event != label {
			t.Fatal("missing transition", label)
		}
	}
	if !n.Publish("wan", "fixture", "WAN 断线", "") || n.Publish("wan", "fixture", "WAN 断线", "") || !n.Publish("wan", "fixture", "WAN 已恢复", "") {
		t.Fatal("silencing discarded recovery or repeated alarm")
	}
	for i := 0; i < NotifyQueueLimit+1; i++ {
		n.Publish("device", fmt.Sprint(i), "发现未确认设备", fmt.Sprintf("虚构别名%d", i))
	}
	e, _ := n.Next()
	if n.dropped != 3 || e.Msg.Alias != "虚构别名1" || len(n.pending) != NotifyQueueLimit-1 {
		t.Fatal("overflow failed to drop oldest")
	}
}

func TestNotifyDeliveryIsBoundedAndPrivate(t *testing.T) {
	n := configuredNotifier(t)
	if err := n.Save(NotifyUpdate{Token: "12345:fixture", Chat: "-77777"}); err != nil {
		t.Fatal(err)
	}
	var webhook, telegram int
	n.client.Transport = panelTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		s := string(raw)
		if r.Method != "POST" || strings.Contains(s, "02:00:00") || strings.Contains(s, "sink.invalid") || strings.Contains(s, "12345:fixture") {
			t.Error("private fields in payload")
		}
		status := 200
		switch r.URL.Host {
		case "sink.invalid":
			webhook++
			status = 503
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if len(body) != 3 || body["alias"] != "虚构传感器" || body["at"] == nil {
				t.Error("bad webhook")
			}
		case "api.telegram.org":
			telegram++
			if !strings.Contains(s, "虚构传感器") || !strings.HasSuffix(r.URL.Path, "/sendMessage") {
				t.Error("bad telegram")
			}
		default:
			t.Error("unexpected destination")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":"fixture"}`))}, nil
	})
	n.Publish("device", "02:00:00:00:fe:01", "发现未确认设备", "虚构传感器")
	e, _ := n.Next()
	n.Deliver(context.Background(), e)
	if n.client.Timeout <= 0 || n.client.Timeout > 5*time.Second || webhook != 3 || telegram != 1 || n.last.Channels["webhook"] != "HTTP 503" || n.last.Channels["telegram"] != "已发送" {
		t.Fatal("bad delivery result or attempt budget")
	}
	disabled := false
	_ = n.Save(NotifyUpdate{Enabled: &disabled})
	n.Deliver(context.Background(), e)
	if webhook != 3 || telegram != 1 {
		t.Fatal("sent queued event after disabling")
	}
}

func TestGuardianRollbackDatagramFixture(t *testing.T) {
	dir, err := os.MkdirTemp(".", "b2-sock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "restore.sock")
	n := configuredNotifier(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ListenForRestores(ctx, path, n)
	}()
	defer func() { cancel(); <-done }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("socket missing")
		}
		time.Sleep(time.Millisecond)
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, msg := range []string{"invalid", strings.Repeat("g", 32), strings.Repeat("a", 32)} {
		if _, err := conn.Write([]byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-n.signal:
	case <-time.After(2 * time.Second):
		t.Fatal("missing rollback")
	}
	e, ok := n.Next()
	if !ok || e.Kind != "rollback" || e.Msg.Event != "配置已自动回滚" || e.Msg.Alias != "" {
		t.Fatal("invalid rollback event")
	}
	if _, ok := n.Next(); ok {
		t.Fatal("accepted invalid receipt")
	}
}
