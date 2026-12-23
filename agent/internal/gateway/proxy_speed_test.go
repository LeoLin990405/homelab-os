package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/model"
)

type proxyRoundTripFunc func(*http.Request) (*http.Response, error)

func (f proxyRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeProxyBenchMetaFormatsAndTraceFallback(t *testing.T) {
	// 1. Legacy string colo
	clientStr := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"clientIp":"203.0.113.10","colo":"SJC","asOrganization":"LabISP"}`)),
			Header:     make(http.Header),
		}, nil
	})}
	m1 := ProbeProxyBenchMeta(context.Background(), clientStr)
	if m1.ExitIP != "203.0.113.10" || m1.ExitColo != "SJC" || m1.ExitOrg != "LabISP" {
		t.Fatalf("legacy string colo: got %+v", m1)
	}

	// 2. New Cloudflare object colo with iata
	clientObj := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/meta") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"clientIp":"203.0.113.11","colo":{"iata":"LAX","city":"Los Angeles"},"asOrganization":"DMIT"}`)),
				Header:     make(http.Header),
			}, nil
		}
		t.Fatalf("unexpected fallback call when /meta succeeded: %s", r.URL.String())
		return nil, nil
	})}
	m2 := ProbeProxyBenchMeta(context.Background(), clientObj)
	if m2.ExitIP != "203.0.113.11" || m2.ExitColo != "LAX" || m2.ExitOrg != "DMIT" {
		t.Fatalf("object colo: got %+v", m2)
	}

	// 3. /meta fails -> /cdn-cgi/trace fallback populates ip & colo
	var traceCalled atomic.Bool
	clientFallback := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/meta") {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Body:       io.NopCloser(strings.NewReader("forbidden")),
				Header:     make(http.Header),
			}, nil
		}
		if strings.HasSuffix(r.URL.Path, "/cdn-cgi/trace") {
			traceCalled.Store(true)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("fl=29f1\nip=203.0.113.12\ncolo=NRT\n")),
				Header:     make(http.Header),
			}, nil
		}
		return nil, errors.New("unexpected url")
	})}
	m3 := ProbeProxyBenchMeta(context.Background(), clientFallback)
	if !traceCalled.Load() || m3.ExitIP != "203.0.113.12" || m3.ExitColo != "NRT" {
		t.Fatalf("trace fallback: called=%v got=%+v", traceCalled.Load(), m3)
	}
}

func TestRunProxyUploadBenchUnconfirmedNotCounted(t *testing.T) {
	// Server reads the full upload body (simulating local buffer drain) then rejects with 503.
	var bodyRead atomic.Int64
	rejectClient := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		n, _ := io.Copy(io.Discard, r.Body)
		bodyRead.Add(n)
		_ = r.Body.Close()
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Body:       io.NopCloser(strings.NewReader("unavailable")),
			Header:     make(http.Header),
		}, nil
	})}
	res := RunProxyUploadBench(context.Background(), rejectClient, 2, nil)
	if bodyRead.Load() == 0 {
		t.Fatal("expected upload payload to be written to transport")
	}
	if res.UpOK || res.UpMbps != 0 {
		t.Fatalf("unconfirmed 503 upload must not be counted: got %+v", res)
	}

	// Canceled context before server responds must also not count bytes.
	ctx, cancel := context.WithCancel(context.Background())
	cancelClient := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		cancel()
		return nil, context.Canceled
	})}
	resCancel := RunProxyUploadBench(ctx, cancelClient, 1, nil)
	if !resCancel.Aborted || resCancel.UpOK || resCancel.UpMbps != 0 {
		t.Fatalf("canceled upload must abort with zero Mbps: got %+v", resCancel)
	}
}

func TestRunProxyUploadBenchConfirmed200CountsBytes(t *testing.T) {
	var hits atomic.Int32
	okClient := &http.Client{Transport: proxyRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		n, _ := io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
		if n != proxyUpChunkSize {
			t.Errorf("upload chunk size = %d, want %d", n, proxyUpChunkSize)
		}
		if hits.Add(1) > 2 {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		time.Sleep(130 * time.Millisecond)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
	})}
	var events int
	res := RunProxyUploadBench(context.Background(), okClient, 1, func(ev ProxyEvent) {
		if ev.Phase == "up" {
			events++
		}
	})
	if !res.UpOK || res.UpMbps <= 0 || res.Aborted || events == 0 {
		t.Fatalf("confirmed upload failed: %+v events=%d", res, events)
	}
}

func TestBufferedConnReadsThrough(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	bc := &bufferedConn{Conn: c2, r: bufio.NewReaderSize(c2, 1024)}
	want := "hello-buffered-conn"
	go func() {
		_, _ = c1.Write([]byte(want))
		_ = c1.Close()
	}()
	got, err := io.ReadAll(bc)
	if err != nil || string(got) != want {
		t.Fatalf("bufferedConn read = %q err=%v, want %q", string(got), err, want)
	}
}

// Helper subprocess invoked by TestRunProxySubprocessLifecycleAndSecrets.
func TestProxyWorkerHelper(t *testing.T) {
	mode := os.Getenv("HL_PROXY_HELPER_MODE")
	if mode == "" {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 16*1024))
	if err != nil {
		os.Exit(2)
	}
	var cfg ProxyWorkerConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		os.Exit(3)
	}
	switch mode {
	case "ok":
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(ProxyEvent{Phase: "meta", Meta: &ProxyBenchMeta{ExitIP: "203.0.113.55", ExitColo: "LAX", ExitOrg: "TestOrg"}, Streams: cfg.Streams})
		_ = enc.Encode(ProxyEvent{Phase: "down", Ms: 250, Mbps: 950.5, AvgMbps: 950.5, Streams: cfg.Streams})
		_ = enc.Encode(ProxyEvent{Phase: "up", Ms: 250, Mbps: 42.1})
		_ = enc.Encode(ProxyEvent{Phase: "done", Result: &ProxyRunResult{
			Meta: ProxyBenchMeta{ExitIP: "203.0.113.55", ExitColo: "LAX", ExitOrg: "TestOrg"},
			Down: ProxyDownResult{DownMbps: 1050.2, PeakDownMbps: 1120.0, BytesRead: 123456, UsedSource: "cloudflare", ThroughputOK: true},
			Up:   ProxyUpResult{UpMbps: 42.1, UpOK: true},
		}})
		os.Exit(0)
	case "hang":
		// Emit one event then sleep until killed by parent cancel.
		_ = json.NewEncoder(os.Stdout).Encode(ProxyEvent{Phase: "down", Ms: 200, Mbps: 100})
		time.Sleep(15 * time.Second)
		os.Exit(4)
	case "stderr_ok":
		fmt.Fprintln(os.Stderr, "proxy-speed: /meta status=403")
		_ = json.NewEncoder(os.Stdout).Encode(ProxyEvent{Phase: "done", Result: &ProxyRunResult{
			Down: ProxyDownResult{DownMbps: 888.8, BytesRead: 1024, UsedSource: "cloudflare", ThroughputOK: true},
		}})
		os.Exit(0)
	case "self_abort":
		_ = json.NewEncoder(os.Stdout).Encode(ProxyEvent{Phase: "done", Result: &ProxyRunResult{
			Down: ProxyDownResult{Aborted: true},
		}})
		os.Exit(0)
	}
}

func TestRunProxySubprocessLifecycleAndSecrets(t *testing.T) {
	secretCred := "super-secret-proxy-token-xyz"
	proxyStr := "http://nikki:" + secretCred + "@127.0.0.1:7890"

	// 1. Credentials never appear in argv; events and final result flow via stdin/stdout.
	t.Setenv("HL_PROXY_HELPER_MODE", "ok")
	var capturedArgs []string
	var phases []string
	res, err := RunProxy(context.Background(), RunProxyDeps{
		InstalledRouter: false,
		Executable:      func() (string, error) { return os.Args[0], nil },
		WorkerArgs:      []string{"-test.run=^TestProxyWorkerHelper$"},
		PrepareJob: func(cmd *exec.Cmd, class string, installed bool) (func(), error) {
			if class != "speed" {
				t.Fatalf("PrepareJob class = %q, want speed", class)
			}
			capturedArgs = append([]string(nil), cmd.Args...)
			return func() {}, nil
		},
	}, ProxyWorkerConfig{ProxyURL: proxyStr, Streams: 6, SourcePref: "cloudflare"}, func(ev ProxyEvent) {
		phases = append(phases, ev.Phase)
	})
	if err != nil {
		t.Fatalf("RunProxy ok failed: %v", err)
	}
	for _, arg := range capturedArgs {
		if strings.Contains(arg, secretCred) || strings.Contains(arg, "7890") {
			t.Fatalf("proxy credentials leaked into argv: %q", arg)
		}
	}
	if !res.Down.ThroughputOK || res.Down.DownMbps != 1050.2 || !res.Up.UpOK || res.Meta.ExitColo != "LAX" {
		t.Fatalf("unexpected RunProxy result: %+v", res)
	}
	if strings.Join(phases, ",") != "meta,down,up" {
		t.Fatalf("unexpected progress phases: %v", phases)
	}

	// 2. Busy job slot returns ErrProxySpeedBusy.
	_, busyErr := RunProxy(context.Background(), RunProxyDeps{
		InstalledRouter: true,
		Executable:      func() (string, error) { return os.Args[0], nil },
		WorkerArgs:      []string{"-test.run=^TestProxyWorkerHelper$"},
		PrepareJob: func(cmd *exec.Cmd, class string, installed bool) (func(), error) {
			return nil, errors.New("job busy")
		},
	}, ProxyWorkerConfig{ProxyURL: proxyStr, Streams: 6}, nil)
	if !errors.Is(busyErr, ErrProxySpeedBusy) {
		t.Fatalf("expected ErrProxySpeedBusy, got %v", busyErr)
	}

	// 3. Context cancel terminates child quickly and calls cleanup.
	t.Setenv("HL_PROXY_HELPER_MODE", "hang")
	ctx, cancel := context.WithCancel(context.Background())
	var cleaned atomic.Bool
	start := time.Now()
	cancelRes, cancelErr := RunProxy(ctx, RunProxyDeps{
		InstalledRouter: false,
		Executable:      func() (string, error) { return os.Args[0], nil },
		WorkerArgs:      []string{"-test.run=^TestProxyWorkerHelper$"},
		PrepareJob: func(cmd *exec.Cmd, class string, installed bool) (func(), error) {
			return func() { cleaned.Store(true) }, nil
		},
	}, ProxyWorkerConfig{ProxyURL: proxyStr, Streams: 6}, func(ev ProxyEvent) {
		if ev.Phase == "down" {
			cancel()
		}
	})
	if cancelErr == nil || !cancelRes.Down.Aborted {
		t.Fatalf("expected canceled abort, got res=%+v err=%v", cancelRes, cancelErr)
	}
	if !cleaned.Load() {
		t.Fatal("expected PrepareJob cleanup to run on cancel")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("canceled child took too long to exit: %v", time.Since(start))
	}

	// 4. Non-empty stderr on clean exit 0 is still logged by parent.
	t.Setenv("HL_PROXY_HELPER_MODE", "stderr_ok")
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(origOut) })
	warnRes, warnErr := RunProxy(context.Background(), RunProxyDeps{
		InstalledRouter: false,
		Executable:      func() (string, error) { return os.Args[0], nil },
		WorkerArgs:      []string{"-test.run=^TestProxyWorkerHelper$"},
		PrepareJob:      func(cmd *exec.Cmd, class string, installed bool) (func(), error) { return func() {}, nil },
	}, ProxyWorkerConfig{ProxyURL: proxyStr, Streams: 6}, nil)
	if warnErr != nil || !warnRes.Down.ThroughputOK {
		t.Fatalf("stderr_ok failed: res=%+v err=%v", warnRes, warnErr)
	}
	if !strings.Contains(logBuf.String(), "proxy-speed: /meta status=403") {
		t.Fatalf("expected stderr from exit-0 worker to be logged, got %q", logBuf.String())
	}

	// 5. Worker self-timeout (Aborted=true while parent ctx is alive) returns an error.
	t.Setenv("HL_PROXY_HELPER_MODE", "self_abort")
	_, abortErr := RunProxy(context.Background(), RunProxyDeps{
		InstalledRouter: false,
		Executable:      func() (string, error) { return os.Args[0], nil },
		WorkerArgs:      []string{"-test.run=^TestProxyWorkerHelper$"},
		PrepareJob:      func(cmd *exec.Cmd, class string, installed bool) (func(), error) { return func() {}, nil },
	}, ProxyWorkerConfig{ProxyURL: proxyStr, Streams: 6}, nil)
	if abortErr == nil {
		t.Fatal("expected worker self-abort to return an error when parent ctx is not canceled")
	}
}

func TestOrderedBenchMirrorsAndNewProxyBenchClient(t *testing.T) {
	cf := OrderedBenchMirrors("cloudflare")
	if len(cf) != 3 || cf[0].Name != "cloudflare" || !strings.Contains(cf[0].URL, "bytes=250000000") {
		t.Fatalf("cloudflare order: %+v", cf)
	}
	ca := OrderedBenchMirrors("cachefly")
	if len(ca) != 3 || ca[0].Name != "cachefly" || !strings.Contains(ca[0].URL, "200mb.test") {
		t.Fatalf("cachefly order: %+v", ca)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()
	pu, _ := url.Parse(srv.URL)
	meter := &TrafficMeter{}
	tr, client := NewProxyBenchClient(pu, meter)
	defer tr.CloseIdleConnections()
	if tr.ForceAttemptHTTP2 || !tr.DisableCompression || tr.ReadBufferSize != 0 {
		t.Fatalf("unexpected transport config: h2=%v disableComp=%v rbuf=%d", tr.ForceAttemptHTTP2, tr.DisableCompression, tr.ReadBufferSize)
	}
	if client.Timeout != 15*time.Second {
		t.Fatalf("client timeout = %v, want 15s", client.Timeout)
	}
	resp, err := client.Get("http://bench.example/ping")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if meter.Sent() <= 0 || meter.Received() <= int64(len(body)) {
		t.Fatalf("socket traffic must include headers: sent=%d received=%d body=%d", meter.Sent(), meter.Received(), len(body))
	}
}

func TestProxyTrimmedDownloadMbps(t *testing.T) {
	// 1. Short sample set (<10 or <2s) -> applied=false so caller falls back cleanly.
	if v, ok := ProxyTrimmedDownloadMbps(model.SpeedSamples{{Ms: 220, Mbps: 500}, {Ms: 440, Mbps: 900}}); ok || v != 0 {
		t.Fatalf("short samples: got (%v, %v), want (0, false)", v, ok)
	}

	// 2. Classic ramp-up (30% slow) + steady 1000 Mbps (60%) + 10% burst spikes -> exact 1000.0 Mbps.
	var steady model.SpeedSamples
	for i := 1; i <= 40; i++ {
		ms := int64(i * 250) // 10s total, 250ms per slice
		mbps := 1000.0
		switch {
		case i <= 12: // slowest 30% (0..3s)
			mbps = float64(i * 40)
		case i > 36: // fastest 10% (9..10s burst)
			mbps = 2200.0
		}
		steady = append(steady, model.SpeedSample{Ms: ms, Mbps: mbps})
	}
	if v, ok := ProxyTrimmedDownloadMbps(steady); !ok || v != 1000.0 {
		t.Fatalf("steady+ramp+burst: got (%v, %v), want (1000.0, true)", v, ok)
	}
	// Adding a tiny 35ms end-of-test flush spike (3500 Mbps) must not pull the duration-weighted average materially.
	withSliver := append(append(model.SpeedSamples(nil), steady...), model.SpeedSample{Ms: 10035, Mbps: 3500.0})
	if v, ok := ProxyTrimmedDownloadMbps(withSliver); !ok || v < 1000.0 || v > 1010.0 {
		t.Fatalf("with 35ms flush sliver: got (%v, %v), want in [1000, 1010]", v, ok)
	}

	// 3. Stalled transfer (>90% zeros after tiny initial burst) -> applied=true, mbps=0.
	var stalled model.SpeedSamples
	stalled = append(stalled, model.SpeedSample{Ms: 250, Mbps: 800})
	for i := 2; i <= 40; i++ {
		stalled = append(stalled, model.SpeedSample{Ms: int64(i * 250), Mbps: 0})
	}
	if v, ok := ProxyTrimmedDownloadMbps(stalled); !ok || v != 0 {
		t.Fatalf("stalled transfer: got (%v, %v), want (0, true)", v, ok)
	}

	// 4. Slow connection stays honest (does not inflate 750 Mbps into 1000 Mbps).
	var slow model.SpeedSamples
	for i := 1; i <= 40; i++ {
		slow = append(slow, model.SpeedSample{Ms: int64(i * 250), Mbps: 750.0})
	}
	if v, ok := ProxyTrimmedDownloadMbps(slow); !ok || v != 750.0 {
		t.Fatalf("flat 750 Mbps: got (%v, %v), want (750.0, true)", v, ok)
	}
}
