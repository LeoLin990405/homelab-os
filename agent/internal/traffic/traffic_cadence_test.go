package traffic

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Fifty seconds of a continuous stream and a backup, with a two-second
// request every three seconds. Totals include closed requests; /connections
// exposes per-flow counters only while a request is alive.
func replayFrame(second int) ConnectionSnapshot {
	var s ConnectionSnapshot
	add := func(id, host, ip, chain string, down, up int, alive bool) {
		s.DownloadTotal += uint64(down)
		s.UploadTotal += uint64(up)
		if !alive {
			return
		}
		c := LiveConnection{ID: id, Download: uint64(down), Upload: uint64(up), Chains: []string{chain}}
		c.Metadata.Host = host
		c.Metadata.SourceIP = ip
		c.Metadata.Network = "tcp"
		s.Connections = append(s.Connections, c)
	}
	add("fixture-stream", "stream.invalid", "192.0.2.10", "fixture-proxy", 125000*second, 12500*second, true)
	add("fixture-backup", "backup.invalid", "192.0.2.11", "DIRECT", 25000*second, 50000*second, true)
	for i, start := 0, 1; start <= 46; i, start = i+1, start+3 {
		age := second - start
		if age < 0 {
			break
		}
		ticks := min(age+1, 2)
		add(fmt.Sprintf("fixture-%d", i), "burst.invalid", "192.0.2.12", "fixture-proxy", 12000*ticks, 2000*ticks, age < 2)
	}
	return s
}

func TestTrafficLeaseCadenceReplay(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	run := func(name string, steps []int) (uint64, uint32) {
		tc := NewCollectorWithMode(t.TempDir(), false)
		for _, sec := range steps {
			tc.RecordConnections(PollDeps{}, start.Add(time.Duration(sec)*time.Second), replayFrame(sec), true)
			if sec == 0 {
				continue
			}
			s := tc.LatestSummary()
			if math.Abs(s.ClientRxMbps["192.0.2.10"]-1) > 0.0001 || math.Abs(s.ClientTxMbps["192.0.2.11"]-0.4) > 0.0001 {
				t.Fatalf("%s t=%d rates changed with cadence", name, sec)
			}
		}
		b := tc.Current
		long := b.Domains["stream.invalid"]
		backup := b.Domains["backup.invalid"]
		if long.Down != 6250000 || long.Up != 625000 || backup.Down != 1250000 || backup.Up != 2500000 {
			t.Fatal("long-lived flow lost or double counted bytes")
		}
		end := replayFrame(50)
		total := b.DirectDown + b.DirectUp + b.ProxyDown + b.ProxyUp
		if total != end.UploadTotal+end.DownloadTotal {
			t.Fatal("global counters lost closed flows")
		}
		burst := b.Domains["burst.invalid"]
		t.Logf("%s: surviving=%d, attributed short=%d across %d/16 connections, reconciled total=%d bytes", name, long.Down+long.Up+backup.Down+backup.Up, burst.Down+burst.Up, burst.Conns, total)
		return burst.Down + burst.Up, burst.Conns
	}
	var fast, slow, mixed []int
	for i := 0; i <= 50; i++ {
		if i%2 == 0 {
			fast = append(fast, i)
		}
		if i%5 == 0 {
			slow = append(slow, i)
		}
		if i <= 20 && i%5 == 0 || i > 20 && i%2 == 0 {
			mixed = append(mixed, i)
		}
	}
	fastBytes, fastCount := run("2s", fast)
	slowBytes, slowCount := run("5s", slow)
	run("5s to 2s", mixed)
	if fastCount != 16 || slowCount >= fastCount || slowBytes >= fastBytes {
		t.Fatal("fixture did not expose missed short connections")
	}
}

func TestTrafficCadenceStaysFixedWithoutViewer(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	tc := NewCollectorWithMode(dir, false)
	calls := make(chan time.Time, 8)
	deps := PollDeps{
		FetchConnections: func() (*http.Response, error) {
			calls <- time.Now()
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"connections":[]}`))}, nil
		},
	}
	done := make(chan struct{})
	go func() { defer close(done); tc.Run(ctx, deps) }()
	defer func() { cancel(); <-done }()
	next := func() time.Time {
		t.Helper()
		select {
		case at := <-calls:
			return at
		case <-time.After(7 * time.Second):
			t.Fatal("sampler stalled")
			return time.Time{}
		}
	}
	start := next()
	// No viewer lease: the cadence must not stretch, or short connections lose attribution.
	if d := next().Sub(start); d < 1500*time.Millisecond || d > 3500*time.Millisecond {
		t.Fatalf("idle cadence %v", d)
	}
}
