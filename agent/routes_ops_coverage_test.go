package main

import (
	"context"
	"encoding/json"
	"errors"
	"homelab-agent/internal/safeops"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func issueOpsConfirm(t *testing.T, a *Agent, op, target, clientIP string) string {
	t.Helper()
	tok, ok := a.toolbox().confirm.issue(op, target, clientIP, time.Now().Add(-time.Second))
	if !ok {
		t.Fatalf("failed to issue confirm token for op=%s target=%s", op, target)
	}
	return tok
}

func doOpsJSONReq(mux *http.ServeMux, method, path, body, clientIP, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = clientIP + ":41234"
	if token != "" {
		req.Header.Set("X-HL-Confirm", token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestRoutesOpsSystemServiceAndConfirm(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}, ctx: ctx, cancel: cancel}}
	a.rates.prevPortSamples = map[string]prevPortState{}
	mux := http.NewServeMux()
	(systemRoutes{a}).register(mux)

	var mu sync.Mutex
	var calls [][]string
	origExec := systemExecCombined
	systemExecCombined = func(c context.Context, name string, args ...string) ([]byte, error) {
		if c.Err() != nil {
			return nil, c.Err()
		}
		mu.Lock()
		calls = append(calls, append([]string{name}, args...))
		mu.Unlock()
		return []byte("mock-ok"), nil
	}
	t.Cleanup(func() { systemExecCombined = origExec })

	const client = "192.0.2.119"

	// Invalid inputs and protected service rules.
	if rec := doOpsJSONReq(mux, http.MethodGet, "/api/v1/service", ``, client, ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/v1/service: want 405, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{bad`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: want 400, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"sshd","action":"restart"}`, client, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("disallowed service: want 403, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"sqm","action":"reload"}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid action: want 400, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"dnsmasq","action":"stop"}`, client, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("dnsmasq stop: want 403, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"uhttpd","action":"restart"}`, client, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("uhttpd restart: want 403, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/system/sqm", `{"enabled":true,"downKbps":50,"upKbps":50}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid SQM bandwidth: want 400, got %d", rec.Code)
	}

	// Confirmation enforcement (428 without token, 200 with valid token + audit).
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"sqm","action":"stop"}`, client, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed service stop: want 428, got %d", rec.Code)
	}
	tok := issueOpsConfirm(t, a, "service-stop", "sqm:stop", client)
	rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/service", `{"name":"sqm","action":"stop"}`, client, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmed service stop: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// WAN reconnect confirmation enforcement + mocked exec + audit.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/system/wan-reconnect", `{}`, client, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed wan-reconnect: want 428, got %d", rec.Code)
	}
	wanTok := issueOpsConfirm(t, a, "wan-reconnect", "wan", client)
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/system/wan-reconnect", `{}`, client, wanTok); rec.Code != http.StatusOK {
		t.Fatalf("confirmed wan-reconnect: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	mu.Lock()
	gotCalls := len(calls)
	mu.Unlock()
	if gotCalls != 2 {
		t.Fatalf("expected 2 mocked system calls, got %d: %+v", gotCalls, calls)
	}

	events := drainAudit(a)
	var sawSvc, sawWan bool
	for _, ev := range events {
		if strings.Contains(ev.Summary, "服务控制 sqm stop") {
			sawSvc = true
		}
		if strings.Contains(ev.Summary, "执行 WAN 重新拨号") {
			sawWan = true
		}
	}
	if !sawSvc || !sawWan {
		t.Fatalf("expected service and wan audit entries, got: %+v", events)
	}
}

func TestRoutesOpsSystemRebootAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}, ctx: ctx, cancel: cancel}}
	a.rates.prevPortSamples = map[string]prevPortState{}
	mux := http.NewServeMux()
	(systemRoutes{a}).register(mux)

	origDelay, origReboot := systemRebootDelay, systemRebootExec
	systemRebootDelay = 20 * time.Millisecond
	called := make(chan struct{}, 1)
	systemRebootExec = func(c context.Context) error {
		called <- struct{}{}
		return nil
	}
	t.Cleanup(func() {
		systemRebootDelay = origDelay
		systemRebootExec = origReboot
	})

	const client = "192.0.2.119"
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/system/reboot", `{}`, client, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed reboot: want 428, got %d", rec.Code)
	}
	tok := issueOpsConfirm(t, a, "reboot", "router", client)
	rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/system/reboot", `{}`, client, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmed reboot: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("expected mocked reboot exec after short delay")
	}

	// Verify agent shutdown cancels pending delayed reboot cleanly.
	ctx2, cancel2 := context.WithCancel(context.Background())
	a2 := &Agent{life: agentLifecycle{cfg: Config{DataDir: t.TempDir()}, ctx: ctx2, cancel: cancel2}}
	a2.rates.prevPortSamples = map[string]prevPortState{}
	mux2 := http.NewServeMux()
	(systemRoutes{a2}).register(mux2)
	systemRebootDelay = 200 * time.Millisecond
	canceledCalled := make(chan struct{}, 1)
	systemRebootExec = func(c context.Context) error {
		canceledCalled <- struct{}{}
		return nil
	}
	tok2 := issueOpsConfirm(t, a2, "reboot", "router", client)
	if rec2 := doOpsJSONReq(mux2, http.MethodPost, "/api/v1/system/reboot", `{}`, client, tok2); rec2.Code != http.StatusOK {
		t.Fatalf("confirmed reboot2: want 200, got %d", rec2.Code)
	}
	cancel2()
	select {
	case <-canceledCalled:
		t.Fatal("reboot should not run after agent context cancellation")
	case <-time.After(260 * time.Millisecond):
	}
}

func TestRoutesOpsNikkiActionsAndProviders(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	a := ms.newTestAgent(t)
	mux := http.NewServeMux()
	(nikkiRoutes{a}).register(mux)

	var mu sync.Mutex
	var cmds []string
	origRun, origOut, origComb := nikkiExecRun, nikkiExecOutput, nikkiExecCombined
	nikkiExecRun = func(ctx context.Context, name string, args ...string) error {
		mu.Lock()
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		mu.Unlock()
		return nil
	}
	nikkiExecOutput = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("subscription:main\n"), nil
	}
	nikkiExecCombined = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		mu.Unlock()
		return []byte("nikki-ok"), nil
	}
	t.Cleanup(func() {
		nikkiExecRun = origRun
		nikkiExecOutput = origOut
		nikkiExecCombined = origComb
	})

	const client = "192.0.2.119"
	// Invalid action and bad JSON rejected.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/nikki/action", `{bad`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: want 400, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/nikki/action", `{"action":"wipe"}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid nikki action: want 400, got %d", rec.Code)
	}
	// Confirmation required for valid actions.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/nikki/action", `{"action":"restart"}`, client, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed nikki restart: want 428, got %d", rec.Code)
	}

	// Confirmed start runs uci set/commit + /etc/init.d/nikki restart.
	tokStart := issueOpsConfirm(t, a, "nikki-op", "start", client)
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/nikki/action", `{"action":"start"}`, client, tokStart); rec.Code != http.StatusOK {
		t.Fatalf("confirmed nikki start: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Confirmed update_subscription (non-file profile) invokes update_subscription + restart.
	tokUp := issueOpsConfirm(t, a, "nikki-op", "update_subscription", client)
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/nikki/action", `{"action":"update_subscription"}`, client, tokUp); rec.Code != http.StatusOK {
		t.Fatalf("confirmed nikki update_subscription: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Context cancellation propagates cleanly to nikki command hook.
	nikkiExecCombined = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return nil, ctx.Err()
	}
	tokStop := issueOpsConfirm(t, a, "nikki-op", "stop", client)
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nikki/action", strings.NewReader(`{"action":"stop"}`)).WithContext(cCtx)
	req.RemoteAddr = client + ":41234"
	req.Header.Set("X-HL-Confirm", tokStop)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("canceled nikki stop: want 500, got %d", rec.Code)
	}

	mu.Lock()
	joined := strings.Join(cmds, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "uci set nikki.config.enabled=1") || !strings.Contains(joined, "/etc/init.d/nikki update_subscription main") {
		t.Fatalf("unexpected nikki command sequence:\n%s", joined)
	}
}

func TestRoutesOpsConfigChangeLifecycle(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "sqm")
	before := []byte("config queue 'eth1'\n\toption enabled '0'\n")
	after := []byte("config queue 'eth1'\n\toption enabled '1'\n")
	if err := os.WriteFile(cfgPath, before, 0o600); err != nil {
		t.Fatal(err)
	}

	ms := newMockMihomoServer()
	defer ms.srv.Close()
	a := ms.newTestAgent(t)

	storeDir := filepath.Join(dir, "journal")
	var restoreCalls int
	now := 10 * time.Second
	store := &safeops.Store{
		Dir:     storeDir,
		Config:  map[string]string{"sqm": cfgPath},
		Boot:    "test-boot-1",
		Elapsed: func() time.Duration { return now },
		Restore: func(svc safeops.Service) error {
			restoreCalls++
			return nil
		},
	}

	origInstalled, origFactory := configInstalledRouter, configStoreFactory
	origAlive, origReload, origVerify := configGuardianAlive, configGuardianReload, configGuardianVerify
	origUCIRun, origUCIOut := configUCIExecRun, configUCIExecOutput
	origTimeout, origTick := configVerifyTimeout, configVerifyTick
	t.Cleanup(func() {
		configInstalledRouter = origInstalled
		configStoreFactory = origFactory
		configGuardianAlive = origAlive
		configGuardianReload = origReload
		configGuardianVerify = origVerify
		configUCIExecRun = origUCIRun
		configUCIExecOutput = origUCIOut
		configVerifyTimeout = origTimeout
		configVerifyTick = origTick
	})

	configInstalledRouter = func() bool { return true }
	configStoreFactory = func() *safeops.Store { return store }
	configGuardianAlive = func() bool { return true }
	configUCIExecOutput = func(ctx context.Context, args ...string) ([]byte, error) { return nil, nil }
	configVerifyTimeout = 80 * time.Millisecond
	configVerifyTick = 10 * time.Millisecond

	// 1. stageUCI rejects invalid config names and cross-config ops, succeeds with mock runner.
	if _, err := stageUCI(context.Background(), "system", before, [][]string{{"set", "system.a=b"}}); err == nil {
		t.Fatal("expected error for unsupported UCI config name")
	}
	if _, err := stageUCI(context.Background(), "sqm", before, [][]string{{"set", "firewall.a=b"}}); err == nil {
		t.Fatal("expected error for cross-config op")
	}
	configUCIExecRun = func(ctx context.Context, args ...string) error { return nil }
	staged, err := stageUCI(context.Background(), "sqm", before, [][]string{{"set", "sqm.eth1.enabled=1"}})
	if err != nil || string(staged) != string(before) {
		t.Fatalf("stageUCI mock failed: err=%v staged=%q", err, string(staged))
	}

	// 2. stageConfig prepare -> reload failure -> automatic rollback restores before bytes.
	configGuardianReload = func(ctx context.Context, svc safeops.Service, restore bool) error {
		return errors.New("reload failed")
	}
	configGuardianVerify = func(id string) bool { return true }
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/sqm", nil)
	svc := safeops.Service{Name: "sqm"}
	(opsBridge{a}).stageConfig(rec, req, svc, svc, before, after)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("reload failure should return 503, got %d (%s)", rec.Code, rec.Body.String())
	}
	gotBytes, _ := os.ReadFile(cfgPath)
	if string(gotBytes) != string(before) || store.HasPending() || restoreCalls != 1 {
		t.Fatalf("expected rollback to restore config: content=%q pending=%v restores=%d", string(gotBytes), store.HasPending(), restoreCalls)
	}

	// 3. stageConfig prepare -> reload OK -> verify OK -> 202 Pending -> /api/v1/recovery GET & confirm!
	configGuardianReload = func(ctx context.Context, svc safeops.Service, restore bool) error { return nil }
	rec2 := httptest.NewRecorder()
	(opsBridge{a}).stageConfig(rec2, req, svc, svc, before, after)
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("stageConfig success: want 202, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	var pendingResp struct {
		Pending safeops.Pending `json:"pending"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &pendingResp); err != nil || len(pendingResp.Pending.ID) != 32 {
		t.Fatalf("unexpected pending response: %s (%v)", rec2.Body.String(), err)
	}

	mux := http.NewServeMux()
	(opsBridge{a}).registerRecovery(mux)
	getRec := doOpsJSONReq(mux, http.MethodGet, "/api/v1/recovery", "", "192.0.2.119", "")
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"pending":true`) {
		t.Fatalf("GET /api/v1/recovery failed: %d %s", getRec.Code, getRec.Body.String())
	}
	badAct := doOpsJSONReq(mux, http.MethodPost, "/api/v1/recovery", `{"id":"`+pendingResp.Pending.ID+`","action":"noop"}`, "192.0.2.119", "")
	if badAct.Code != http.StatusBadRequest {
		t.Fatalf("invalid recovery action: want 400, got %d", badAct.Code)
	}
	confRec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/recovery", `{"id":"`+pendingResp.Pending.ID+`","action":"confirm"}`, "192.0.2.119", "")
	if confRec.Code != http.StatusOK || store.HasPending() {
		t.Fatalf("POST /api/v1/recovery confirm failed: %d %s pending=%v", confRec.Code, confRec.Body.String(), store.HasPending())
	}
	gotAfter, _ := os.ReadFile(cfgPath)
	if string(gotAfter) != string(after) {
		t.Fatalf("confirmed config not kept: %q", string(gotAfter))
	}

	// 4. Undo path rolls back a pending change cleanly.
	rec3 := httptest.NewRecorder()
	(opsBridge{a}).stageConfig(rec3, req, svc, svc, after, before)
	if rec3.Code != http.StatusAccepted {
		t.Fatalf("second stageConfig failed: %d %s", rec3.Code, rec3.Body.String())
	}
	var p3 struct {
		Pending safeops.Pending `json:"pending"`
	}
	_ = json.Unmarshal(rec3.Body.Bytes(), &p3)
	undoRec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/recovery", `{"id":"`+p3.Pending.ID+`","action":"undo"}`, "192.0.2.119", "")
	if undoRec.Code != http.StatusOK || !strings.Contains(undoRec.Body.String(), `"rolledBack":true`) || store.HasPending() {
		t.Fatalf("POST /api/v1/recovery undo failed: %d %s pending=%v", undoRec.Code, undoRec.Body.String(), store.HasPending())
	}
}

func TestRoutesOpsProxyModeSelectAndAudit(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	a := ms.newTestAgent(t)
	mux := http.NewServeMux()
	(proxyRoutes{a}).register(mux)

	const client = "192.0.2.119"

	// Invalid mode values are rejected before confirmation check.
	for _, body := range []string{`{bad`, `{"mode":""}`, `{"mode":"turbo"}`} {
		if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/mode", body, client, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("mode %s: want 400, got %d (%s)", body, rec.Code, rec.Body.String())
		}
	}
	// Valid mode without confirm returns 428.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/mode", `{"mode":"global"}`, client, ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed mode switch: want 428, got %d", rec.Code)
	}
	// Confirmed mode switch succeeds and logs audit.
	tok := issueOpsConfirm(t, a, "proxy-mode", "global", client)
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/mode", `{"mode":"global"}`, client, tok); rec.Code != http.StatusOK {
		t.Fatalf("confirmed mode switch: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Group select rejects missing fields and succeeds on valid group/node.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/select", `{"group":"","name":"x"}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty group select: want 400, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/select", `{"group":"Core","name":"🇺🇸 US2"}`, client, ""); rec.Code != http.StatusOK {
		t.Fatalf("valid group select: want 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Gateway-direct connection IDs are rejected with 400; empty id+all rejected with 400.
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/connections/close", `{"id":"gw:1"}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("gw connection close: want 400, got %d", rec.Code)
	}
	if rec := doOpsJSONReq(mux, http.MethodPost, "/api/v1/mihomo/connections/close", `{}`, client, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty connection close: want 400, got %d", rec.Code)
	}

	events := drainAudit(a)
	var sawMode, sawSelect bool
	for _, ev := range events {
		if strings.Contains(ev.Summary, "切换代理模式为 global") {
			sawMode = true
		}
		if strings.Contains(ev.Summary, "切换代理分组 Core -> 🇺🇸 US2") {
			sawSelect = true
		}
	}
	if !sawMode || !sawSelect {
		t.Fatalf("expected proxy mode and select audit entries, got: %+v", events)
	}
}
