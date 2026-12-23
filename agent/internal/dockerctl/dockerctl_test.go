package dockerctl

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCaddyParseAndRoutesHandler(t *testing.T) {
	src := "{\n\temail x@example.com\n}\n(cf_tls) {\n\ttls {\n\t\tdns cloudflare {env.CF_TOKEN}\n\t}\n}\nhttp://192.0.2.1 {\n\treverse_proxy 127.0.0.1:4180 {\n\t\tflush_interval -1\n\t}\n}\nhomelab.example, console.example {\n\timport cf_tls\n\treverse_proxy 127.0.0.1:4180\n}\n"
	routes, snippets := ParseCaddyfile([]byte(src))
	if len(routes) != 2 || !reflect.DeepEqual(routes[1].Hosts, []string{"homelab.example", "console.example"}) || !routes[0].Streaming || len(snippets) != 1 {
		t.Fatalf("unexpected parse: %+v %v", routes, snippets)
	}
	path := filepath.Join(t.TempDir(), "Caddyfile")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	HandleCaddyRoutes(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tools/caddy/routes?host=nas.example&upstream=127.0.0.1:5244", nil), path)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "import cf_tls") {
		t.Fatalf("unexpected snippet response: %d %s", rec.Code, rec.Body.String())
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFixedFile(link, 1<<20); err == nil {
		t.Fatal("symlink must be rejected")
	}
}

func TestHistoryObservePointsAndAudits(t *testing.T) {
	var h History
	h.SetPath(filepath.Join(t.TempDir(), "h.json"))
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := func(cpu float64, rx uint64) map[string]StatSample {
		return map[string]StatSample{
			"a": {Name: "demo", Sampled: true, CPUPct: cpu, MemMB: 100, HasNet: true, NetRx: rx, NetTx: rx / 2},
		}
	}
	if h.Observe(t0, s(10, 1000)) != nil {
		t.Fatal("should not save within open bucket")
	}
	if h.Observe(t0.Add(time.Minute), s(30, 5000)) != nil {
		t.Fatal("should not save within open bucket")
	}
	if save := h.Observe(t0.Add(HistBucket), s(0, 100)); save == nil {
		t.Fatal("expected save payload when bucket rotates")
	}
	pts := h.Points("demo")
	if len(pts) != 2 || pts[0].CPU != 20 || pts[0].Rx == nil || *pts[0].Rx != 4000 || pts[1].Rx != nil {
		t.Fatalf("unexpected points: %+v", pts)
	}

	var audits []string
	rec := func(cat, lvl, sum string, _ map[string]string) { audits = append(audits, lvl+":"+sum) }
	h.AuditContainerChanges(t0, map[string]StatSample{"a": {Name: "go2rtc"}, "b": {Name: "demo"}}, rec)
	h.NoteAction("demo")
	h.AuditContainerChanges(t0.Add(time.Second), map[string]StatSample{}, rec)
	h.AuditContainerHealth([]model.DockerTelemetry{{Name: "caddy-tls", Uptime: "Up 2h (unhealthy)"}}, rec)
	if len(audits) != 2 || !strings.HasPrefix(audits[0], "critical:") || !strings.HasPrefix(audits[1], "warn:") {
		t.Fatalf("unexpected audits: %v", audits)
	}
}

func TestInspectGuardAndMuxHelpers(t *testing.T) {
	if code, _ := ActionGuard(nil, "caddy-tls", "stop", nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 for locked container, got %d", code)
	}
	if code, _ := ActionGuard(nil, "go2rtc", "restart", func(*http.Request, string, string) bool { return false }); code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for guarded container, got %d", code)
	}
	keys := EnvKeys([]string{"SECRET_TOKEN=abc", "PATH=/bin", "SECRET_TOKEN=dup"})
	if !reflect.DeepEqual(keys, []string{"PATH", "SECRET_TOKEN"}) {
		t.Fatalf("unexpected env keys: %v", keys)
	}

	var framed bytes.Buffer
	msg := "hello\nworld\n"
	var hdr [8]byte
	hdr[0] = 1
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(msg)))
	framed.Write(hdr[:])
	framed.WriteString(msg)
	if lines := StripMuxHeaders(framed.Bytes()); !reflect.DeepEqual(lines, []string{"hello", "world"}) {
		t.Fatalf("unexpected stripped lines: %v", lines)
	}
	br := bufio.NewReader(&Demux{R: bytes.NewReader(framed.Bytes()), Tty: false})
	line, trunc, err := ReadCappedLine(br, 4)
	if err != nil || !trunc || line != "hell" {
		t.Fatalf("unexpected capped line: %q trunc=%v err=%v", line, trunc, err)
	}

	id64 := strings.Repeat("a", 64)
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"Id":"` + id64 + `","Name":"/demo","Config":{"Env":["FOO=bar"]},"HostConfig":{"RestartPolicy":{"Name":"always"}}}`)),
			}, nil
		}),
	}
	rec := httptest.NewRecorder()
	HandleInspect(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tools/docker/inspect?id="+id64[:12], nil), client)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "bar") || !strings.Contains(rec.Body.String(), `"FOO"`) {
		t.Fatalf("unexpected inspect response: %d %s", rec.Code, rec.Body.String())
	}
}
