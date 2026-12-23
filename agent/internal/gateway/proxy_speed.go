package gateway

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

const (
	ProxyBenchUA         = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	ProxyDownDuration    = 9500 * time.Millisecond
	ProxyDownWarmup      = 1800 * time.Millisecond
	ProxyUpDuration      = 7000 * time.Millisecond
	ProxyUpWarmup        = 2000 * time.Millisecond
	proxyUpChunkSize     = 512 * 1024
	proxyConnReadBufSize = 256 * 1024
)

var (
	// ErrProxySpeedBusy indicates the shared speed job cgroup slot is currently held.
	ErrProxySpeedBusy = errors.New("已有测速或探测正在进行中，请稍候")

	proxyMetaURL  = "https://speed.cloudflare.com/meta"
	proxyTraceURL = "https://speed.cloudflare.com/cdn-cgi/trace"
	proxyUpURL    = "https://speed.cloudflare.com/__up"
)

type BenchMirror struct {
	Name    string
	URL     string
	Referer string
}

type ProxyBenchMeta struct {
	ExitIP   string `json:"exitIp,omitempty"`
	ExitColo string `json:"colo,omitempty"`
	ExitOrg  string `json:"asOrg,omitempty"`
}

type ProxyDownResult struct {
	DownMbps     float64            `json:"downMbps"`
	PeakDownMbps float64            `json:"peakDownMbps"`
	BytesRead    int64              `json:"bytesRead"`
	UsedSource   string             `json:"usedSource,omitempty"`
	TotalBytes   int64              `json:"totalBytes,omitempty"` // received during the whole run, see TrafficMeter
	Samples      model.SpeedSamples `json:"samples,omitempty"`
	ThroughputOK bool               `json:"throughputOk"`
	Aborted      bool               `json:"aborted,omitempty"`
}

type ProxyUpResult struct {
	UpMbps     float64            `json:"upMbps"`
	TotalBytes int64              `json:"totalBytes,omitempty"` // sent during the whole run
	Samples    model.SpeedSamples `json:"samples,omitempty"`
	UpOK       bool               `json:"upOk"`
	Aborted    bool               `json:"aborted,omitempty"`
}

type ProxyRunResult struct {
	Meta ProxyBenchMeta  `json:"meta"`
	Down ProxyDownResult `json:"down"`
	Up   ProxyUpResult   `json:"up"`
}

type ProxyWorkerConfig struct {
	ProxyURL   string `json:"proxyUrl"`
	Streams    int    `json:"streams"`
	SourcePref string `json:"sourcePref"`
	SkipMeta   bool   `json:"skipMeta,omitempty"`
	SkipUpload bool   `json:"skipUpload,omitempty"`
}

type ProxyEvent struct {
	Phase   string          `json:"phase"`
	Meta    *ProxyBenchMeta `json:"meta,omitempty"`
	Ms      int64           `json:"ms,omitempty"`
	Mbps    float64         `json:"mbps,omitempty"`
	AvgMbps float64         `json:"avgMbps,omitempty"`
	Streams int             `json:"streams,omitempty"`
	Result  *ProxyRunResult `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type RunProxyDeps struct {
	InstalledRouter bool
	Executable      func() (string, error)
	PrepareJob      func(cmd *exec.Cmd, class string, installed bool) (func(), error)
	WorkerArgs      []string
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func NewProxyBenchClient(proxyURL *url.URL, meter *TrafficMeter) (*http.Transport, *http.Client) {
	dial := meter.wrap((&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext)
	// Disable HTTP/2 multiplexing so every goroutine opens its own TCP tunnel through the proxy.
	// Buffer reads beneath TLS so bulk reads coalesce kernel syscalls across multiple 16 KB TLS records.
	tr := &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dial(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &bufferedConn{Conn: conn, r: bufio.NewReaderSize(conn, proxyConnReadBufSize)}, nil
		},
		MaxIdleConnsPerHost: 16,
		MaxConnsPerHost:     16,
		ForceAttemptHTTP2:   false,
		DisableCompression:  true,
		TLSNextProto:        make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
		WriteBufferSize:     256 * 1024,
	}
	return tr, &http.Client{Timeout: 15 * time.Second, Transport: tr}
}

func OrderedBenchMirrors(sourcePref string) []BenchMirror {
	all := map[string]BenchMirror{
		"cloudflare": {Name: "cloudflare", URL: "https://speed.cloudflare.com/__down?bytes=250000000", Referer: "https://speed.cloudflare.com/"},
		"vultr":      {Name: "vultr", URL: "https://lax-ca-us-ping.vultr.com/vultr.com.100MB.bin"},
		"cachefly":   {Name: "cachefly", URL: "https://cachefly.cachefly.net/200mb.test"},
	}
	switch strings.ToLower(strings.TrimSpace(sourcePref)) {
	case "cloudflare":
		return []BenchMirror{all["cloudflare"], all["vultr"], all["cachefly"]}
	case "cachefly":
		return []BenchMirror{all["cachefly"], all["vultr"], all["cloudflare"]}
	default:
		return []BenchMirror{all["vultr"], all["cachefly"], all["cloudflare"]}
	}
}

func parseCloudflareColo(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var str string
	if err := json.Unmarshal(trimmed, &str); err == nil {
		return strings.TrimSpace(str)
	}
	var obj struct {
		IATA string `json:"iata"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if v := strings.TrimSpace(obj.IATA); v != "" {
			return v
		}
		return strings.TrimSpace(obj.Code)
	}
	return ""
}

func probeCloudflareTrace(ctx context.Context, client *http.Client) (ip, colo string) {
	traceCtx, cancel := context.WithTimeout(ctx, 2000*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(traceCtx, http.MethodGet, proxyTraceURL, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", ProxyBenchUA)
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("proxy-speed: /cdn-cgi/trace fallback failed: %v", err)
		return "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("proxy-speed: /cdn-cgi/trace fallback status=%d", resp.StatusCode)
		return "", ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
	if err != nil {
		log.Printf("proxy-speed: /cdn-cgi/trace read failed: %v", err)
		return "", ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ip":
			ip = strings.TrimSpace(v)
		case "colo":
			colo = strings.TrimSpace(v)
		}
	}
	return ip, colo
}

func ProbeProxyBenchMeta(ctx context.Context, client *http.Client) ProxyBenchMeta {
	var meta ProxyBenchMeta
	metaCtx, cancel := context.WithTimeout(ctx, 2800*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(metaCtx, http.MethodGet, proxyMetaURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", ProxyBenchUA)
		req.Header.Set("Referer", "https://speed.cloudflare.com/")
		resp, doErr := client.Do(req)
		if doErr != nil {
			log.Printf("proxy-speed: /meta request failed: %v", doErr)
		} else {
			rawMeta, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				log.Printf("proxy-speed: /meta status=%d", resp.StatusCode)
			} else if readErr != nil {
				log.Printf("proxy-speed: /meta read failed: %v", readErr)
			} else {
				var pr struct {
					ClientIP       string          `json:"clientIp"`
					Colo           json.RawMessage `json:"colo"`
					ASOrganization string          `json:"asOrganization"`
				}
				if uerr := json.Unmarshal(rawMeta, &pr); uerr != nil {
					log.Printf("proxy-speed: /meta decode failed: %v", uerr)
				} else {
					meta.ExitIP = strings.TrimSpace(pr.ClientIP)
					meta.ExitColo = parseCloudflareColo(pr.Colo)
					meta.ExitOrg = strings.TrimSpace(pr.ASOrganization)
				}
			}
		}
	}
	if ctx.Err() == nil && (meta.ExitIP == "" || meta.ExitColo == "") {
		ip, colo := probeCloudflareTrace(ctx, client)
		if meta.ExitIP == "" {
			meta.ExitIP = ip
		}
		if meta.ExitColo == "" {
			meta.ExitColo = colo
		}
	}
	return meta
}

func ProxySpeedSampler(start time.Time, emit func(model.SpeedSample)) func(time.Time, int64, bool) {
	last := start
	var previous int64
	return func(now time.Time, total int64, final bool) {
		elapsed := now.Sub(last)
		if total < previous || elapsed < time.Millisecond || (!final && elapsed < 180*time.Millisecond) {
			return
		}
		if final && elapsed < 25*time.Millisecond && total == previous {
			return
		}
		mbps := sysx.Round1(float64(total-previous) * 8 / 1e6 / elapsed.Seconds())
		emit(model.SpeedSample{Ms: now.Sub(start).Milliseconds(), Mbps: mbps})
		last, previous = now, total
	}
}

type speedSlice struct {
	dt   float64
	mbps float64
}

// ProxyTrimmedDownloadMbps computes an Ookla-style duration-weighted trimmed mean
// over download samples: dropping the slowest 30% of test duration (TCP slow-start
// ramp-up and brief dips) and the fastest 10% (buffer-drain bursts), then averaging
// the remaining middle 60%. Returns applied=false when the sample span is too short
// to trim meaningfully (caller should fall back to raw byte average).
func ProxyTrimmedDownloadMbps(samples model.SpeedSamples) (mbps float64, applied bool) {
	if len(samples) < 10 {
		return 0, false
	}
	valid := make([]speedSlice, 0, len(samples))
	var prevMs int64
	var totalMs float64
	for _, p := range samples {
		if p.Ms <= prevMs {
			continue
		}
		dt := float64(p.Ms - prevMs)
		prevMs = p.Ms
		if math.IsNaN(p.Mbps) || math.IsInf(p.Mbps, 0) || p.Mbps < 0 {
			continue
		}
		valid = append(valid, speedSlice{dt: dt, mbps: p.Mbps})
		totalMs += dt
	}
	if len(valid) < 10 || totalMs < 2000 {
		return 0, false
	}
	slices.SortFunc(valid, func(a, b speedSlice) int {
		return cmp.Compare(a.mbps, b.mbps)
	})
	lowCut := totalMs * 0.30
	highCut := totalMs * 0.90
	var pos, weightedSum, usedMs float64
	for _, s := range valid {
		start := pos
		end := pos + s.dt
		pos = end
		ov := min(end, highCut) - max(start, lowCut)
		if ov > 0 {
			weightedSum += ov * s.mbps
			usedMs += ov
		}
	}
	if usedMs <= 0 {
		return 0, false
	}
	return sysx.Round1(weightedSum / usedMs), true
}

func openBenchMirror(ctx context.Context, client *http.Client, mirrors []BenchMirror) (*http.Response, string) {
	var lastReason string
	for _, m := range mirrors {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", ProxyBenchUA)
		if m.Referer != "" {
			req.Header.Set("Referer", m.Referer)
		}
		rTry, err := client.Do(req)
		if err == nil && rTry.StatusCode == http.StatusOK {
			return rTry, m.Name
		}
		if err != nil {
			lastReason = fmt.Sprintf("%s: request failed", m.Name)
		} else {
			lastReason = fmt.Sprintf("%s: status=%d", m.Name, rTry.StatusCode)
		}
		if rTry != nil {
			_ = rTry.Body.Close()
		}
	}
	if ctx.Err() == nil && lastReason != "" {
		log.Printf("proxy-speed: all download mirrors failed (last=%s)", lastReason)
	}
	return nil, ""
}

func RunProxyDownloadBench(ctx context.Context, client *http.Client, streams int, sourcePref string, emit func(ProxyEvent)) ProxyDownResult {
	streams = min(max(streams, 1), 8)
	mirrors := OrderedBenchMirrors(sourcePref)
	benchCtx, cancel := context.WithTimeout(ctx, ProxyDownDuration)
	defer cancel()
	startAll := time.Now()

	var (
		totalBytes atomic.Int64
		okStreams  atomic.Int32
		srcMu      sync.Mutex
		usedSource string
		wg         sync.WaitGroup
	)
	for range streams {
		wg.Add(1)
		go func() {
			defer sysx.RecoverTask("proxy_speed_down")
			defer wg.Done()
			buf := make([]byte, 64*1024)
			for benchCtx.Err() == nil {
				resp, picked := openBenchMirror(benchCtx, client, mirrors)
				if resp == nil {
					return
				}
				okStreams.Add(1)
				if picked != "" {
					srcMu.Lock()
					if usedSource == "" {
						usedSource = picked
					}
					srcMu.Unlock()
				}
				for {
					n, rerr := resp.Body.Read(buf)
					if n > 0 {
						totalBytes.Add(int64(n))
					}
					if rerr != nil {
						break
					}
				}
				_ = resp.Body.Close()
			}
		}()
	}

	doneBench := make(chan struct{})
	go func() {
		defer sysx.RecoverTask("proxy_speed_down_wait")
		wg.Wait()
		close(doneBench)
	}()

	var (
		res          ProxyDownResult
		sampleBytes  int64
		warmed       bool
		measureStart time.Time
		warmupBytes  int64
	)
	recordDownload := ProxySpeedSampler(startAll, func(point model.SpeedSample) {
		if point.Mbps > res.PeakDownMbps {
			res.PeakDownMbps = point.Mbps
		}
		ms := max(float64(point.Ms), 100.0)
		avgMbps := sysx.Round1(float64(sampleBytes) * 8 / 1000 / ms)
		res.Samples = append(res.Samples, point)
		if emit != nil {
			emit(ProxyEvent{Phase: "down", Ms: point.Ms, Mbps: point.Mbps, AvgMbps: avgMbps, Streams: streams})
		}
	})
	ticker := time.NewTicker(220 * time.Millisecond)
	defer ticker.Stop()
	warmupTimer := time.NewTimer(ProxyDownWarmup)
	defer warmupTimer.Stop()

loop:
	for {
		select {
		case <-ctx.Done():
			cancel()
			<-doneBench
			res.Aborted = true
			return res
		case <-warmupTimer.C:
			if !warmed {
				warmed = true
				measureStart = time.Now()
				warmupBytes = totalBytes.Load()
			}
		case <-doneBench:
			now := time.Now()
			sampleBytes = totalBytes.Load()
			recordDownload(now, sampleBytes, true)
			break loop
		case <-ticker.C:
			now := time.Now()
			sampleBytes = totalBytes.Load()
			recordDownload(now, sampleBytes, false)
		}
	}

	finalBytes := totalBytes.Load()
	finished := time.Now()
	res.BytesRead = finalBytes
	srcMu.Lock()
	res.UsedSource = usedSource
	srcMu.Unlock()
	if okStreams.Load() > 0 && finalBytes > 0 {
		if trimmed, applied := ProxyTrimmedDownloadMbps(res.Samples); applied {
			res.DownMbps = trimmed
			res.ThroughputOK = res.DownMbps > 0
		} else {
			if warmed && finalBytes > warmupBytes {
				if dur := finished.Sub(measureStart).Seconds(); dur > 0.2 {
					res.DownMbps = sysx.Round1(float64(finalBytes-warmupBytes) * 8.0 / 1e6 / dur)
					res.ThroughputOK = res.DownMbps > 0
				}
			}
			if !res.ThroughputOK {
				if dur := finished.Sub(startAll).Seconds(); dur > 0.2 {
					res.DownMbps = sysx.Round1(float64(finalBytes) * 8.0 / 1e6 / dur)
					res.ThroughputOK = res.DownMbps > 0
				}
			}
		}
	}
	return res
}

func sendConfirmedUploadChunk(ctx context.Context, client *http.Client, payload []byte) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, proxyUpURL, bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.ContentLength = int64(len(payload))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("User-Agent", ProxyBenchUA)
	req.Header.Set("Referer", "https://speed.cloudflare.com/")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("proxy-speed: upload chunk request failed")
		}
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if ctx.Err() == nil {
			log.Printf("proxy-speed: upload chunk status=%d", resp.StatusCode)
		}
		return false
	}
	return true
}

func RunProxyUploadBench(ctx context.Context, client *http.Client, streams int, emit func(ProxyEvent)) ProxyUpResult {
	ulCtx, cancel := context.WithTimeout(ctx, ProxyUpDuration)
	defer cancel()
	ulStart := time.Now()

	payload := make([]byte, proxyUpChunkSize)
	_, _ = rand.Read(payload)

	ulStreams := min(max(streams, 1), 6)
	var (
		confirmedBytes atomic.Int64
		okChunks       atomic.Int32
		wg             sync.WaitGroup
	)
	for range ulStreams {
		wg.Add(1)
		go func() {
			defer sysx.RecoverTask("proxy_speed_up")
			defer wg.Done()
			for ulCtx.Err() == nil {
				if !sendConfirmedUploadChunk(ulCtx, client, payload) {
					return
				}
				confirmedBytes.Add(int64(len(payload)))
				okChunks.Add(1)
			}
		}()
	}

	ulDone := make(chan struct{})
	go func() {
		defer sysx.RecoverTask("proxy_speed_up_wait")
		wg.Wait()
		close(ulDone)
	}()

	var (
		res          ProxyUpResult
		warmed       bool
		measureStart time.Time
		warmupBytes  int64
	)
	recordUpload := ProxySpeedSampler(ulStart, func(point model.SpeedSample) {
		res.Samples = append(res.Samples, point)
		if emit != nil {
			emit(ProxyEvent{Phase: "up", Ms: point.Ms, Mbps: point.Mbps})
		}
	})
	ulTicker := time.NewTicker(220 * time.Millisecond)
	defer ulTicker.Stop()
	warmupTimer := time.NewTimer(ProxyUpWarmup)
	defer warmupTimer.Stop()

ulLoop:
	for {
		select {
		case <-ctx.Done():
			cancel()
			<-ulDone
			res.Aborted = true
			return res
		case <-warmupTimer.C:
			if !warmed {
				warmed = true
				measureStart = time.Now()
				warmupBytes = confirmedBytes.Load()
			}
		case <-ulDone:
			break ulLoop
		case <-ulTicker.C:
			recordUpload(time.Now(), confirmedBytes.Load(), false)
		}
	}

	finalBytes := confirmedBytes.Load()
	finished := time.Now()
	recordUpload(finished, finalBytes, true)
	if okChunks.Load() > 0 {
		if warmed && finalBytes > warmupBytes {
			if dur := finished.Sub(measureStart).Seconds(); dur > 0.2 {
				res.UpMbps = sysx.Round1(float64(finalBytes-warmupBytes) * 8.0 / 1e6 / dur)
				res.UpOK = res.UpMbps > 0
			}
		}
		if !res.UpOK && finalBytes > 0 {
			if dur := finished.Sub(ulStart).Seconds(); dur > 0.2 {
				res.UpMbps = sysx.Round1(float64(finalBytes) * 8.0 / 1e6 / dur)
				res.UpOK = res.UpMbps > 0
			}
		}
	}
	return res
}

func RunProxyBench(ctx context.Context, client *http.Client, cfg ProxyWorkerConfig, emit func(ProxyEvent)) ProxyRunResult {
	var res ProxyRunResult
	if !cfg.SkipMeta {
		res.Meta = ProbeProxyBenchMeta(ctx, client)
		if (res.Meta.ExitIP != "" || res.Meta.ExitColo != "") && emit != nil {
			m := res.Meta
			emit(ProxyEvent{Phase: "meta", Meta: &m, Streams: cfg.Streams})
		}
	}
	if ctx.Err() != nil {
		res.Down.Aborted = true
		return res
	}
	res.Down = RunProxyDownloadBench(ctx, client, cfg.Streams, cfg.SourcePref, emit)
	if res.Down.Aborted || ctx.Err() != nil {
		return res
	}
	if !cfg.SkipUpload && res.Down.ThroughputOK {
		res.Up = RunProxyUploadBench(ctx, client, cfg.Streams, emit)
	}
	return res
}

// RunProxyWorker executes a proxy speedtest inside a bounded child process.
// Proxy URL and credentials are read from stdin so they never appear in argv.
func RunProxyWorker() error {
	runtime.GOMAXPROCS(1)
	watchdog := time.AfterFunc(35*time.Second, func() { os.Exit(1) })
	defer watchdog.Stop()

	rawCfg, err := io.ReadAll(io.LimitReader(os.Stdin, 16*1024))
	if err != nil {
		log.Printf("proxy-worker: read config failed: %v", err)
		return fmt.Errorf("read proxy worker config: %w", err)
	}
	var cfg ProxyWorkerConfig
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		log.Printf("proxy-worker: decode config failed: %v", err)
		return fmt.Errorf("decode proxy worker config: %w", err)
	}
	proxyURL, err := url.Parse(strings.TrimSpace(cfg.ProxyURL))
	if err != nil || proxyURL.Scheme == "" || proxyURL.Host == "" {
		log.Printf("proxy-worker: invalid proxy url")
		return errors.New("invalid proxy url")
	}
	if cfg.Streams <= 0 {
		cfg.Streams = 6
	}
	cfg.Streams = min(max(cfg.Streams, 1), 8)

	meter := &TrafficMeter{}
	tr, client := NewProxyBenchClient(proxyURL, meter)
	defer tr.CloseIdleConnections()

	var outMu sync.Mutex
	enc := json.NewEncoder(os.Stdout)
	emit := func(ev ProxyEvent) {
		outMu.Lock()
		defer outMu.Unlock()
		_ = enc.Encode(ev)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := RunProxyBench(ctx, client, cfg, emit)
	res.Down.TotalBytes, res.Up.TotalBytes = meter.Received(), meter.Sent()
	emit(ProxyEvent{Phase: "done", Result: &res})
	return nil
}

func ReadProxyEvents(pipe io.Reader, progress func(ProxyEvent)) (*ProxyRunResult, error) {
	decoder := json.NewDecoder(pipe)
	var result *ProxyRunResult
	for {
		var event ProxyEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		switch event.Phase {
		case "meta", "down", "up":
			if progress != nil {
				progress(event)
			}
		case "done":
			result = event.Result
		case "error":
			return nil, errors.New(event.Error)
		}
	}
}

func RunProxy(parent context.Context, deps RunProxyDeps, cfg ProxyWorkerConfig, progress func(ProxyEvent)) (ProxyRunResult, error) {
	if err := parent.Err(); err != nil {
		return ProxyRunResult{Down: ProxyDownResult{Aborted: true}}, err
	}
	cfgRaw, err := json.Marshal(cfg)
	if err != nil {
		return ProxyRunResult{}, err
	}
	execFn := deps.Executable
	if execFn == nil {
		execFn = os.Executable
	}
	executable, err := execFn()
	if err != nil {
		return ProxyRunResult{}, err
	}
	prepFn := deps.PrepareJob
	if prepFn == nil {
		prepFn = sysx.PrepareJob
	}
	ctx, cancel := context.WithTimeout(parent, 36*time.Second)
	defer cancel()

	// Pdeathsig is tied to the thread that calls fork on Linux.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	args := deps.WorkerArgs
	if len(args) == 0 {
		args = []string{"--proxy-worker"}
	}
	cmd := sysx.Command(ctx, executable, args...)
	ProtectWANWorker(cmd)
	release, err := prepFn(cmd, "speed", deps.InstalledRouter)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "busy") || strings.Contains(msg, "occupied") {
			return ProxyRunResult{}, ErrProxySpeedBusy
		}
		return ProxyRunResult{}, err
	}
	defer release()

	cmd.Stdin = bytes.NewReader(cfgRaw)
	stderrBuf := &cappedBuffer{max: 4096}
	cmd.Stderr = stderrBuf
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return ProxyRunResult{}, err
	}
	if err := cmd.Start(); err != nil {
		return ProxyRunResult{}, err
	}
	result, readErr := ReadProxyEvents(pipe, progress)
	if readErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if parent.Err() != nil {
		return ProxyRunResult{Down: ProxyDownResult{Aborted: true}}, parent.Err()
	}
	if msg := strings.TrimSpace(stderrBuf.buf.String()); msg != "" {
		log.Printf("proxy-speed worker stderr: %s", msg)
	}
	if readErr != nil {
		return ProxyRunResult{}, readErr
	}
	if waitErr != nil {
		return ProxyRunResult{}, waitErr
	}
	if result == nil {
		return ProxyRunResult{}, errors.New("代理测速未返回结果")
	}
	if result.Down.Aborted || result.Up.Aborted {
		return ProxyRunResult{}, errors.New("代理测速超时")
	}
	return *result, nil
}
