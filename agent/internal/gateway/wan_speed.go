package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/showwin/speedtest-go/speedtest"
	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

func init() {
	// v1.7.10 installs its own transport at package initialization. Only the
	// isolated speed-test worker should use it, never the gateway HTTP client.
	if _, ok := http.DefaultClient.Transport.(*speedtest.Speedtest); ok {
		http.DefaultClient.Transport = nil
	}
}

type WANEvent struct {
	Phase   string `json:"phase"`
	Message string `json:"message,omitempty"`
	model.SpeedSample
	Result *model.SpeedTestResult `json:"result,omitempty"`
}

// RunWANWorker runs the speedtest-go engine in a cancellable child process.
// Its JSON-only CLI output has no samples; interface counters include other users.
// siteJSON is the SpeedTestConfig handed over by RunWAN; the worker never reads site.json.
func RunWANWorker(siteJSON string) error {
	var site config.SpeedTestConfig
	if siteJSON != "" {
		if err := json.Unmarshal([]byte(siteJSON), &site); err != nil {
			return err
		}
	}
	// A separate lifetime bound also covers a stuck parent.
	watchdog := time.AfterFunc(65*time.Second, func() { os.Exit(1) })
	defer watchdog.Stop()
	output := json.NewEncoder(os.Stdout)
	// Shared by both attempts: a failed first server has used data too.
	meter := &TrafficMeter{}
	if site.ServerID == "" {
		return testWANServer(output, site, meter, true)
	}
	if err := testWANServer(output, site, meter, false); err == nil {
		return nil
	}
	// An entry can still be in the directory while its test server is down.
	if err := output.Encode(WANEvent{Phase: "retry", Message: "主节点响应超时，正在优选自动测速节点..."}); err != nil {
		return err
	}
	return testWANServer(output, site, meter, true)
}

func NewWANClient(connections int, meter *TrafficMeter) *speedtest.Speedtest {
	// A fresh manager per attempt isolates the counters, callbacks and handlers.
	client := &speedtest.Speedtest{Manager: speedtest.NewDataManager()}
	speedtest.WithDoer(&http.Client{Timeout: 15 * time.Second})(client)
	cfg := &speedtest.UserConfig{PingMode: speedtest.HTTP, MaxConnections: connections}
	client.NewUserConfig(cfg)
	cfg.T.DialContext = meter.wrap(cfg.T.DialContext)
	return client
}

func isCampusSpeedServer(s *speedtest.Server) bool {
	if s == nil {
		return false
	}
	text := strings.ToLower(s.Sponsor + " " + s.Name)
	for _, kw := range []string{"university", "college", "school", "campus", "edu", "大学", "学院", "校园"} {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

// Chinese carriers peer poorly with each other, so a server inside the user's own
// network is the only fair measure of the line. Elsewhere the nearest server is fine.
var cnCarriers = [][]string{
	{"china telecom", "chinanet", "ctcc", "电信"},
	{"china unicom", "cncgroup", "联通"},
	{"china mobile", "cmcc", "移动"},
}

func containsAny(text string, words []string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(words, func(w string) bool {
		w = strings.ToLower(strings.TrimSpace(w))
		return w != "" && strings.Contains(text, w)
	})
}

// SelectFallbackWANServers narrows the public list when the preferred server is not
// usable: own carrier in a preferred region, own carrier, any major carrier for a
// Chinese line, then everything except rate-limited campus servers.
func SelectFallbackWANServers(servers speedtest.Servers, site config.SpeedTestConfig, isp string) speedtest.Servers {
	var own []string
	for _, words := range cnCarriers {
		if containsAny(isp, words) {
			own = words
		}
	}
	var tiers [5]speedtest.Servers
	for _, s := range servers {
		if s == nil || (s.ID == site.ServerID && site.ServerID != "") {
			continue
		}
		tiers[4] = append(tiers[4], s)
		if isCampusSpeedServer(s) {
			continue
		}
		tiers[3] = append(tiers[3], s)
		text := s.Sponsor + " " + s.Name
		if own == nil {
			continue
		}
		if slices.ContainsFunc(cnCarriers, func(words []string) bool { return containsAny(text, words) }) {
			tiers[2] = append(tiers[2], s)
		}
		if containsAny(text, own) {
			tiers[1] = append(tiers[1], s)
			if containsAny(text, site.PreferredRegions) {
				tiers[0] = append(tiers[0], s)
			}
		}
	}
	for _, tier := range tiers {
		if len(tier) > 0 {
			return tier
		}
	}
	return nil
}

func testWANServer(output *json.Encoder, site config.SpeedTestConfig, meter *TrafficMeter, auto bool) error {
	client := NewWANClient(0, meter)
	userCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	user, _ := client.FetchUserInfoContext(userCtx)
	cancel()
	isp := ""
	if user != nil {
		isp = user.Isp
	}
	timeout := 8 * time.Second
	if auto {
		timeout = 14 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var server *speedtest.Server
	if auto {
		servers, err := client.FetchServerListContext(ctx)
		if err != nil {
			return err
		}
		candidates := SelectFallbackWANServers(servers, site, isp)
		targets, err := candidates.FindServer(nil)
		if err != nil {
			return err
		}
		server = targets[0]
	} else {
		var err error
		server, err = client.FetchServerByIDContext(ctx, site.ServerID)
		if err != nil {
			return err
		}
	}
	if err := server.PingTestContext(ctx, nil); err != nil {
		return err
	}
	label := strings.TrimSpace(server.Name)
	if server.Sponsor != "" {
		label += " / " + server.Sponsor
	}
	_ = output.Encode(WANEvent{
		Phase:       "ping",
		Message:     "已连接 " + label + "，准备开始下载测速...",
		SpeedSample: model.SpeedSample{Ms: server.Latency.Milliseconds()},
	})
	return MeasureWAN(server, isp, meter, output)
}

type byteMark struct {
	t     time.Time
	total int64
}

// WANSpeedSampler computes throughput over a real sliding byte-delta window.
// Anchoring after warmup and averaging over a 1.6s sliding window reports the true wire rate
// smoothly while still honestly reporting 0 Mbps if the transfer genuinely stalls for the window.
func WANSpeedSampler(start time.Time, window, warmup time.Duration, emit func(model.SpeedSample)) func(time.Time, int64, bool) {
	marks := []byteMark{{t: start, total: 0}}
	lastEmit := start
	warmed := warmup <= 0
	emitted := false
	return func(now time.Time, total int64, final bool) {
		prev := marks[len(marks)-1]
		if total < prev.total || now.Sub(prev.t) < time.Millisecond {
			return
		}
		if !final && now.Sub(lastEmit) < 180*time.Millisecond {
			return
		}
		if !warmed && !final {
			if now.Sub(start) >= warmup {
				// Replace initial (start, 0) anchor with post-SO_SNDBUF-prefill checkpoint
				marks = []byteMark{{t: now, total: total}}
				lastEmit = now
				warmed = true
			}
			return
		}
		if final && emitted && now.Sub(lastEmit) < 25*time.Millisecond && total == prev.total {
			return
		}
		marks = append(marks, byteMark{t: now, total: total})
		// Pick the oldest mark inside the sliding window (or right at its left edge)
		anchor := marks[0]
		if window > 0 {
			cutoff := now.Add(-window)
			keepFrom := 0
			for i := 0; i < len(marks)-1; i++ {
				if !marks[i].t.After(cutoff) {
					anchor = marks[i]
					keepFrom = i
				} else {
					break
				}
			}
			if keepFrom > 0 {
				marks = append([]byteMark(nil), marks[keepFrom:]...)
			}
		}
		dt := now.Sub(anchor.t).Seconds()
		if dt <= 0 {
			return
		}
		delta := total - anchor.total
		if delta < 0 {
			delta = 0
		}
		mbps := sysx.Round1(float64(delta) * 8 / 1e6 / dt)
		emit(model.SpeedSample{Ms: now.Sub(start).Milliseconds(), Mbps: mbps})
		lastEmit = now
		emitted = true
	}
}

func MeasureWAN(server *speedtest.Server, isp string, meter *TrafficMeter, output *json.Encoder) error {
	client := server.Context
	measure := func(phase string, window, warmup time.Duration, total func() int64, register func(func(speedtest.ByteRate)), run func() error) error {
		record := WANSpeedSampler(time.Now(), window, warmup, func(point model.SpeedSample) {
			_ = output.Encode(WANEvent{Phase: phase, SpeedSample: point})
		})
		register(func(_ speedtest.ByteRate) { record(time.Now(), total(), false) })
		if err := run(); err != nil {
			return err
		}
		record(time.Now(), total(), true)
		return nil
	}
	if err := measure("down", 400*time.Millisecond, 0, client.GetTotalDownload, client.SetCallbackDownload, server.DownloadTest); err != nil {
		return err
	}
	if server.DLSpeed <= 0 {
		return errors.New("download test failed")
	}
	if err := measure("up", 1600*time.Millisecond, 180*time.Millisecond, client.GetTotalUpload, client.SetCallbackUpload, server.UploadTest); err != nil {
		return err
	}
	if server.ULSpeed <= 0 {
		return errors.New("upload test failed")
	}
	name := strings.TrimSpace(server.Name)
	if server.Sponsor != "" {
		name += " / " + server.Sponsor
	}
	return output.Encode(WANEvent{Phase: "done", Result: &model.SpeedTestResult{
		HasResult: true, Server: name, ISP: isp,
		DownMbps: sysx.Round1(float64(server.DLSpeed) * 8 / 1e6), UpMbps: sysx.Round1(float64(server.ULSpeed) * 8 / 1e6),
		LatencyMs: sysx.Round1(float64(server.Latency) / 1e6), JitterMs: sysx.Round1(float64(server.Jitter) / 1e6),
		DownBytes: meter.Received(), UpBytes: meter.Sent(),
		Timestamp: time.Now().In(cstZone).Format("15:04:05"),
	}})
}

// RunWANDeps supplies bandwidth locking, persistence, and job constraints for RunWAN.
type RunWANDeps struct {
	AcquireSlot     func(ctx context.Context) bool
	ReleaseSlot     func()
	LoadLast        func() model.SpeedTestResult
	SaveResult      func(model.SpeedTestResult)
	AppendHistory   func(res model.SpeedTestResult, down, up model.SpeedSamples) error
	InstalledRouter bool
	Site            config.SpeedTestConfig
}

func RunWAN(parent context.Context, deps RunWANDeps, progress func(WANEvent)) (model.SpeedTestResult, bool, error) {
	if err := parent.Err(); err != nil {
		return model.SpeedTestResult{}, false, err
	}
	if !deps.AcquireSlot(parent) {
		if err := parent.Err(); err != nil {
			return model.SpeedTestResult{}, false, err
		}
		return deps.LoadLast(), false, errors.New("已有测速或探测正在进行中，请稍候")
	}
	defer deps.ReleaseSlot()
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		return model.SpeedTestResult{}, false, err
	}
	// Pdeathsig is tied to the thread that calls fork on Linux. Keep it
	// alive through Wait, even if the Go scheduler is under pressure.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	siteJSON, err := json.Marshal(deps.Site)
	if err != nil {
		return model.SpeedTestResult{}, false, err
	}
	cmd := sysx.Command(ctx, executable, "--wan-worker", string(siteJSON))
	ProtectWANWorker(cmd)
	release, err := sysx.PrepareJob(cmd, "speed", deps.InstalledRouter)
	if err != nil {
		return model.SpeedTestResult{}, false, err
	}
	defer release()
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return model.SpeedTestResult{}, false, err
	}
	if err := cmd.Start(); err != nil {
		return model.SpeedTestResult{}, false, err
	}
	result, down, up, err := ReadWANEvents(pipe, progress)
	if err != nil {
		cancel()
	}
	if waitErr := cmd.Wait(); ctx.Err() != nil || waitErr != nil || err != nil || result == nil || !result.HasResult {
		return deps.LoadLast(), false, errors.New("外网测速未完成，请稍后重试")
	}
	deps.SaveResult(*result)
	err = deps.AppendHistory(*result, down, up)
	return *result, err == nil, nil
}

func ReadWANEvents(pipe io.Reader, progress func(WANEvent)) (*model.SpeedTestResult, model.SpeedSamples, model.SpeedSamples, error) {
	decoder := json.NewDecoder(pipe)
	var result *model.SpeedTestResult
	var down, up model.SpeedSamples
	for {
		var event WANEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			return result, down, up, nil
		}
		if err != nil {
			return nil, nil, nil, err
		}
		switch event.Phase {
		case "retry":
			result, down, up = nil, nil, nil
		case "ping":
			// Forward server selection & ping telemetry to keep SSE active.
		case "down":
			down = append(down, event.SpeedSample)
		case "up":
			up = append(up, event.SpeedSample)
		case "done":
			result = event.Result
			continue
		default:
			continue
		}
		if progress != nil {
			progress(event)
		}
	}
}
