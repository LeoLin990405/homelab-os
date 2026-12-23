package dockerctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/model"
)

func makeMuxFrame(stream byte, payload string) []byte {
	var buf bytes.Buffer
	var hdr [8]byte
	hdr[0] = stream
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(payload)))
	buf.Write(hdr[:])
	buf.WriteString(payload)
	return buf.Bytes()
}

func TestReadContainersAndStripMuxHeaders(t *testing.T) {
	if got := ReadContainers(nil, nil); got != nil {
		t.Fatalf("ReadContainers(nil) = %v, want nil", got)
	}

	errClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("socket down")
		}),
	}
	if got := ReadContainers(errClient, nil); got != nil {
		t.Fatalf("ReadContainers(err) = %v, want nil", got)
	}

	badJSONClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("{bad")),
			}, nil
		}),
	}
	if got := ReadContainers(badJSONClient, nil); got != nil {
		t.Fatalf("ReadContainers(bad json) = %v, want nil", got)
	}

	payload := `[
		{
			"Id": "bbbbbbbbbbbbbbbbbbbb",
			"Names": ["/zeta-app"],
			"Image": "ghcr.example/zeta:latest",
			"State": "running",
			"Status": "Up 3 hours",
			"Labels": {"com.docker.compose.project": "media"},
			"Ports": [
				{"PublicPort": 8080, "PrivatePort": 80},
				{"PublicPort": 8080, "PrivatePort": 80},
				{"PublicPort": 0, "PrivatePort": 9090}
			],
			"HostConfig": {"NetworkMode": "bridge"},
			"Mounts": [
				{"Source": "/srv/data", "Destination": "/data", "RW": true},
				{"Source": "/srv/cfg", "Destination": "/cfg", "RW": false}
			]
		},
		{
			"Id": "shortid",
			"Names": [],
			"Image": "alpine:3.20",
			"State": "exited",
			"Status": "Exited (0) 5 minutes ago",
			"Labels": {},
			"Ports": [],
			"HostConfig": {"NetworkMode": "host"},
			"Mounts": []
		}
	]`
	okClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(payload)),
			}, nil
		}),
	}
	stats := map[string]StatSample{
		"bbbbbbbbbbbb": {CPUPct: 12.5, MemMB: 64.0, MemLimitMB: 512.0},
	}
	list := ReadContainers(okClient, stats)
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}
	// Sorted alphabetically by name: "shortid" before "zeta-app".
	if list[0].Name != "shortid" || list[0].Stack != "standalone" || list[0].Status != "stopped" {
		t.Fatalf("unexpected first container: %+v", list[0])
	}
	if list[1].Name != "zeta-app" || list[1].Stack != "media" || list[1].Status != "running" ||
		list[1].Ports != ":8080 :9090" || list[1].CPUPct != 12.5 || len(list[1].Volumes) != 2 ||
		list[1].Volumes[0] != "/srv/data:/data:rw" || list[1].Volumes[1] != "/srv/cfg:/cfg:ro" {
		t.Fatalf("unexpected second container: %+v", list[1])
	}

	// StripMuxHeaders: stderr frame + TTY fallback with blank lines.
	var mixed bytes.Buffer
	mixed.Write(makeMuxFrame(2, "err-line\n\n"))
	mixed.WriteString("plain tty line 1\n  \nplain tty line 2\r\n")
	lines := StripMuxHeaders(mixed.Bytes())
	wantLines := []string{"err-line", "plain tty line 1", "plain tty line 2"}
	if !reflect.DeepEqual(lines, wantLines) {
		t.Fatalf("StripMuxHeaders = %v, want %v", lines, wantLines)
	}
}

func TestCaddyEdgeCasesAndHandlerErrors(t *testing.T) {
	dir := t.TempDir()
	// Missing file, directory, and oversized file.
	if _, err := ReadFixedFile(filepath.Join(dir, "missing"), 1024); err == nil {
		t.Fatal("expected error for missing file")
	}
	if _, err := ReadFixedFile(dir, 1024); err == nil {
		t.Fatal("expected error for directory")
	}
	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, []byte("1234567890"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFixedFile(big, 5); err == nil {
		t.Fatal("expected error for oversized file")
	}

	// ParseCaddyfile covering comments, static, redirect, matchers, and snippets.
	caddySrc := strings.Join([]string{
		"# full-line comment",
		"(cf_tls) {",
		"\ttls internal # inline comment",
		"}",
		"static.example {",
		"\troot * /srv/www",
		"\tfile_server",
		"}",
		"old.example {",
		"\tredir https://new.example{uri} permanent",
		"}",
		"api.example {",
		"\timport cf_tls",
		"\treverse_proxy /v1/* @api * app-api:8080",
		"}",
	}, "\n")
	routes, snippets := ParseCaddyfile([]byte(caddySrc))
	if len(routes) != 3 || len(snippets) != 1 || snippets[0] != "cf_tls" {
		t.Fatalf("unexpected parse: routes=%+v snippets=%v", routes, snippets)
	}
	if routes[0].Kind != "static" || routes[1].Kind != "redirect" || routes[2].Kind != "proxy" ||
		!reflect.DeepEqual(routes[2].Upstreams, []string{"app-api:8080"}) ||
		!reflect.DeepEqual(routes[2].Imports, []string{"cf_tls"}) {
		t.Fatalf("unexpected route kinds/upstreams: %+v", routes)
	}

	// ValidCaddyUpstream checks (using only loopback, doc IP, and container names).
	validCases := []struct {
		in   string
		want bool
	}{
		{"127.0.0.1:8080", true},
		{"[::1]:8443", true},
		{"app-web:3000", true},
		{"missing-port", false},
		{"127.0.0.1:0", false},
		{"127.0.0.1:70000", false},
		{"127.0.0.1:080", false},
		{"192.0.2.1:8080", false},
		{"Bad_Container:8080", false},
	}
	for _, tc := range validCases {
		if got := ValidCaddyUpstream(tc.in); got != tc.want {
			t.Fatalf("ValidCaddyUpstream(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}

	// CaddySnippet streaming vs non-streaming.
	if s := CaddySnippet("stream.example", "app:9000", true, false); !strings.Contains(s, "flush_interval -1") || strings.Contains(s, "cf_tls") {
		t.Fatalf("unexpected streaming snippet: %q", s)
	}

	caddyPath := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(caddyPath, []byte(caddySrc), 0o600); err != nil {
		t.Fatal(err)
	}

	// Non-GET -> 405.
	rec := httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodPost, "/caddy", nil), caddyPath)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}

	// Unreadable Caddyfile -> 503.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy", nil), filepath.Join(dir, "none"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing file status = %d, want 503", rec.Code)
	}

	// List routes without query params -> 200.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy", nil), caddyPath)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "static.example") {
		t.Fatalf("list routes status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Invalid host -> 400.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy?host=bad&upstream=app:8080", nil), caddyPath)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad host status = %d, want 400", rec.Code)
	}

	// Invalid upstream -> 400.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy?host=ok.example&upstream=192.0.2.1:8080", nil), caddyPath)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad upstream status = %d, want 400", rec.Code)
	}

	// Conflict on existing host -> 409.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy?host=api.example&upstream=app:8080", nil), caddyPath)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict host status = %d, want 409", rec.Code)
	}

	// Streaming snippet generation -> 200.
	rec = httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/caddy?host=stream.example&upstream=app:8080&streaming=1", nil), caddyPath)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "flush_interval -1") {
		t.Fatalf("streaming snippet status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestHistoryLoadPersistenceHealthAndHTTP(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")

	// Pre-populate disk file with one stale point (>24h) and one fresh point.
	now := time.Now().UTC().Truncate(HistBucket)
	rxVal := int64(512)
	txVal := int64(256)
	seed := map[string]any{
		"series": map[string][]HistPoint{
			"app1": {
				{T: now.Add(-25 * time.Hour).UnixMilli(), CPU: 1, Mem: 10},
				{T: now.Add(-10 * time.Minute).UnixMilli(), CPU: 15.25, Mem: 80.5, Rx: &rxVal, Tx: &txVal},
			},
			"stale-only": {
				{T: now.Add(-30 * time.Hour).UnixMilli(), CPU: 5, Mem: 5},
			},
		},
	}
	raw, _ := json.Marshal(seed)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	var h History
	// HandleHistoryAt sets path and serves loaded points.
	rec := httptest.NewRecorder()
	h.HandleHistoryAt(rec, httptest.NewRequest(http.MethodGet, "/history?name=app1", nil), path)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"app1"`) {
		t.Fatalf("HandleHistoryAt status=%d body=%q", rec.Code, rec.Body.String())
	}
	if pts := h.Points("stale-only"); len(pts) != 0 {
		t.Fatalf("expected stale-only series pruned, got %+v", pts)
	}

	// Non-GET -> 405, bad name -> 400.
	rec = httptest.NewRecorder()
	h.HandleHistory(rec, httptest.NewRequest(http.MethodPost, "/history?name=app1", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleHistory POST status=%d, want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.HandleHistory(rec, httptest.NewRequest(http.MethodGet, "/history?name=../bad", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("HandleHistory bad name status=%d, want 400", rec.Code)
	}

	// Bad JSON on disk is ignored gracefully.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	var hBad History
	hBad.SetPath(badPath)
	if pts := hBad.Points("anything"); len(pts) != 0 {
		t.Fatalf("expected empty points for corrupt file, got %+v", pts)
	}

	// ObserveAndPersistAt across bucket boundary + async write + container start/stop/health audits.
	persistPath := filepath.Join(dir, "persist.json")
	var h2 History
	var mu sync.Mutex
	var events []string
	auditFn := func(cat, lvl, sum string, _ map[string]string) {
		mu.Lock()
		events = append(events, cat+":"+lvl+":"+sum)
		mu.Unlock()
	}
	t0 := now.Add(-2 * HistBucket)
	h2.ObserveAndPersistAt(persistPath, t0, map[string]StatSample{
		"c1": {Name: "svc-a", Sampled: true, CPUPct: 5, MemMB: 40, HasNet: false},
		"c2": {Name: "skip-unsampled", Sampled: false},
	}, auditFn)
	// Next bucket closes previous bucket and starts svc-b; jump >24h later to trigger stale series pruning too.
	h2.ObserveAndPersist(t0.Add(HistBucket), map[string]StatSample{
		"c1": {Name: "svc-a", Sampled: true, CPUPct: 10, MemMB: 50, HasNet: true, NetRx: 100, NetTx: 50},
		"c3": {Name: "svc-b", Sampled: true, CPUPct: 20, MemMB: 60, HasNet: true, NetRx: 200, NetTx: 100},
	}, auditFn)
	// Wait briefly for async persist goroutine to finish.
	deadline := time.Now().Add(2 * time.Second)
	for h2.saving.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(persistPath); err != nil {
		t.Fatalf("expected persisted history file: %v", err)
	}

	// Advance >25h so old series get pruned on rollover, with nil audit callback.
	h2.ObserveAndPersist(t0.Add(26*time.Hour), map[string]StatSample{
		"c4": {Name: "svc-c", Sampled: true, CPUPct: 1, MemMB: 10},
	}, nil)
	for h2.saving.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// Health transitions: restarting -> healthy -> removed.
	h2.AuditContainerHealth([]model.DockerTelemetry{
		{Name: "svc-a", Uptime: "Restarting (1) 2 seconds ago"},
	}, auditFn)
	h2.AuditContainerHealth([]model.DockerTelemetry{
		{Name: "svc-a", Uptime: "Up 1 minute"},
		{Name: "svc-b", Uptime: "Up 1 minute (unhealthy)"},
	}, auditFn)
	h2.AuditContainerHealth([]model.DockerTelemetry{}, auditFn)

	// NoteAction overflow (>64 entries triggers clear).
	for i := 0; i < 66; i++ {
		h2.NoteAction("c-" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))))
	}

	mu.Lock()
	gotEvents := append([]string(nil), events...)
	mu.Unlock()
	if len(gotEvents) < 3 {
		t.Fatalf("expected start + health audit events, got %v", gotEvents)
	}
}

func TestInspectGuardAuditAndErrorPaths(t *testing.T) {
	// ActionGuard: start allowed on locked, guarded allowed when confirmed, normal allowed.
	if code, _ := ActionGuard(nil, "caddy-tls", "start", nil); code != 0 {
		t.Fatalf("start on locked got %d, want 0", code)
	}
	if code, _ := ActionGuard(nil, "home-assistant", "stop", func(*http.Request, string, string) bool { return true }); code != 0 {
		t.Fatalf("confirmed guarded stop got %d, want 0", code)
	}
	if code, _ := ActionGuard(nil, "regular-app", "stop", nil); code != 0 {
		t.Fatalf("normal stop got %d, want 0", code)
	}

	// AuditAction with nil and populated callbacks, success and failure, protected vs normal.
	req := httptest.NewRequest(http.MethodPost, "/docker/action", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	var noted []string
	var summaries []string
	var levels []string
	AuditAction(req, "demo", "start", http.StatusOK, func(n string) { noted = append(noted, n) }, nil)
	AuditAction(req, "caddy-tls", "restart", http.StatusInternalServerError, func(n string) { noted = append(noted, n) }, func(_, lvl, sum string, _ map[string]string) {
		levels = append(levels, lvl)
		summaries = append(summaries, sum)
	})
	if len(noted) != 2 || len(levels) != 1 || levels[0] != "warn" || !strings.Contains(summaries[0], "失败") {
		t.Fatalf("unexpected audit action results: noted=%v levels=%v summaries=%v", noted, levels, summaries)
	}

	// EnvKeys clips long keys > 96 runes and skips blank keys.
	longKey := strings.Repeat("K", 110)
	keys := EnvKeys([]string{"=onlyval", longKey + "=secret"})
	if len(keys) != 1 || len(keys[0]) != 96 {
		t.Fatalf("unexpected clipped keys: %v", keys)
	}

	// HandleInspect non-GET -> 405.
	rec := httptest.NewRecorder()
	HandleInspect(rec, httptest.NewRequest(http.MethodPost, "/inspect", nil), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleInspect POST = %d, want 405", rec.Code)
	}

	// HandleInspect Identify fails -> 502.
	rec = httptest.NewRecorder()
	HandleInspect(rec, httptest.NewRequest(http.MethodGet, "/inspect?id=bad", nil), nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("HandleInspect bad id = %d, want 502", rec.Code)
	}

	id64 := strings.Repeat("c", 64)
	// HandleInspect metadata decode fails (Identify succeeds, RestartCount has wrong JSON type) -> 502.
	badMetaClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo","RestartCount":"oops"}`)),
			}, nil
		}),
	}
	rec = httptest.NewRecorder()
	HandleInspect(rec, httptest.NewRequest(http.MethodGet, "/inspect?id="+id64[:12], nil), badMetaClient)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("HandleInspect bad meta = %d, want 502", rec.Code)
	}

	// HandleInspect with Health status -> includes health field.
	healthyClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo","State":{"StartedAt":"2026-12-01T00:00:00Z","Health":{"Status":"healthy"}},"Config":{"Env":["A=1"]}}`)),
			}, nil
		}),
	}
	rec = httptest.NewRecorder()
	HandleInspect(rec, httptest.NewRequest(http.MethodGet, "/inspect?id="+id64[:12], nil), healthyClient)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"healthy"`) {
		t.Fatalf("HandleInspect healthy = %d %s", rec.Code, rec.Body.String())
	}
}

type nonFlushWriter struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (w *nonFlushWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}
func (w *nonFlushWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *nonFlushWriter) WriteHeader(code int)        { w.code = code }

func TestIdentifyDemuxAndHandleLogStream(t *testing.T) {
	id64 := strings.Repeat("d", 64)

	// Identify failure modes: bad id, nil client, transport error, 404, mismatched ID.
	if _, ok := Identify(context.Background(), nil, id64[:12]); ok {
		t.Fatal("nil client should fail Identify")
	}
	errClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial err")
	})}
	if _, ok := Identify(context.Background(), errClient, id64[:12]); ok {
		t.Fatal("transport error should fail Identify")
	}
	notFoundClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	if _, ok := Identify(context.Background(), notFoundClient, id64[:12]); ok {
		t.Fatal("404 should fail Identify")
	}

	// Demux: TTY passthrough, bad header, and small read buffer across one frame.
	ttyBuf := make([]byte, 16)
	n, err := (&Demux{R: strings.NewReader("tty-raw"), Tty: true}).Read(ttyBuf)
	if err != nil || string(ttyBuf[:n]) != "tty-raw" {
		t.Fatalf("Demux(Tty=true) = %q err=%v", string(ttyBuf[:n]), err)
	}
	if _, err := (&Demux{R: bytes.NewReader([]byte{9, 1, 2, 3, 0, 0, 0, 1, 'x'})}).Read(ttyBuf); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Demux bad header err = %v, want ErrUnexpectedEOF", err)
	}
	d := &Demux{R: bytes.NewReader(makeMuxFrame(1, "abcdef"))}
	small := make([]byte, 2)
	if n, err := d.Read(small); err != nil || string(small[:n]) != "ab" {
		t.Fatalf("Demux partial read = %q err=%v", string(small[:n]), err)
	}

	// ReadCappedLine across bufio.ErrBufferFull boundary.
	longLine := strings.Repeat("x", 100) + "\n"
	br := bufio.NewReaderSize(strings.NewReader(longLine), 16)
	gotLine, trunc, err := ReadCappedLine(br, 20)
	if err != nil || !trunc || len(gotLine) != 20 {
		t.Fatalf("ReadCappedLine(ErrBufferFull) = (%q, %v, %v)", gotLine, trunc, err)
	}

	// HandleLogStream validation & error paths.
	rec := httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodPost, "/logs", nil), nil, nil, 0)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /logs = %d, want 405", rec.Code)
	}

	nfw := &nonFlushWriter{}
	HandleLogStream(nfw, httptest.NewRequest(http.MethodGet, "/logs", nil), nil, nil, 0)
	if nfw.code != http.StatusInternalServerError {
		t.Fatalf("non-flusher = %d, want 500", nfw.code)
	}

	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?tail=999", nil), nil, nil, 0)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad tail = %d, want 400", rec.Code)
	}

	fullSlots := make(chan struct{}, 1)
	fullSlots <- struct{}{}
	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?tail=10", nil), nil, fullSlots, 0)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "3" {
		t.Fatalf("busy slot = %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}

	// Identify fails -> 502.
	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?id=invalid", nil), notFoundClient, nil, 0)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("bad id = %d, want 502", rec.Code)
	}

	// Logs endpoint transport error -> 502.
	logErrClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo"}`))}, nil
		}
		return nil, errors.New("log stream broken")
	})}
	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?id="+id64[:12], nil), logErrClient, make(chan struct{}, 1), 0)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("logs transport err = %d, want 502", rec.Code)
	}

	// Logs endpoint HTTP 500 -> 502.
	log500Client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo"}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusInternalServerError, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("err"))}, nil
	})}
	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?id="+id64[:12], nil), log500Client, make(chan struct{}, 1), 0)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("logs 500 = %d, want 502", rec.Code)
	}

	// Happy path SSE stream with normal + truncated lines -> emits start, line, truncated, end:closed.
	var streamPayload bytes.Buffer
	streamPayload.Write(makeMuxFrame(1, "hello from docker\n"))
	streamPayload.Write(makeMuxFrame(2, strings.Repeat("Z", LogMaxLineLen+32)+"\n"))
	happyClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/json") {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo","Config":{"Tty":false}}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(streamPayload.Bytes()))}, nil
	})}
	rec = httptest.NewRecorder()
	HandleLogStream(rec, httptest.NewRequest(http.MethodGet, "/logs?id="+id64[:12]+"&tail=5", nil), happyClient, make(chan struct{}, 1), time.Second)
	body := rec.Body.String()
	if rec.Code != http.StatusOK ||
		!strings.Contains(body, `"start":"demo"`) ||
		!strings.Contains(body, `"line":"hello from docker"`) ||
		!strings.Contains(body, `"truncated":true`) ||
		!strings.Contains(body, `"end":"closed"`) {
		t.Fatalf("unexpected SSE output: code=%d body=%s", rec.Code, body)
	}
}
