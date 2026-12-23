package policy

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

// Faults injected between two steps of a control change. Each test names the
// review finding it keeps closed.

var errDisk = errors.New("read-only file system")

func deadDisk(c *ControlPlane) {
	c.writeFile = func(string, []byte) error { return errDisk }
}

func rescueViewOf(c *ControlPlane) View {
	if v := c.view.Load(); v != nil {
		return *v
	}
	return View{}
}

func rescueSender(t *testing.T, c *ControlPlane) (string, func(method, path, origin string) *httptest.ResponseRecorder) {
	t.Helper()
	site := testSiteConfig()
	host := site.RescueAddr()
	rescueCtl.Store(c)
	t.Cleanup(func() { rescueCtl.Store(nil) })
	handle := RescueHandler(
		&safeops.Store{Dir: t.TempDir(), Boot: "sim", Config: map[string]string{}, Elapsed: func() time.Duration { return time.Second }},
		RescueConfig{Host: func() string { return host }, Site: func() *config.SiteConfig { return site }},
	)
	return host, func(method, path, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Host, r.TLS, r.RemoteAddr = host, &tls.ConnectionState{}, "192.0.2.7:4321"
		r.Header.Set("Origin", origin)
		rr := httptest.NewRecorder()
		handle.ServeHTTP(rr, r)
		return rr
	}
}

func TestRescueKillSwitch(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	if err := c.Restrict(context.Background(), Operator{IP: "127.0.0.1"}, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	host, send := rescueSender(t, c)
	if page := send("GET", "/", ""); page.Code != 200 || !strings.Contains(page.Body.String(), `action="/clear"`) || !strings.Contains(page.Body.String(), "受限设备 1 台") {
		t.Fatal("rescue page must offer the kill switch", page.Code)
	}
	if send("POST", "/clear", "").Code != 403 || !strings.Contains(k.last(), "hook forward") {
		t.Fatal("cross-origin clear accepted")
	}
	if send("POST", "/clear", "https://"+host).Code != 303 || strings.Contains(k.last(), "hook forward") || !strings.Contains(k.last(), "ether saddr @guard") {
		t.Fatal("rescue clear")
	}
	if page := send("GET", "/", ""); strings.Contains(page.Body.String(), `action="/clear"`) {
		t.Fatal("button remains after clearing")
	}
}

func TestClearLiftsKernelWhenDiskIsDead(t *testing.T) {
	c, k, _, aud := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if c.Restrict(ctx, op, tKid, ModePause, 0) != nil || c.Restrict(ctx, op, tCamera, ModeLAN, 900) != nil {
		t.Fatal("setup")
	}
	before, _ := os.ReadFile(c.path)
	deadDisk(c)
	host, send := rescueSender(t, c)
	if rr := send("POST", "/clear", "https://"+host); rr.Code != 303 {
		t.Fatal("a dead disk stopped the kill switch", rr.Code, rr.Body.String())
	}
	s := k.last()
	if strings.Contains(s, "hook forward") || strings.Contains(s, "hook prerouting") || strings.Contains(s, "set paused") || !strings.Contains(s, "ether saddr @guard") {
		t.Fatalf("kernel still limits devices:\n%s", s)
	}
	st := c.Status(op)
	for _, d := range st.Devices {
		if d.Mode != "guard" {
			t.Fatalf("memory lists a limit the kernel dropped: %+v", d)
		}
	}
	if st.Error != UnsavedLift {
		t.Fatalf("unsaved clear not reported: %q", st.Error)
	}
	if after, _ := os.ReadFile(c.path); string(after) != string(before) {
		t.Fatal("test disk was written")
	}
	page := send("GET", "/", "").Body.String()
	if !strings.Contains(page, "重启后可能恢复旧限制") || !strings.Contains(page, `action="/clear"`) {
		t.Fatalf("rescue page must report the unsaved clear and keep a retry:\n%s", page)
	}
	if !strings.Contains(aud.text(), "救援入口清空全部设备限制") {
		t.Fatal("rescue clear not audited")
	}
	c.writeFile = nil
	if saved, err := c.Clear(ctx); err != nil || !saved {
		t.Fatal(saved, err)
	}
	if st = c.Status(op); st.Error != "" {
		t.Fatalf("warning must clear once a restart is safe: %q", st.Error)
	}
	if n, _ := reloadControl(c, "boot-1"); len(n.St.Entries) != 0 {
		t.Fatalf("restart restored old limits: %+v", n.St.Entries)
	}
	if strings.Contains(send("GET", "/", "").Body.String(), `action="/clear"`) {
		t.Fatal("button remains after a saved clear")
	}
}

func TestClearUnconfirmedKeepsStateAndRetry(t *testing.T) {
	c, k, _, aud := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	host, send := rescueSender(t, c)
	k.set(func(k *fakeKernel) { k.fail, k.failDelete = true, true })
	if rr := send("POST", "/clear", "https://"+host); rr.Code != 409 || strings.Contains(rr.Body.String(), "放行") {
		t.Fatal("an unconfirmed clear reported success", rr.Code, rr.Body.String())
	}
	st := c.Status(op)
	if len(st.Devices) != 1 || st.Devices[0].Mode != ModePause || st.Error != ErrKernel.Error() {
		t.Fatalf("memory must not show a clear the kernel did not confirm: %+v", st)
	}
	page := send("GET", "/", "").Body.String()
	if !strings.Contains(page, "设备限制状态未知") || !strings.Contains(page, `action="/clear"`) {
		t.Fatalf("rescue page lost its retry:\n%s", page)
	}
	if log := aud.text(); strings.Contains(log, "已放行全部设备") || !strings.Contains(log, "内核状态未知") {
		t.Fatalf("audit claims an unconfirmed release:\n%s", log)
	}
	k.set(func(k *fakeKernel) { k.failDelete, k.failList = true, true })
	if _, err := c.Clear(ctx); !errors.Is(err, ErrKernel) {
		t.Fatal(err)
	}
	k.set(func(k *fakeKernel) { k.failDelete, k.failList = false, false })
	saved, err := c.Clear(ctx)
	if !errors.Is(err, ErrGuardLost) || !saved || k.present() {
		t.Fatal(saved, err)
	}
	if st = c.Status(op); len(st.Devices) != 0 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if strings.Contains(send("GET", "/", "").Body.String(), `action="/clear"`) {
		t.Fatal("button remains after a confirmed removal")
	}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err == nil || !strings.Contains(err.Error(), "原有状态未变") {
		t.Fatal(err)
	}
	if st = c.Status(op); len(st.Devices) != 0 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
}

func TestTimedLimitExpiringDuringWriteIsNotPermanent(t *testing.T) {
	c, k, up, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if c.Restrict(ctx, op, tKid, ModePause, 900) != nil || c.Restrict(ctx, op, tCamera, ModeLAN, 0) != nil || c.Emergency(ctx, op, tCamera) != nil {
		t.Fatal("setup")
	}
	if !strings.Contains(setBody(k.last(), "emergency"), "02:00:00:00:02:03 timeout 3600s") {
		t.Fatal("setup: exemption not loaded")
	}
	c.writeFile = func(path string, b []byte) error {
		up.add(3601 * time.Second)
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(ctx, op, tTV, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	s := k.last()
	if strings.Contains(s, "02:00:00:00:02:01") {
		t.Fatalf("expired pause reached the kernel:\n%s", s)
	}
	if strings.Contains(setBody(s, "emergency"), "02:00:00:00:02:03") {
		t.Fatalf("expired exemption reached the kernel:\n%s", s)
	}
	if got := setBody(s, "paused"); !strings.Contains(got, "elements = { 02:00:00:00:02:05 }") {
		t.Fatalf("permanent pause must stay permanent:\n%s", got)
	}
	if got := setBody(s, "lanonly"); !strings.Contains(got, "elements = { 02:00:00:00:02:03 }") {
		t.Fatalf("permanent limit lost:\n%s", got)
	}
	st := c.Status(op)
	if len(st.Devices) != 2 || st.Devices[0].MAC != tCamera || st.Devices[0].EmergencySec != 0 || st.Devices[1].MAC != tTV || st.Devices[1].RemainingSec != 0 {
		t.Fatalf("%+v", st.Devices)
	}
	c.writeFile = nil
	if err := c.Restrict(ctx, op, tKid, ModePause, 900); err != nil {
		t.Fatal(err)
	}
	up.add(899*time.Second + time.Millisecond)
	if err := c.Release(ctx, op, tTV); err != nil || !strings.Contains(k.last(), "02:00:00:00:02:01 timeout 1s") {
		t.Fatalf("%v\n%s", err, k.last())
	}
	up.add(time.Second)
	if err := c.Release(ctx, op, tTV); err != nil || strings.Contains(k.last(), "02:00:00:00:02:01") {
		t.Fatalf("%v\n%s", err, k.last())
	}
	topo := testTopology()
	got := topo.Elems([]Elem{{MAC: tKid}, {MAC: tCamera, Timeout: -3}, {MAC: tTV, Timeout: 5}, {MAC: "02:00:00:00:02:06", Permanent: true}}, "")
	if strings.Join(got, "|") != "02:00:00:00:02:05 timeout 5s|02:00:00:00:02:06" {
		t.Fatalf("%v", got)
	}
	if rs := Rules(Persist{Entries: []Entry{{MAC: tKid, Mode: ModePause, Deadline: 5}}, Emergency: []Timed{{MAC: tKid}}}, 5); rs.Paused[0].Permanent || rs.Paused[0].Timeout > 0 || rs.Emergency[0].Permanent || rs.Emergency[0].Timeout > 0 {
		t.Fatalf("a spent deadline was rendered live: %+v", rs)
	}
}

func TestFailedLoadWithFailedRemovalIsUnknown(t *testing.T) {
	c, k, _, aud := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tCamera, ModeLAN, 0); err != nil {
		t.Fatal(err)
	}
	k.set(func(k *fakeKernel) { k.fail, k.failDelete = true, true })
	err := c.Restrict(ctx, op, tKid, ModePause, 0)
	if !errors.Is(err, ErrKernel) || strings.Contains(err.Error(), "放行") {
		t.Fatal("unconfirmed removal reported as a release:", err)
	}
	st := c.Status(op)
	if st.Error != ErrKernel.Error() || len(st.Devices) != 1 || st.Devices[0].MAC != tCamera {
		t.Fatalf("%+v", st)
	}
	if v := rescueViewOf(c); !v.Unknown || v.Limits != 1 {
		t.Fatalf("%+v", v)
	}
	if log := aud.text(); strings.Contains(log, "已放行全部设备") || !strings.Contains(log, "内核状态未知") {
		t.Fatalf("audit:\n%s", log)
	}
	if n, _ := reloadControl(c, "boot-1"); len(n.St.Entries) != 1 || n.St.Entries[0].MAC != tCamera {
		t.Fatalf("%+v", n.St.Entries)
	}
	k2 := &fakeKernel{table: true, fail: true, failDelete: true}
	deps := c.deps
	deps.Runner = k2.runner()
	n := NewControlPlane(deps)
	n.Devices = c.Devices
	n.Load()
	n.Restore()
	if n.Status(op).Error != ErrKernel.Error() {
		t.Fatal("startup must not assume a clean kernel")
	}
	if err := os.Remove(c.path); err != nil {
		t.Fatal(err)
	}
	k3 := &fakeKernel{table: true}
	deps.Runner = k3.runner()
	n = NewControlPlane(deps)
	n.Devices = c.Devices
	n.Load()
	n.Restore()
	if k3.present() || k3.loads() != 0 || n.Status(op).Error != "" {
		t.Fatal("idle gateway must carry no control table")
	}
}

func TestStatusNotBlockedByRunningKernelCommand(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	k.set(func(k *fakeKernel) {
		k.onLoad = func(string) {
			k.set(func(k *fakeKernel) { k.onLoad = nil })
			close(entered)
			<-release
		}
	})
	stuck := make(chan error, 1)
	go func() { stuck <- c.Restrict(ctx, op, tCamera, ModeLAN, 0) }()
	<-entered

	read := make(chan Status, 1)
	go func() { read <- c.Status(op) }()
	select {
	case st := <-read:
		if len(st.Devices) != 1 || st.Devices[0].MAC != tKid {
			t.Fatalf("status must show the last confirmed state: %+v", st.Devices)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("status waited for nft")
	}
	_, send := rescueSender(t, c)
	page := make(chan string, 1)
	go func() { page <- send("GET", "/", "").Body.String() }()
	select {
	case body := <-page:
		if !strings.Contains(body, "受限设备 1 台") {
			t.Fatal(body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("rescue page waited for nft")
	}
	if _, err := c.Issue("clear", "", "192.0.2.50"); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if err := c.Release(short, op, tKid); !errors.Is(err, ErrBusy) {
		t.Fatal("second writer did not wait:", err)
	}
	if _, err := c.Clear(short); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if k.loads() != 1 {
		t.Fatal("writers interleaved")
	}
	close(release)
	if err := <-stuck; err != nil {
		t.Fatal(err)
	}
	if st := c.Status(op); len(st.Devices) != 2 {
		t.Fatalf("%+v", st.Devices)
	}
}

func TestInterruptedRestrictionIsNotReplayed(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tCamera, ModeLAN, 0); err != nil {
		t.Fatal(err)
	}
	applied, _ := os.ReadFile(c.path)
	if !strings.Contains(string(applied), `"phase":"confirmed"`) {
		t.Fatalf("an applied limit is still marked pending: %s", applied)
	}
	var crash []byte
	k.set(func(k *fakeKernel) { k.onLoad = func(string) { crash, _ = os.ReadFile(c.path) } })
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(crash), `"mac":"`+tKid+`","mode":"pause","since":`) || strings.Count(string(crash), `"phase":"pending"`) != 1 {
		t.Fatalf("record before the load must mark the new limit pending: %s", crash)
	}
	if err := os.WriteFile(c.path, crash, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, boot := range []string{"boot-1", "boot-2"} {
		n, nk := reloadControl(c, boot)
		if len(n.St.Entries) != 1 || n.St.Entries[0].MAC != tCamera || strings.Contains(nk.last(), "02:00:00:00:02:01") || !strings.Contains(nk.last(), "set lanonly") {
			t.Fatalf("%s: interrupted limit replayed: %+v\n%s", boot, n.St.Entries, nk.last())
		}
	}
	k.set(func(k *fakeKernel) { k.onLoad = func(string) { crash, _ = os.ReadFile(c.path) } })
	if err := c.Restrict(ctx, op, tCamera, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	k.set(func(k *fakeKernel) { k.onLoad = nil })
	done, _ := os.ReadFile(c.path)
	_ = os.WriteFile(c.path, crash, 0o600)
	if n, _ := reloadControl(c, "boot-1"); len(n.St.Entries) != 1 || n.St.Entries[0].MAC != tKid {
		t.Fatalf("%+v", n.St.Entries)
	}
	_ = os.WriteFile(c.path, done, 0o600)
	if n, nk := reloadControl(c, "boot-2"); len(n.St.Entries) != 2 || !strings.Contains(setBody(nk.last(), "paused"), "02:00:00:00:02:01, 02:00:00:00:02:03") {
		t.Fatalf("confirmed limits must survive: %+v", n.St.Entries)
	}
	loads := k.loads()
	deadDisk(c)
	if err := c.Restrict(ctx, op, tTV, ModePause, 0); err == nil || k.loads() != loads {
		t.Fatal("limit loaded without a record", err)
	}
	if st := c.Status(op); len(st.Devices) != 2 {
		t.Fatalf("%+v", st.Devices)
	}
	if err := c.Release(ctx, op, tKid); err != nil || strings.Contains(k.last(), "02:00:00:00:02:01") {
		t.Fatal(err)
	}
	if st := c.Status(op); len(st.Devices) != 1 || st.Error != UnsavedLift {
		t.Fatalf("%+v", st)
	}
	writes := 0
	c.writeFile = func(path string, b []byte) error {
		if writes++; writes > 1 {
			return errDisk
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(ctx, op, tTV, ModePause, 0); err == nil {
		t.Fatal("an unconfirmed operation was accepted")
	}
	if st := c.Status(op); len(st.Devices) != 1 || st.Error == "" || strings.Contains(k.last(), strings.ToLower(tTV)) {
		t.Fatalf("%+v", st)
	}
	if n, _ := reloadControl(c, "boot-1"); len(n.St.Entries) != 1 || n.St.Entries[0].MAC != tCamera {
		t.Fatalf("%+v", n.St.Entries)
	}
}

func TestNewDevicesFoundWithoutStatusReads(t *testing.T) {
	c, k, _, aud := testControl(t, true)
	kid := model.ClientTelemetry{MAC: tKid, IP: "192.0.2.77", Online: true, Hostname: "kid"}
	if c.Status(Operator{}); c.Devices.Seeded {
		t.Fatal("reading the status must not set the baseline")
	}
	c.ObserveDevices(nil)
	c.ObserveDevices(nil)
	if c.Devices.Seeded || len(c.Devices.Known) != 0 {
		t.Fatal("an empty cold-start sample must not freeze the baseline")
	}
	c.ObserveDevices([]model.ClientTelemetry{kid})
	if got := c.Devices.Notices(); len(got) != 0 || !c.Devices.Seeded {
		t.Fatal("devices present at first run are the baseline", got)
	}
	c.ObserveDevices([]model.ClientTelemetry{kid,
		{MAC: "02:00:00:00:03:09", IP: "192.0.2.90", Online: true, Hostname: "iPhone", SSID: "Home"},
		{MAC: "02:00:aa:bb:cc:07", IP: "192.0.2.3", Online: true, Hostname: "mesh"},
		{MAC: "02:00:00:00:02:10", IP: "192.0.2.10", Online: true, FixedIP: true, Hostname: "nas"},
		{MAC: "02:00:00:00:02:11", IP: "192.0.2.11", Online: false, Hostname: "asleep"}})
	c.ObserveDevices([]model.ClientTelemetry{kid})
	c.ObserveDevices([]model.ClientTelemetry{kid, {MAC: "02:00:00:00:03:09", IP: "192.0.2.90", Online: true, Hostname: "iPhone"}})
	got := c.Status(Operator{}).NewDevices
	if len(got) != 1 || got[0].MAC != "02:00:00:00:03:09" || !got[0].RandomMAC || got[0].SSID != "Home" || got[0].FirstSeen == 0 {
		t.Fatalf("%+v", got)
	}
	if n := strings.Count(aud.text(), "发现陌生设备"); n != 1 {
		t.Fatalf("announced %d times", n)
	}
	if k.loads() != 0 || len(c.St.Entries) != 0 {
		t.Fatal("discovery must never restrict a device")
	}
	book := NewDeviceBookAt(c.Devices.Path())
	if got := book.Notices(); len(got) != 1 || got[0].MAC != "02:00:00:00:03:09" {
		t.Fatalf("pending notice not kept: %+v", got)
	}
	var crowd []model.ClientTelemetry
	for i := 0; i < MaxNotices+5; i++ {
		crowd = append(crowd, model.ClientTelemetry{MAC: "02:00:00:00:04:" + string("0123456789ABCDEF"[i/16]) + string("0123456789ABCDEF"[i%16]), Online: true})
	}
	c.ObserveDevices(crowd)
	if got := c.Devices.Notices(); len(got) != MaxNotices {
		t.Fatalf("pending notices are unbounded: %d", len(got))
	}
	stamp, _ := os.Stat(c.Devices.Path())
	if err := os.Chtimes(c.Devices.Path(), time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	c.ObserveDevices(crowd)
	if now, _ := os.Stat(c.Devices.Path()); now.ModTime().Unix() != 1 || stamp == nil {
		t.Fatal("a full list rewrote the file on a sample with nothing new")
	}
	if n := strings.Count(aud.text(), "发现陌生设备"); n != 1+len(crowd) {
		t.Fatalf("each address is announced once, got %d", n)
	}
	if err := c.Devices.Trust("02:00:00:00:04:00", ""); err != nil {
		t.Fatal(err)
	}
	c.ObserveDevices(crowd)
	left := c.Devices.Notices()
	if len(left) != MaxNotices {
		t.Fatalf("%d", len(left))
	}
	for _, n := range left {
		if n.MAC == "02:00:00:00:04:00" {
			t.Fatal("trusted device still reported")
		}
	}
	(*ControlPlane)(nil).ObserveDevices(crowd)
}
