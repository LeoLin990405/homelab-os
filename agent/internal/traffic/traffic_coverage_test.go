package traffic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

func TestIPVendorResolverLifecycleAndScanBatch(t *testing.T) {
	// Missing file initializes clean non-corrupt resolver.
	dir := t.TempDir()
	r := NewIPVendorResolver(dir)
	if r.Corrupt() {
		t.Fatal("fresh resolver should not be corrupt")
	}
	if snap, scanning, last := r.Snapshot(); len(snap) != 0 || scanning || last != 0 {
		t.Fatalf("unexpected empty snapshot: len=%d scanning=%v last=%d", len(snap), scanning, last)
	}
	// TriggerScan twice (non-blocking).
	r.TriggerScan()
	r.TriggerScan()

	// Run(ctx, nil) returns immediately.
	r.Run(context.Background(), nil)

	// Load valid file with missing IP field + unknown entry filtered out by Snapshot.
	validDir := t.TempDir()
	seedJSON := `{
		"192.0.2.10": {"vendor": "Example CDN", "vendorId": "cdn", "color": "#111", "source": "tls443", "updatedAt": 1700000000},
		"192.0.2.11": {"ip": "192.0.2.11", "vendor": "", "vendorId": "unknown", "source": "none", "updatedAt": 1700000000}
	}`
	if err := os.WriteFile(filepath.Join(validDir, "ip-vendors.json"), []byte(seedJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	rValid := NewIPVendorResolver(validDir)
	if rValid.Corrupt() {
		t.Fatal("valid file should not be corrupt")
	}
	snap, _, _ := rValid.Snapshot()
	if len(snap) != 1 || snap["192.0.2.10"].IP != "192.0.2.10" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if err := rValid.Save(); err != nil {
		t.Fatalf("Save valid resolver failed: %v", err)
	}

	// Whitespace-only file loads cleanly.
	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "ip-vendors.json"), []byte("   \n\t "), 0o600); err != nil {
		t.Fatal(err)
	}
	if NewIPVendorResolver(wsDir).Corrupt() {
		t.Fatal("whitespace file should not mark corrupt")
	}

	// Corrupt JSON backs up file and refuses Save.
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, "ip-vendors.json"), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	rBad := NewIPVendorResolver(badDir)
	if !rBad.Corrupt() {
		t.Fatal("corrupt JSON must mark resolver corrupt")
	}
	if err := rBad.Save(); err == nil {
		t.Fatal("Save must fail when resolver is corrupt")
	}

	// Oversized file (>= 4 MiB) marks corrupt and backs up.
	bigDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bigDir, "ip-vendors.json"), bytes.Repeat([]byte(" "), 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if !NewIPVendorResolver(bigDir).Corrupt() {
		t.Fatal("oversized file must mark resolver corrupt")
	}

	// Directory at ip-vendors.json causes ReadFile error -> marks corrupt.
	dirErrPath := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirErrPath, "ip-vendors.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !NewIPVendorResolver(dirErrPath).Corrupt() {
		t.Fatal("directory read error must mark resolver corrupt")
	}

	// probeSingleIPVendor fast-path well-known DNS IPs + canceled-context fallback.
	for _, tc := range []struct {
		ip     string
		wantID string
	}{
		{"223.5.5.5", "alibaba"},
		{"119.29.29.29", "tencent"},
		{"1.1.1.1", "cloudflare"},
		{"8.8.8.8", "google"},
		{"47.116.178.210", "tuya"},
	} {
		info := probeSingleIPVendor(context.Background(), tc.ip)
		if info.VendorID != tc.wantID || info.Source != "known" {
			t.Fatalf("probeSingleIPVendor(%q) = %+v, want %q", tc.ip, info, tc.wantID)
		}
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	noneInfo := probeSingleIPVendor(canceledCtx, "192.0.2.99")
	if noneInfo.Source != "none" || noneInfo.VendorID != "unknown" {
		t.Fatalf("canceled probeSingleIPVendor = %+v", noneInfo)
	}

	// TopRawIPs + scanBatch (including re-entry guard, cache TTL skip/retry, and >1000 eviction).
	tc := NewCollectorWithMode(t.TempDir(), true)
	nowMin := time.Now().Truncate(time.Minute).Unix()
	bk := NewActiveBucket(nowMin - 60)
	bk.DstIPs["223.5.5.5"] = &DstIPBucketStat{Down: 5000, Up: 1000}
	bk.DstIPs["1.1.1.1"] = &DstIPBucketStat{Down: 4000, Up: 500}
	bk.DstIPs["127.0.0.1"] = &DstIPBucketStat{Down: 99999}
	bk.Domains["8.8.8.8"] = &DomainBucketStat{Down: 3000}
	bk.ClientDomains["02:00:00:00:00:01"] = map[string]*DomainBucketStat{
		"119.29.29.29": {Down: 8000},
		"223.5.5.5":    {Down: 2000},
	}
	bk.ClientDomains["02:00:00:00:00:02"] = map[string]*DomainBucketStat{
		"8.8.8.8":   {Down: 7000},
		"127.0.0.1": {Down: 9000},
	}
	tc.Sealed[bk.MinuteUnix] = bk
	tc.Current = NewActiveBucket(nowMin)
	tc.Current.DstIPs["223.6.6.6"] = &DstIPBucketStat{Down: 1000}

	top := tc.TopRawIPs(time.Hour, 4)
	if len(top) != 4 {
		t.Fatalf("TopRawIPs len = %d (%v), want 4", len(top), top)
	}

	rScan := NewIPVendorResolver(t.TempDir())
	// Re-entrant guard when scanning=true.
	rScan.scanning = true
	rScan.scanBatch(context.Background(), tc, 10)
	rScan.scanning = false

	// Seed 1005 old entries + one fresh cached entry + one stale unknown entry to exercise TTL & LRU trim.
	nowUnix := time.Now().Unix()
	for i := 0; i < 1005; i++ {
		key := fmt.Sprintf("198.51.100.%d-%d", i%250, i)
		rScan.cache[key] = IPVendorInfo{IP: key, VendorID: "cdn", UpdatedAt: nowUnix - int64(2000-i)}
	}
	rScan.cache["119.29.29.29"] = IPVendorInfo{IP: "119.29.29.29", VendorID: "tencent", UpdatedAt: nowUnix}
	rScan.cache["223.5.5.5"] = IPVendorInfo{IP: "223.5.5.5", VendorID: "unknown", UpdatedAt: nowUnix - 10*3600}

	rScan.scanBatch(context.Background(), tc, 10)
	if len(rScan.cache) > 810 {
		t.Fatalf("expected cache trimmed near 800, got %d", len(rScan.cache))
	}
	if rScan.cache["223.5.5.5"].VendorID != "alibaba" {
		t.Fatalf("expected stale unknown 223.5.5.5 resolved to alibaba, got %+v", rScan.cache["223.5.5.5"])
	}

	// Empty candidates scanBatch returns cleanly; Run wakes on TriggerScan then exits on cancel.
	emptyTC := NewCollectorWithMode(t.TempDir(), true)
	rScan.scanBatch(context.Background(), emptyTC, 5)
	runCtx, runCancel := context.WithCancel(context.Background())
	rRun := NewIPVendorResolver(t.TempDir())
	rRun.TriggerScan()
	done := make(chan struct{})
	go func() {
		rRun.Run(runCtx, emptyTC)
		close(done)
	}()
	time.Sleep(30 * time.Millisecond)
	runCancel()
	<-done
}

func TestClassifyIPMetadataAllMatchers(t *testing.T) {
	cases := []struct {
		cn, org string
		sans    []string
		ptr     string
		wantID  string
	}{
		{"edge.bytedance.example", "", nil, "", "bytedance"},
		{"cdn.tencent.example", "", nil, "", "tencent"},
		{"oss.aliyun.example", "", nil, "", "alibaba"},
		{"cdn.huawei.example", "", nil, "", "huawei"},
		{"iot.xiaomi.example", "", nil, "", "xiaomi"},
		{"cdn.apple.example", "", nil, "", "apple"},
		{"v.bilibili.example", "", nil, "", "bilibili"},
		{"s.baidu.example", "", nil, "", "baidu"},
		{"edge.google.example", "", nil, "", "google"},
		{"edge.cloudflare.example", "", nil, "", "cloudflare"},
		{"edge.microsoft.example", "", nil, "", "microsoft"},
		{"cdn.discord.example", "", nil, "", "social"},
		{"cdn.netflix.example", "", nil, "", "streaming"},
		{"api.openai.example", "", nil, "", "ai"},
		{"shop.meituan.example", "", nil, "", "ecommerce"},
		// certfallback skipped in favor of org when matched
		{"certfallback.example", "Cloudflare Inc", nil, "", "cloudflare"},
		// certfallback with non-matching SAN falls back to non-certfallback SAN
		{"certfallback.example", "Google LLC", []string{"edge.example"}, "", "google"},
		// cert-other fallbacks: CN, then Org, then PTR
		{"custom.example", "", nil, "", "cert-other"},
		{"certfallback.example", "Custom Org", nil, "", "cert-other"},
		{"", "", nil, "ptr.example", "cert-other"},
		// completely unknown
		{"", "", nil, "", "unknown"},
	}
	for _, tc := range cases {
		id, _, _, _ := classifyIPMetadata(tc.cn, tc.org, tc.sans, tc.ptr)
		if id != tc.wantID {
			t.Fatalf("classifyIPMetadata(%q,%q,%v,%q) = %q, want %q", tc.cn, tc.org, tc.sans, tc.ptr, id, tc.wantID)
		}
	}
}

func TestTrafficStorageMigrationFlushAndBackoff(t *testing.T) {
	// 1. Legacy migration from traffic-stats.json via loadFromDisk.
	dir := t.TempDir()
	nowMin := time.Now().Truncate(time.Minute).Unix()
	oldMin := nowMin - 48*3600
	legacy := map[string]any{
		"buckets": []any{
			nil,
			map[string]any{"m": oldMin, "pd": 100},
			map[string]any{
				"m":   nowMin - 60,
				"pd":  1000,
				"pu":  200,
				"dd":  300,
				"du":  100,
				"c":   5,
				"tcp": 4,
				"udp": 1,
				"dom": map[string]any{"a.example": map[string]any{"down": 1000, "up": 200, "conns": 2, "egress": "US1", "rule": "DOMAIN", "isProxy": true}},
				"cli": map[string]any{
					"02:00:00:00:00:01": map[string]any{"down": 800, "up": 200, "conns": 3, "proxyBytes": 99999},
					"02:00:00:00:00:02": map[string]any{"proxyDown": 100, "proxyUp": 50, "directDown": 25, "directUp": 10, "conns": 1},
				},
				"prx": map[string]any{"US1": map[string]any{"down": 1000, "up": 200, "conns": 2, "isProxy": true, "extra": "Core->US1"}},
				"rul": map[string]any{"DOMAIN": map[string]any{"down": 1000, "up": 200, "conns": 2, "egress": "US1", "isProxy": true}},
				"dip": map[string]any{"192.0.2.1": map[string]any{"down": 1000, "up": 200, "conns": 2, "egress": "US1", "extra": "a.example", "rule": "TCP", "isProxy": true}},
				"cdom": map[string]any{
					"02:00:00:00:00:01": map[string]any{"a.example": map[string]any{"down": 500, "up": 100, "conns": 1, "isProxy": true}},
				},
				"cprx": map[string]any{
					"02:00:00:00:00:01": map[string]any{"US1": map[string]any{"down": 500, "up": 100, "conns": 1, "isProxy": true}},
				},
				"pdom": map[string]any{
					"US1": map[string]any{"a.example": map[string]any{"down": 500, "up": 100, "conns": 1, "isProxy": true}},
				},
			},
		},
	}
	rawLegacy, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(dir, "traffic-stats.json"), rawLegacy, 0o600); err != nil {
		t.Fatal(err)
	}
	tc := NewCollectorWithMode(dir, false)
	if len(tc.Sealed) != 1 {
		t.Fatalf("expected 1 migrated sealed bucket, got %d", len(tc.Sealed))
	}
	if _, err := os.Stat(filepath.Join(dir, "traffic-stats.json")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy file removed after migration, err=%v", err)
	}

	// Corrupt legacy file handled gracefully.
	corruptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDir, "traffic-stats.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = NewCollectorWithMode(corruptDir, false)

	// 2. AppendSealedBucket trailing non-newline recovery + loadFromDisk duplicate winner + FreezeMinute + pruneOldSegments.
	segDir := tc.SegDir
	// Write a non-ndjson file and an old >25h ndjson file plus a directory ending in .ndjson.
	if err := os.WriteFile(filepath.Join(segDir, "readme.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldSeg := time.Now().Add(-30*time.Hour).In(cstZone).Format("20060102-15") + ".ndjson"
	if err := os.WriteFile(filepath.Join(segDir, oldSeg), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(segDir, "dir.ndjson"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Create a segment file with a half-written line (no trailing newline), then append a larger bucket for an older hour.
	prevHourMin := time.Now().Truncate(time.Hour).Add(-2 * time.Hour).Unix()
	segFile := tc.segmentFileFor(prevHourMin)
	smallBk := NewActiveBucket(prevHourMin)
	smallBk.ProxyDown = 100
	smallBytes, _ := json.Marshal(smallBk)
	if err := os.WriteFile(segFile, smallBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	bigBk := NewActiveBucket(prevHourMin)
	bigBk.ProxyDown = 500
	if err := tc.AppendSealedBucket(bigBk); err != nil {
		t.Fatalf("AppendSealedBucket after partial line failed: %v", err)
	}
	tcReload := NewCollectorWithMode(dir, false)
	if got := tcReload.Sealed[prevHourMin]; got == nil || got.ProxyDown != 500 {
		t.Fatalf("expected larger duplicate bucket to win on reload, got %+v", got)
	}
	if _, err := os.Stat(filepath.Join(segDir, oldSeg)); !os.IsNotExist(err) {
		t.Fatalf("expected old segment pruned, err=%v", err)
	}

	// 3. Queue / QueueMinuteLocked ring-buffer overflow (>120) & FlushPendingSealed in sqliteOnly mode.
	sqlTC := NewCollectorWithMode(t.TempDir(), true)
	var pre []*TrafficMinuteBucket
	for i := 0; i < maxPendingMinutes; i++ {
		pre = append(pre, NewActiveBucket(nowMin-int64(i+2)*60))
	}
	sqlTC.Queue(pre, NewActiveBucket(nowMin-60))
	if len(sqlTC.PendingSeal) != maxPendingMinutes {
		t.Fatalf("PendingSeal cap = %d, want %d", len(sqlTC.PendingSeal), maxPendingMinutes)
	}

	// Poison constraint error drops immediately.
	sqlTC.PendingSeal = []*TrafficMinuteBucket{NewActiveBucket(nowMin - 60)}
	sqlTC.OnSeal = func(*TrafficMinuteBucket) error { return errors.New("UNIQUE constraint failed") }
	if !sqlTC.FlushPendingSealed() || len(sqlTC.PendingSeal) != 0 {
		t.Fatalf("expected constraint poison bucket dropped, pending=%d", len(sqlTC.PendingSeal))
	}

	// Transient error retries up to 5 times then drops poison bucket.
	failMin := nowMin - 120
	sqlTC.OnSeal = func(*TrafficMinuteBucket) error { return errors.New("db locked") }
	sqlTC.PendingSeal = []*TrafficMinuteBucket{NewActiveBucket(failMin)}
	for i := 0; i < 4; i++ {
		if sqlTC.FlushPendingSealed() {
			t.Fatalf("iteration %d expected transient failure", i)
		}
		if len(sqlTC.PendingSeal) != 1 {
			t.Fatalf("iteration %d expected bucket requeued", i)
		}
	}
	// 5th failure drops it as poison.
	if !sqlTC.FlushPendingSealed() || len(sqlTC.PendingSeal) != 0 {
		t.Fatalf("5th failure should drop poison bucket, pending=%d", len(sqlTC.PendingSeal))
	}

	// Success clears prior sealFailMin counter.
	sqlTC.sealFailMin = failMin
	sqlTC.sealFailCount = 2
	sqlTC.OnSeal = func(*TrafficMinuteBucket) error { return nil }
	sqlTC.PendingSeal = []*TrafficMinuteBucket{NewActiveBucket(failMin)}
	if !sqlTC.FlushPendingSealed() || sqlTC.sealFailCount != 0 {
		t.Fatalf("expected success to clear sealFailCount, got %d", sqlTC.sealFailCount)
	}

	// 4. FlushPendingSealed in file mode: mirror error logs & continues; unwritable SegDir requeues & sets SegmentErr.
	fileTC := NewCollectorWithMode(t.TempDir(), false)
	fileTC.PendingSeal = []*TrafficMinuteBucket{NewActiveBucket(nowMin - 60)}
	fileTC.OnSeal = func(*TrafficMinuteBucket) error { return errors.New("mirror err") }
	if !fileTC.FlushPendingSealed() {
		t.Fatal("mirror error should not fail segment flush")
	}

	blockerDir := t.TempDir()
	blocker := filepath.Join(blockerDir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileTC.SegDir = blocker
	fileTC.PendingSeal = []*TrafficMinuteBucket{NewActiveBucket(nowMin - 180)}
	if fileTC.FlushPendingSealed() || fileTC.SegmentErr == "" || len(fileTC.PendingSeal) != 1 {
		t.Fatalf("expected segment write error backoff, err=%q pending=%d", fileTC.SegmentErr, len(fileTC.PendingSeal))
	}

	// 5. NextFlushDelay & FlushLoop cancellation.
	if d := NextFlushDelay(20*time.Second, true); d != 10*time.Second {
		t.Fatalf("NextFlushDelay(ok=true) = %v, want 10s", d)
	}
	if d := NextFlushDelay(10*time.Second, false); d != 20*time.Second {
		t.Fatalf("NextFlushDelay(10s, false) = %v, want 20s", d)
	}
	if d := NextFlushDelay(4*time.Minute, false); d != 5*time.Minute {
		t.Fatalf("NextFlushDelay cap = %v, want 5m", d)
	}
	loopCtx, cancel := context.WithCancel(context.Background())
	cancel()
	fileTC.FlushLoop(loopCtx)
}

func TestTrafficAnalyticsHelpersShutdownAndPoll(t *testing.T) {
	// MapSet & MapSlice generics.
	setOut := MapSet(map[int]struct{}{1: {}, 2: {}}, func(v int) string { return fmt.Sprintf("k%d", v) })
	if len(setOut) != 2 {
		t.Fatalf("MapSet = %v", setOut)
	}
	sliceOut := MapSlice([]int{2, 3}, func(v int) int { return v * 10 })
	if !reflect.DeepEqual(sliceOut, []int{20, 30}) {
		t.Fatalf("MapSlice = %v", sliceOut)
	}

	// BuildActiveApps: zero time -> nil; >ActiveAppsMax sorted & capped.
	if got := BuildActiveApps(map[string]int{"ai": 1}, time.Time{}); got != nil {
		t.Fatalf("zero time BuildActiveApps = %+v, want nil", got)
	}
	counts := map[string]int{
		"a1": 5, "a2": 5, "a3": 10, "a4": 1, "a5": 2,
		"a6": 3, "a7": 4, "a8": 6, "a9": 7, "a10": 8,
	}
	apps := BuildActiveApps(counts, time.Now())
	if apps == nil || len(apps.Apps) != ActiveAppsMax || apps.Apps[0].ID != "a3" {
		t.Fatalf("unexpected BuildActiveApps: %+v", apps)
	}

	// Attach, siteConfig, syncIn, notifyLocked, LatestSummary, Shutdown (new & merge with existing Sealed).
	var beforeCalls, changeCalls int
	tc := NewCollectorWithMode(t.TempDir(), true)
	customSite := config.Default()
	tc.Attach(func() *config.SiteConfig { return customSite }, func() { changeCalls++ }, func() { beforeCalls++ })
	if tc.siteConfig() != customSite || changeCalls != 1 {
		t.Fatalf("Attach failed: changeCalls=%d", changeCalls)
	}
	var nilTC *Collector
	if nilTC.siteConfig() == nil {
		t.Fatal("nil Collector siteConfig should return Default")
	}
	tc.SummaryPtr.Store(nil)
	if s := tc.LatestSummary(); s == nil || s.ConnsByIP == nil {
		t.Fatal("LatestSummary fallback should return non-nil summary")
	}

	// Shutdown with brand-new active minute, then Shutdown merging into existing Sealed minute.
	minUnix := time.Now().Truncate(time.Minute).Unix()
	tc.Current = NewActiveBucket(minUnix)
	tc.Current.ProxyDown = 250
	tc.Current.Conns = 1
	tc.Shutdown()
	if tc.Sealed[minUnix] == nil || tc.Sealed[minUnix].ProxyDown != 250 || beforeCalls == 0 {
		t.Fatalf("first Shutdown failed: sealed=%+v beforeCalls=%d", tc.Sealed[minUnix], beforeCalls)
	}
	tc.Current = NewActiveBucket(minUnix)
	tc.Current.ProxyDown = 300
	tc.Current.Conns = 2
	tc.Shutdown()
	if tc.Sealed[minUnix].ProxyDown != 550 {
		t.Fatalf("second Shutdown merge failed: got %d, want 550", tc.Sealed[minUnix].ProxyDown)
	}

	// ConnectionPort.UnmarshalJSON across int, quoted string, empty, invalid, overflow.
	for _, tcPort := range []struct {
		raw  string
		want ConnectionPort
	}{
		{`443`, 443},
		{`"8080"`, 8080},
		{`""`, 0},
		{`"bad"`, 0},
		{`99999`, 0},
	} {
		var p ConnectionPort
		if err := json.Unmarshal([]byte(tcPort.raw), &p); err != nil || p != tcPort.want {
			t.Fatalf("UnmarshalJSON(%s) = (%d, %v), want %d", tcPort.raw, p, err, tcPort.want)
		}
	}

	// PollOnce via MihomoReq fallback (valid JSON + error status).
	tc.PollOnce(PollDeps{
		MihomoReq: func(method, path string, _ io.Reader) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"downloadTotal":100,"uploadTotal":50,"memory":1024,"connections":[]}`)),
			}, nil
		},
	})
	if !tc.LatestSummary().Online {
		t.Fatal("expected Online=true after valid MihomoReq PollOnce")
	}
	tc.PollOnce(PollDeps{
		MihomoReq: func(string, string, io.Reader) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("err")),
			}, nil
		},
	})
	if tc.LatestSummary().Online {
		t.Fatal("expected Online=false after 502 PollOnce")
	}
}

func TestAggregateMergeTrimLiveRankingAndArchiveGaps(t *testing.T) {
	// 1. mergeBuckets + compactBucket + all 5 trim*Map functions.
	if cloneBucket(nil) != nil {
		t.Fatal("cloneBucket(nil) should be nil")
	}
	b1 := NewActiveBucket(1700000000)
	b2 := NewActiveBucket(1700000000)
	if mergeBuckets(nil, b1) == nil || mergeBuckets(b1, nil) == nil {
		t.Fatal("mergeBuckets with nil side failed")
	}
	// Populate overlapping & distinct keys across all flat & nested maps + exceed every trim limit.
	b1.Domains["shared.example"] = &DomainBucketStat{Down: 100, Up: 50, Conns: 1}
	b2.Domains["shared.example"] = &DomainBucketStat{Down: 200, Up: 25, Conns: 2, Egress: "US1", Rule: "MATCH", IsProxy: true}
	for i := 0; i < 65; i++ {
		k := fmt.Sprintf("d%02d.example", i)
		b2.Domains[k] = &DomainBucketStat{Down: uint64(i * 10), Up: 1, Conns: uint32(i)}
	}
	b1.Clients["02:00:00:00:00:01"] = &ClientBucketStat{ProxyDown: 100, Conns: 1}
	b2.Clients["02:00:00:00:00:01"] = &ClientBucketStat{ProxyDown: 200, DirectDown: 50, Conns: 2, DomainsTruncated: true}
	for i := 0; i < 130; i++ {
		k := fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256)
		b2.Clients[k] = &ClientBucketStat{ProxyDown: uint64(i * 10), Conns: uint32(i)}
	}
	b1.Proxies["US1"] = &ProxyBucketStat{Down: 100, Conns: 1}
	b2.Proxies["US1"] = &ProxyBucketStat{Down: 200, Conns: 2, IsProxy: true}
	for i := 0; i < 28; i++ {
		b2.Proxies[fmt.Sprintf("P%02d", i)] = &ProxyBucketStat{Down: uint64(i * 10), Conns: uint32(i)}
	}
	b1.Rules["R1"] = &RuleBucketStat{Down: 100, Conns: 1}
	b2.Rules["R1"] = &RuleBucketStat{Down: 200, Conns: 2, IsProxy: true}
	for i := 0; i < 45; i++ {
		b2.Rules[fmt.Sprintf("RULE%02d", i)] = &RuleBucketStat{Down: uint64(i * 10), Conns: uint32(i)}
	}
	b1.DstIPs["192.0.2.1"] = &DstIPBucketStat{Down: 100, Conns: 1}
	b2.DstIPs["192.0.2.1"] = &DstIPBucketStat{Down: 200, Conns: 2, Host: "h.example"}
	for i := 0; i < 45; i++ {
		b2.DstIPs[fmt.Sprintf("192.0.2.%d", i+10)] = &DstIPBucketStat{Down: uint64(i * 10), Conns: uint32(i)}
	}
	b1.ClientDomains["02:00:00:00:00:01"] = map[string]*DomainBucketStat{"a.example": {Down: 10, Conns: 1}}
	b2.ClientDomains["02:00:00:00:00:01"] = map[string]*DomainBucketStat{"a.example": {Down: 20, Conns: 1}, "b.example": {Down: 30, Conns: 1}}
	b2.ClientDomains["02:00:00:00:00:02"] = map[string]*DomainBucketStat{}
	for i := 0; i < 20; i++ {
		b2.ClientDomains["02:00:00:00:00:02"][fmt.Sprintf("cd%d.example", i)] = &DomainBucketStat{Down: uint64(i), Conns: 1}
	}
	b1.ClientProxies["02:00:00:00:00:01"] = map[string]*ProxyBucketStat{"US1": {Down: 10, Conns: 1}}
	b2.ClientProxies["02:00:00:00:00:01"] = map[string]*ProxyBucketStat{"US1": {Down: 20, Conns: 1}, "US2": {Down: 30, Conns: 1}}
	b2.ClientProxies["02:00:00:00:00:02"] = map[string]*ProxyBucketStat{"US1": {Down: 5, Conns: 1}}
	b1.ProxyDomains["US1"] = map[string]*DomainBucketStat{"a.example": {Down: 10, Conns: 1}}
	b2.ProxyDomains["US1"] = map[string]*DomainBucketStat{"a.example": {Down: 20, Conns: 1}, "b.example": {Down: 30, Conns: 1}}
	b2.ProxyDomains["US2"] = map[string]*DomainBucketStat{"c.example": {Down: 5, Conns: 1}}

	merged := mergeBuckets(b1, b2)
	if len(merged.Domains) != 60 || len(merged.Clients) != 128 || len(merged.Proxies) != 24 || len(merged.Rules) != 40 || len(merged.DstIPs) != 40 {
		t.Fatalf("trim limits not enforced: dom=%d cli=%d prx=%d rul=%d dip=%d", len(merged.Domains), len(merged.Clients), len(merged.Proxies), len(merged.Rules), len(merged.DstIPs))
	}
	if !merged.DomainsTruncated {
		t.Fatal("expected DomainsTruncated=true")
	}

	// 2. live_ranking topRows heap + ReadConnections error/null/unknown-field cases.
	h := topRows[model.MihomoFlow]{rows: make([]model.MihomoFlow, 0, 3), compare: compareFlow}
	for i := 0; i < 6; i++ {
		h.add(model.MihomoFlow{ID: fmt.Sprintf("f%d", i), DownloadMB: float64(i)})
	}
	h.Push(model.MihomoFlow{ID: "extra", DownloadMB: 99})
	_ = h.Pop()
	topFlows := h.sorted()
	if len(topFlows) != 3 || topFlows[0].ID != "f5" {
		t.Fatalf("unexpected topFlows: %+v", topFlows)
	}
	if _, err := ReadConnections(strings.NewReader(`[]`)); err == nil {
		t.Fatal("expected error for non-object snapshot")
	}
	if _, err := ReadConnections(strings.NewReader(`{"connections":"bad"}`)); err == nil {
		t.Fatal("expected error for non-array connections")
	}
	snap, err := ReadConnections(strings.NewReader(`{"connections":null,"extra":{"a":1},"downloadTotal":7,"uploadTotal":3,"memory":9}`))
	if err != nil || snap.DownloadTotal != 7 || snap.UploadTotal != 3 || snap.Memory != 9 {
		t.Fatalf("unexpected null-connections snapshot: %+v err=%v", snap, err)
	}

	// 3. traffic_archive gaps read/load/persist & decodeArchive error cases.
	tc := NewCollectorWithMode(t.TempDir(), false)
	now := time.Now().Truncate(time.Hour)
	oldGap := now.Add(-(AuditRetentionDays + 5) * 24 * time.Hour).Unix()
	recentGap := now.Add(-2 * time.Hour).Unix()
	tc.LostHours[oldGap] = true
	tc.LostHours[recentGap] = true
	tc.GapsDirty = true
	if !tc.PersistGaps(now) {
		t.Fatal("PersistGaps failed")
	}
	if !tc.HasArchiveGap(recentGap, recentGap+3600) {
		t.Fatal("expected HasArchiveGap true for recentGap")
	}
	// Reload gaps from persisted sidecar.
	tc2 := NewCollectorWithMode(filepath.Dir(tc.SegDir), false)
	if !tc2.LostHours[recentGap] || tc2.LostHours[oldGap] {
		t.Fatalf("unexpected reloaded gaps: %+v", tc2.LostHours)
	}
	// Corrupt gap file sets GapReadErr -> HasArchiveGap returns true, then recovery clears it.
	if err := os.WriteFile(tc2.GapFile(), []byte("[123]"), 0o600); err != nil {
		t.Fatal(err)
	}
	tc2.loadGaps()
	if !tc2.GapReadErr || !tc2.HasArchiveGap(0, 10) {
		t.Fatal("expected GapReadErr on non-hourly gap value")
	}
	if err := os.WriteFile(tc2.GapFile(), []byte(fmt.Sprintf("[%d]", recentGap)), 0o600); err != nil {
		t.Fatal(err)
	}
	if !tc2.PersistGaps(now) || tc2.GapReadErr {
		t.Fatal("expected PersistGaps retryRead to recover from GapReadErr")
	}

	// decodeArchive invalid cases.
	for _, bad := range []string{
		`[]`,
		`{"date":"2026-12-20","hours":[],"hours":[]}`,
		`{"date":"2026-12-20","hours":{}}`,
		`{"date":"2026-12-19","hours":[]}`,
		`{"date":"2026-12-20","hours":[]} trailing`,
		`{"date":"2026-12-20","hours":[{"h":123}]}`,
	} {
		if err := decodeArchive(strings.NewReader(bad), "2026-12-20", func(*HourlyTrafficRollup, int64) error { return nil }); err == nil {
			t.Fatalf("decodeArchive(%q) expected error", bad)
		}
	}
}
