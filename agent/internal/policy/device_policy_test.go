package policy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const trialMAC = "02:00:00:00:1E:04"

var cstZone = time.FixedZone("CST", 8*3600)

func TestDeviceLinuxQueues(t *testing.T) {
	if os.Getenv("HL_POLICY_ISOLATED") != "1" {
		t.Skip("requires empty network namespace and br-lan/hl-lab veth pair")
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 3 {
		t.Fatal("expected an isolated veth pair and loopback", err)
	}
	for _, it := range ifaces {
		if it.Name != "lo" && it.Name != "hl-lab" && it.Name != "br-lan" {
			t.Fatal("unexpected interface")
		}
	}
	ctx := context.Background()
	run := DeviceCommand(RunDeviceCommand)
	defer run.Download(ctx, nil, nil, false)
	defer run.Uplink(ctx, DevicePlan{})
	p := DevicePlan{Down: map[string]int{trialMAC: 2}, Up: map[string]int{trialMAC: 1}, Blocked: []string{"02:00:00:00:00:11"}, Until: map[string]int64{"02:00:00:00:00:11": time.Now().Unix() + 3}}
	if err := run.Uplink(ctx, p); err != nil {
		t.Fatal(err)
	}
	const legacy = `qdisc add dev br-lan root handle 1: htb default 999 r2q 100
class add dev br-lan parent 1: classid 1:1 htb rate 2500mbit ceil 2500mbit quantum 60000
class add dev br-lan parent 1:1 classid 1:999 htb rate 2500mbit ceil 2500mbit quantum 60000
qdisc add dev br-lan parent 1:999 handle 999: fq_codel
class add dev br-lan parent 1:1 classid 1:10 htb rate 1mbit ceil 1mbit
qdisc add dev br-lan parent 1:10 handle 10: fq_codel
filter add dev br-lan protocol ip parent 1: prio 1 handle 800::10 u32 match ip dst 192.0.2.2/32 flowid 1:10
`
	if _, err := run(ctx, legacy, "tc", "-batch", "-"); err != nil {
		t.Fatal(err)
	}
	old := map[string]DevicePolicyRecord{trialMAC: {MAC: trialMAC, Enabled: true, DownMbps: 1, IP: "192.0.2.2"}}
	if err := run.Download(ctx, p.Down, old, false); err != nil {
		t.Fatal(err)
	}
	if err := run.CheckDownload(ctx, p.Down); err != nil {
		t.Fatal(err)
	}
	send := func(dst string, n int) {
		c, err := net.DialTimeout("udp4", dst+":30000", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		payload := make([]byte, 1000)
		for i := 0; i < n; i++ {
			if _, err = c.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
	}
	send("192.0.2.2", 12)
	send("198.51.100.2", 256)
	time.Sleep(170 * time.Millisecond)
	tc, _ := run(ctx, "", "tc", "-s", "class", "show", "dev", "br-lan", "classid", "6a10:10")
	if !regexp.MustCompile(`Sent [1-9][0-9]* bytes`).MatchString(tc) {
		t.Fatal("downstream class missed", tc)
	}
	table, _ := run(ctx, "", "nft", "list", "table", "inet", PolicyTable)
	if !regexp.MustCompile(`limit rate over .*counter packets [1-9]`).MatchString(table) {
		t.Fatal("uplink bucket missed", table)
	}
	p.Up = nil
	p.Blocked = []string{trialMAC}
	p.Until = map[string]int64{trialMAC: time.Now().Unix() + 3}
	if err := run.Uplink(ctx, p); err != nil {
		t.Fatal(err)
	}
	send("198.51.100.2", 2)
	time.Sleep(50 * time.Millisecond)
	table, _ = run(ctx, "", "nft", "list", "table", "inet", PolicyTable)
	if !strings.Contains(table, "@curfew counter packets 2 ") {
		t.Fatal("curfew did not match", table)
	}
	time.Sleep(3300 * time.Millisecond)
	table, err = run(ctx, "", "nft", "list", "table", "inet", PolicyTable)
	if err != nil || strings.Contains(table, p.Blocked[0]) {
		t.Fatalf("curfew expiry: %s %v", table, err)
	}
	if err := run.Uplink(ctx, DevicePlan{}); err != nil {
		t.Fatal(err)
	}
	if err := run.Download(ctx, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, "", "tc", "qdisc", "add", "dev", "br-lan", "root", "handle", "6a10:", "htb", "default", "999", "r2q", "100"); err != nil {
		t.Fatal(err)
	}
	if err := run.Download(ctx, nil, nil, false); err != nil {
		t.Fatal("unable to remove interrupted root", err)
	}
	root, err := run(ctx, "", "tc", "qdisc", "show", "dev", "br-lan")
	if err != nil || strings.Contains(root, "htb") {
		t.Fatal(fmt.Sprint(err, root))
	}
}

func TestDevicePolicyCalendarQuotaAndLegacy(t *testing.T) {
	now := time.Date(2026, 12, 14, 22, 45, 0, 0, cstZone)
	d := DevicePolicyRecord{MAC: trialMAC, DownMbps: 20, UpMbps: 3, Enabled: true, ScheduleEnabled: true, WeeklyMask: []uint32{1 << 22, 0, 0, 0, 0, 0, 1 << 23}, DailyQuotaGB: 0.5, QuotaAction: "block"}
	used := map[string]int64{trialMAC: 500000000}
	check := func(at time.Time, state string, down, up int) DeviceRuntime {
		t.Helper()
		p := PlanDevices(map[string]DevicePolicyRecord{trialMAC: d}, testTopology(), at, used)
		r := p.Status[trialMAC]
		if r.State != state || p.Down[trialMAC] != down || p.Up[trialMAC] != up || (len(p.Blocked) > 0) != (state == "scheduled" || state == "quota-block") {
			t.Fatalf("at %v got %+v want %s %d/%d", at, p, state, down, up)
		}
		return r
	}
	if !check(now, "ready", 20, 0).Legacy {
		t.Fatal("unconfirmed settings need confirmation")
	}
	d.PolicyVersion = DeviceVersion
	check(now, "scheduled", 0, 0)
	check(now.Add(time.Hour), "quota-block", 0, 0)
	check(now.Add(-23*time.Hour), "scheduled", 0, 0)
	d.QuotaAction = "throttle_1m"
	check(now.Add(time.Hour), "quota-limit", 1, 1)
	d.OverrideUntil = now.Add(time.Minute).Unix()
	check(now, "override", 0, 0)
	check(now.Add(time.Minute), "scheduled", 0, 0)
	used[trialMAC]--
	check(now.Add(time.Hour), "ready", 20, 3)
	used = nil
	if !check(now.Add(time.Hour), "ready", 20, 3).QuotaUnknown {
		t.Fatal("missing data treated as zero usage")
	}
	d.Enabled = false
	check(now, "inactive", 0, 0)
	d = DevicePolicyRecord{ScheduleEnabled: true, WeekdayStart: "22:30", WeekdayEnd: "07:00", WeekendStart: "23:30", WeekendEnd: "08:00"}
	if !ScheduledAt(d, now) || ScheduledAt(d, now.Add(-16*time.Minute)) || ScheduledAt(d, now.Add(-24*time.Hour)) || !ScheduledAt(d, now.Add(8*time.Hour)) {
		t.Fatal("overnight schedule")
	}
}

func TestDevicePolicyRejectInvalidAndPreserveForeignQueue(t *testing.T) {
	for _, d := range []DevicePolicyRecord{{UpMbps: 2501}, {WeeklyMask: []uint32{1}}, {ScheduleEnabled: true}, {QuotaAction: "wrong"}, {DailyQuotaGB: -1}, {AppBlocks: []string{"gaming"}}} {
		d.MAC = trialMAC
		if ValidateDevice(&d, testTopology()) == nil {
			t.Fatal(d)
		}
	}
	if own, err := DeviceRoot("qdisc cake 1: root refcnt 2", false); own || err == nil {
		t.Fatal("foreign queue")
	}
	if own, err := DeviceRoot("qdisc htb 1: root refcnt 2 r2q 100 default 0x999 direct_packets_stat 0", false); own || err == nil {
		t.Fatal("unverified legacy queue")
	}
}

func TestDevicePolicyLegacyQueueSafety(t *testing.T) {
	const root = "qdisc htb 1: root refcnt 2 r2q 100 default 0x999 direct_packets_stat 0\nqdisc fq_codel 10: parent 1:10 limit 10240p\nqdisc fq_codel 999: parent 1:999 limit 10240p"
	const classes = "class htb 1:10 parent 1:1 leaf 10: prio 0 rate 1Mbit ceil 1Mbit burst 1600b\nclass htb 1:999 parent 1:1 leaf 999: prio 0 rate 2500Mbit ceil 2500Mbit burst 1600b\nclass htb 1:1 root rate 2500Mbit ceil 2500Mbit burst 1600b"
	const filters = "filter protocol ip pref 1 u32 chain 0 \nfilter protocol ip pref 1 u32 chain 0 fh 800: ht divisor 1 \nfilter protocol ip pref 1 u32 chain 0 fh 800::10 order 16 key ht 800 bkt 0 flowid 1:10 not_in_hw\n  match c0000202/ffffffff at 16"
	ctx := context.Background()
	deleted := false
	f := filters
	htbClasses := classes
	foreignChild := false
	var run DeviceCommand = func(_ context.Context, _ string, _ string, args ...string) (string, error) {
		switch args[0] + " " + args[1] {
		case "qdisc show":
			if deleted {
				return "qdisc noqueue 0: root ", nil
			}
			return root, nil
		case "filter show":
			return f, nil
		case "class show":
			if strings.Join(args, " ") == "class show dev br-lan parent 1:" {
				return htbClasses, nil
			}
			return htbClasses + "\nclass fq_codel 10:2ea parent 10: \nclass fq_codel 999:1f2 parent 999: ", nil
		case "-batch -":
			if foreignChild {
				return "filter protocol all pref 1 flower", nil
			}
		case "qdisc del":
			deleted = true
		}
		return "", nil
	}
	d := map[string]DevicePolicyRecord{trialMAC: {MAC: trialMAC, Enabled: true, DownMbps: 1, IP: "192.0.2.2"}}
	if !run.LegacyQueue(ctx, root, d) {
		t.Fatal("active fq_codel flows must not block migration")
	}
	htbClasses += "\nclass htb 1:12 parent 1:1 rate 2Mbit ceil 2Mbit"
	if run.LegacyQueue(ctx, root, d) {
		t.Fatal("unexpected HTB class must block migration")
	}
	htbClasses = classes
	if run.LegacyQueue(ctx, root, nil) || run.LegacyQueue(ctx, root+"\nqdisc fq_codel 11: parent 1:11 ", d) {
		t.Fatal("adopted foreign tree")
	}
	if err := run.Download(ctx, nil, nil, false); err != nil || deleted {
		t.Fatalf("idle service touched a foreign qdisc %v", err)
	}
	f = strings.ReplaceAll(filters, "c0000202", "c0000203")
	if err := run.Download(ctx, map[string]int{trialMAC: 1}, d, false); err == nil || deleted {
		t.Fatal("removed unrelated target")
	}
	f = filters
	foreignChild = true
	if err := run.Download(ctx, nil, d, false); err == nil || deleted {
		t.Fatal("removed another administrator's sub-filter")
	}
}

func TestDevicePolicyForeignRootWinsRace(t *testing.T) {
	var run DeviceCommand = func(_ context.Context, input, bin string, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "qdisc show dev br-lan":
			return "qdisc noqueue 0: root ", nil
		case "qdisc add dev br-lan root handle 6a10: htb default 999 r2q 100":
			return "", errors.New("already exists")
		default:
			t.Fatalf("attempted to change another administrator's queue %s %v %s", bin, args, input)
		}
		return "", nil
	}
	if err := run.Download(context.Background(), map[string]int{trialMAC: 1}, nil, false); err == nil {
		t.Fatal("foreign root accepted")
	}
}

func TestDevicePolicyRecognizesOnlyItsInterruptedRoot(t *testing.T) {
	const line = "qdisc htb 6a10: root refcnt 2 r2q 100 default 0xa222 direct_packets_stat 0"
	if !MatchesDeviceRoot(line, line, "a222") || MatchesDeviceRoot(line, line, "") || MatchesDeviceRoot(line, line, "a221") || MatchesDeviceRoot(line+"\nqdisc fq_codel 10: parent 6a10:10 limit 50", line, "a222") {
		t.Fatal("could not distinguish reserved id from another root")
	}
}
