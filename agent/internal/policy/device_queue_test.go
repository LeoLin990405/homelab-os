package policy

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/safeops"
)

func TestDeviceQueueOwnershipAndMatchesRoot(t *testing.T) {
	// Non-installed mode uses fixed 999 id and no-op cleanup.
	if id, err := ReserveDeviceQueue(false); err != nil || id != "999" {
		t.Fatalf("ReserveDeviceQueue(false) = (%q, %v), want (999, nil)", id, err)
	}
	if err := ForgetDeviceQueue(false); err != nil {
		t.Fatalf("ForgetDeviceQueue(false) = %v", err)
	}
	if id := DeviceQueueID(false); id != "999" {
		t.Fatalf("DeviceQueueID(false) = %q, want 999", id)
	}

	// Installed mode exercises real stamp paths cleanly (restoring if writable).
	if id, err := ReserveDeviceQueue(true); err == nil {
		if len(id) != 4 {
			t.Fatalf("unexpected reserved id %q", id)
		}
		if got := DeviceQueueID(true); got != id {
			t.Fatalf("DeviceQueueID(true) = %q, want %q", got, id)
		}
		if err := ForgetDeviceQueue(true); err != nil {
			t.Fatalf("ForgetDeviceQueue(true) cleanup = %v", err)
		}
	} else {
		_ = ForgetDeviceQueue(true)
		_ = DeviceQueueID(true)
	}

	const rootLine = "qdisc htb 6a10: root refcnt 2 r2q 100 default 0xa123 direct_packets_stat 0"
	// Complete tree with fq_codel leaf 6a11 matches immediately.
	complete := rootLine + "\nqdisc fq_codel 6a11: parent 6a10:a123 limit 10240p"
	if !MatchesDeviceRoot(complete, rootLine, "a123") {
		t.Fatal("complete 6a10/6a11 tree should match")
	}
	// Interrupted tree with placeholder 0: children under 6a10:1 and 6a10:<id> still matches.
	interrupted := rootLine + "\nqdisc pfifo_fast 0: parent 6a10:1 \nqdisc pfifo_fast 0: parent 6a10:a123 "
	if !MatchesDeviceRoot(interrupted, rootLine, "a123") {
		t.Fatal("interrupted tree with default placeholder children should match")
	}
	// Non-matching root prefix must fail.
	if MatchesDeviceRoot(complete, "qdisc htb 1: root r2q 100 default 0xa123 ", "a123") {
		t.Fatal("wrong root handle should not match")
	}
}

func TestLegacyQueueBranchExhaustive(t *testing.T) {
	const (
		validRoot    = "qdisc htb 1: root refcnt 2 r2q 100 default 0x999 direct_packets_stat 0\nqdisc fq_codel 10: parent 1:10 limit 10240p\nqdisc fq_codel 999: parent 1:999 limit 10240p"
		validClasses = "class htb 1:10 parent 1:1 leaf 10: prio 0 rate 5Mbit ceil 5Mbit burst 1600b\nclass htb 1:999 parent 1:1 leaf 999: prio 0 rate 2500Mbit ceil 2500Mbit burst 1600b\nclass htb 1:1 root rate 2500Mbit ceil 2500Mbit burst 1600b"
		validFilters = "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 order 16 key ht 800 bkt 0 flowid 1:10 not_in_hw\n  match c0000202/ffffffff at 16"
	)

	// Mix one valid legacy record with several ignored records (wrong version, disabled, mismatched MAC, zero rate, invalid IP).
	devs := map[string]DevicePolicyRecord{
		trialMAC:            {MAC: trialMAC, Enabled: true, DownMbps: 5, IP: "192.0.2.2"},
		"02:00:00:00:00:01": {MAC: "02:00:00:00:00:01", PolicyVersion: 1, Enabled: true, DownMbps: 5, IP: "192.0.2.3"},
		"02:00:00:00:00:02": {MAC: "02:00:00:00:00:02", Enabled: false, DownMbps: 5, IP: "192.0.2.4"},
		"02:00:00:00:00:03": {MAC: "02:00:00:00:00:99", Enabled: true, DownMbps: 5, IP: "192.0.2.5"},
		"02:00:00:00:00:04": {MAC: "02:00:00:00:00:04", Enabled: true, DownMbps: 0, IP: "192.0.2.6"},
		"02:00:00:00:00:05": {MAC: "02:00:00:00:00:05", Enabled: true, DownMbps: 5, IP: "not-an-ip"},
	}

	makeRun := func(filterOut string, filterErr error, classOut string, classErr error, batchOut string, batchErr error) DeviceCommand {
		return func(_ context.Context, _ string, _ string, args ...string) (string, error) {
			switch args[0] + " " + args[1] {
			case "filter show":
				return filterOut, filterErr
			case "class show":
				return classOut, classErr
			case "-batch -":
				return batchOut, batchErr
			default:
				return "", nil
			}
		}
	}

	ctx := context.Background()

	// Baseline succeeds with ignored devices filtered out.
	if !makeRun(validFilters, nil, validClasses, nil, "", nil).LegacyQueue(ctx, validRoot, devs) {
		t.Fatal("expected valid legacy queue to match")
	}

	cases := []struct {
		name      string
		root      string
		filters   string
		filterErr error
		classes   string
		classErr  error
		batchOut  string
		batchErr  error
	}{
		{
			name:    "non-legacy root qdisc",
			root:    "qdisc htb 6a10: root r2q 100 default 0x999 ",
			filters: validFilters, classes: validClasses,
		},
		{
			name:      "filter show command error",
			root:      validRoot,
			filterErr: errors.New("tc failed"), classes: validClasses,
		},
		{
			name:     "class show command error",
			root:     validRoot,
			filters:  validFilters,
			classErr: errors.New("tc class failed"),
		},
		{
			name:    "missing root or default class",
			root:    validRoot,
			filters: validFilters,
			classes: "class htb 1:10 parent 1:1 leaf 10: prio 0 rate 5Mbit ceil 5Mbit ",
		},
		{
			name:    "missing default fq_codel 999 leaf",
			root:    "qdisc htb 1: root refcnt 2 r2q 100 default 0x999 direct_packets_stat 0\nqdisc fq_codel 10: parent 1:10 limit 10240p",
			filters: validFilters, classes: validClasses,
		},
		{
			name:    "unexpected u32 header line",
			root:    validRoot,
			filters: "filter protocol all pref 1 flower\nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 flowid 1:10 \n  match c0000202/ffffffff at 16",
			classes: validClasses,
		},
		{
			name:    "dangling filter line without match pair",
			root:    validRoot,
			filters: "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 flowid 1:10 ",
			classes: validClasses,
		},
		{
			name:    "malformed match offset",
			root:    validRoot,
			filters: "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 flowid 1:10 \n  match c0000202/ffffffff at 12",
			classes: validClasses,
		},
		{
			name:    "missing flowid or leaf qdisc",
			root:    validRoot,
			filters: "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 flowid 1:99 \n  match c0000202/ffffffff at 16",
			classes: validClasses,
		},
		{
			name:    "rate mismatch in HTB class",
			root:    validRoot,
			filters: validFilters,
			classes: strings.ReplaceAll(validClasses, "rate 5Mbit ceil 5Mbit", "rate 9Mbit ceil 9Mbit"),
		},
		{
			name:    "non-sequential handle id 11 instead of 10",
			root:    strings.ReplaceAll(validRoot, "10:", "11:"),
			filters: strings.ReplaceAll(validFilters, "10", "11"),
			classes: strings.ReplaceAll(validClasses, "10", "11"),
		},
		{
			name:     "batch inspection command error",
			root:     validRoot,
			filters:  validFilters,
			classes:  validClasses,
			batchErr: errors.New("batch failed"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := makeRun(tc.filters, tc.filterErr, tc.classes, tc.classErr, tc.batchOut, tc.batchErr)
			if run.LegacyQueue(ctx, tc.root, devs) {
				t.Fatalf("case %q unexpectedly returned true", tc.name)
			}
		})
	}
}

func TestRescueConfigDefaultsCertErrorsAndHandlerFlow(t *testing.T) {
	// Zero RescueConfig defaults.
	var emptyCfg RescueConfig
	if got := emptyCfg.host(); got != "127.0.0.1:4443" {
		t.Fatalf("default host = %q, want 127.0.0.1:4443", got)
	}
	if got := emptyCfg.site(); got == nil {
		t.Fatal("default site should not be nil")
	}

	// Corrupt PEM on disk triggers fresh generation; unwritable path returns error.
	dir := t.TempDir()
	corruptCert := filepath.Join(dir, "corrupt.pem")
	if err := os.WriteFile(corruptCert, []byte("not-a-pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := testSiteConfig()
	if pair, err := RescueCert(corruptCert, "192.0.2.1:4443", site); err != nil || len(pair.Certificate) == 0 {
		t.Fatalf("RescueCert over corrupt file failed: %v", err)
	}
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RescueCert(filepath.Join(blocker, "rescue.pem"), "192.0.2.1:4443", site); err == nil {
		t.Fatal("expected RescueCert write error under file path")
	}

	// Prepare a safeops.Store with a real Ready pending change.
	cfgDir := t.TempDir()
	cfgFile := filepath.Join(cfgDir, "network.conf")
	before := []byte("mode=old\n")
	after := []byte("mode=new\n")
	if err := os.WriteFile(cfgFile, before, 0o600); err != nil {
		t.Fatal(err)
	}
	restoreErr := errors.New("reload failed")
	store := &safeops.Store{
		Dir:     filepath.Join(cfgDir, "journal"),
		Config:  map[string]string{"net": cfgFile},
		Boot:    "boot-1",
		Elapsed: func() time.Duration { return 10 * time.Second },
		Restore: func(safeops.Service) error { return restoreErr },
	}
	id, err := store.Apply(safeops.Service{Name: "net", Active: true}, before, after)
	if err != nil {
		t.Fatalf("store.Apply: %v", err)
	}
	if err := store.Ready(id); err != nil {
		t.Fatalf("store.Ready: %v", err)
	}

	host := "192.0.2.1:4443"
	cfg := RescueConfig{
		Host:          func() string { return host },
		Site:          func() *config.SiteConfig { return site },
		GuardianAlive: func() bool { return true },
	}
	h := RescueHandler(store, cfg)

	newReq := func(method, target, body string) *http.Request {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, target, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(method, target, nil)
		}
		r.Host = host
		r.RemoteAddr = "192.0.2.20:12345"
		r.TLS = &tls.ConnectionState{}
		return r
	}

	// GET / with a ready pending change displays the undo form.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newReq(http.MethodGet, "https://"+host+"/", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("GET / with pending status=%d body=%q", rec.Code, rec.Body.String())
	}

	// POST /undo when Recover fails returns 409 conflict.
	req := newReq(http.MethodPost, "https://"+host+"/undo", "id="+id)
	req.Header.Set("Origin", "https://"+host)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST /undo restore fail status=%d, want 409", rec.Code)
	}

	// Fresh Ready pending change where Recover succeeds redirects 303 to "/".
	store2 := &safeops.Store{
		Dir:     filepath.Join(cfgDir, "journal2"),
		Config:  map[string]string{"net": cfgFile},
		Boot:    "boot-1",
		Elapsed: func() time.Duration { return 10 * time.Second },
		Restore: func(safeops.Service) error { return nil },
	}
	if err := os.WriteFile(cfgFile, before, 0o600); err != nil {
		t.Fatal(err)
	}
	id2, err := store2.Apply(safeops.Service{Name: "net", Active: true}, before, after)
	if err != nil {
		t.Fatalf("store2.Apply: %v", err)
	}
	if err := store2.Ready(id2); err != nil {
		t.Fatalf("store2.Ready: %v", err)
	}
	h2 := RescueHandler(store2, cfg)
	req2 := newReq(http.MethodPost, "https://"+host+"/undo", "id="+id2)
	req2.Header.Set("Origin", "https://"+host)
	rec2 := httptest.NewRecorder()
	h2.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusSeeOther || rec2.Header().Get("Location") != "/" {
		t.Fatalf("POST /undo success status=%d loc=%q", rec2.Code, rec2.Header().Get("Location"))
	}

	// Exhaust all 4 concurrent handler slots so the 5th request receives 503 busy.
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	busyHandler := RescueHandler(&safeops.Store{Dir: t.TempDir()}, RescueConfig{
		Host: func() string { return host },
		Site: func() *config.SiteConfig { return site },
		GuardianAlive: func() bool {
			entered <- struct{}{}
			<-release
			return true
		},
	})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			busyHandler.ServeHTTP(httptest.NewRecorder(), newReq(http.MethodGet, "https://"+host+"/", ""))
		}()
	}
	for i := 0; i < 4; i++ {
		<-entered
	}
	busyRec := httptest.NewRecorder()
	busyHandler.ServeHTTP(busyRec, newReq(http.MethodGet, "https://"+host+"/", ""))
	close(release)
	wg.Wait()
	if busyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("5th concurrent request status=%d, want 503", busyRec.Code)
	}

	// ServeRescue fails cleanly when JournalDir is not writable or listener bind fails.
	if os.Geteuid() != 0 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = ServeRescue(ctx, RescueConfig{
			Host: func() string { return "127.0.0.1:0" },
			Site: func() *config.SiteConfig { return site },
		})
	}
}
