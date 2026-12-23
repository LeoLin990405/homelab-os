package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/ops"
)

func TestTimelineCutsBetweenTimestamps(t *testing.T) {
	at := func(ts ...int64) (out []timelineEntry) {
		for i, v := range ts {
			out = append(out, timelineEntry{ID: fmt.Sprint(i), Ts: v})
		}
		return out
	}
	for name, c := range map[string]struct {
		in            []timelineEntry
		limit         int
		older, unread int64
		wantLen       int
		wantNext      int64
	}{
		"fits":                    {at(9, 8, 7), 5, 0, 0, 3, 0},
		"shared second moves on":  {at(9, 8, 8, 7), 2, 0, 0, 1, 8},
		"one second fills a page": {at(9, 9, 9, 7), 2, 0, 0, 3, 8},
		"a source had more":       {at(9, 8, 7), 5, 8, 0, 1, 8},
		"unread day, some found":  {at(9, 8, 3), 5, 0, 5, 2, 5},
		"unread day, none found":  {at(3), 5, 0, 5, 0, 5},
	} {
		got, next := cutTimelinePage(c.in, c.limit, c.older, c.unread)
		if len(got) != c.wantLen || next != c.wantNext {
			t.Errorf("%s: %d entries, next %d", name, len(got), next)
		}
	}
}

func TestTimelineSameMillisecondAuditAndReadBudget(t *testing.T) {
	a, _, mux := toolAgent(t)
	l := a.toolbox().audit
	at := time.Now().Add(-time.Hour)
	l.now = func() time.Time { return at }
	for i := 0; i < 3; i++ {
		a.recordAudit("wan", "info", fmt.Sprintf("虚构 %d", i), nil)
	}
	drainAudit(a)
	// Five earlier days of 7 MiB each; only the oldest names the device.
	pad := strings.Repeat("x", 60000)
	const mac = "02:00:00:00:03:01"
	for day := 1; day <= 5; day++ {
		ts := time.Now().Add(-time.Duration(day) * 24 * time.Hour)
		var b strings.Builder
		for i := 0; b.Len() < 7<<20; i++ {
			fmt.Fprintf(&b, `{"id":"%013d-%06d","ts":%d,"category":"disk","level":"info","summary":"%s"}`+"\n", ts.UnixMilli(), i, ts.UnixMilli(), pad)
		}
		if day == 5 {
			fmt.Fprintf(&b, `{"id":"%013d-999999","ts":%d,"category":"device","level":"info","summary":"目标","fields":{"target":"%s"}}`+"\n", ts.UnixMilli(), ts.UnixMilli(), mac)
		}
		if err := os.WriteFile(filepath.Join(l.dir, "audit-"+ops.AuditDay(ts.UnixMilli())+".jsonl"), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	walk := func(query string) (found int) {
		until := ""
		for n := 0; n < 10; n++ {
			var p timelinePage
			rr := call(mux, "GET", "/api/v1/timeline?"+query+until, "", "")
			if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &p) != nil {
				t.Fatal(rr.Code)
			}
			if found += len(p.Entries); p.Next == 0 {
				return found
			}
			until = fmt.Sprintf("&until=%d", p.Next)
		}
		t.Fatal("never ends")
		return 0
	}
	if n := walk(fmt.Sprintf("limit=2&since=%d", at.UnixMilli())); n != 3 {
		t.Fatalf("same millisecond: %d of 3", n)
	}
	if n := walk(fmt.Sprintf("mac=%s&since=%d", mac, time.Now().Add(-6*24*time.Hour).UnixMilli())); n != 1 {
		t.Fatalf("behind the read budget: %d of 1", n)
	}
}

func TestTimelineMergesPagesAndFilters(t *testing.T) {
	a, dir, mux := toolAgent(t)
	_ = dir
	a.sub.audit = NewClientAuditStoreWithMode(t.TempDir(), true)
	base := time.Now().Add(-2 * time.Hour).Unix()
	const phone, tv = "02:00:00:00:02:01", "02:00:00:00:02:02"
	s := a.sub.audit
	s.mu.Lock()
	for i := int64(0); i < 6; i++ {
		mac := phone
		if i%2 == 1 {
			mac = tv
		}
		// Pairs share a second, so a page must never end between them.
		s.events = append(s.events, ClientEvent{Ts: base + i/2*60, MAC: mac, Name: "虚构设备", Kind: "online"})
	}
	s.mu.Unlock()
	l := a.toolbox().audit
	for i, f := range []map[string]string{{"target": "节点甲"}, {"target": "02:00:00:00:02:01"}} {
		at := time.Unix(base+int64(i)*60+30, 0)
		l.now = func() time.Time { return at }
		a.recordAudit([]string{"autopilot", "device"}[i], "notice", "虚构事件", f)
		drainAudit(a)
	}
	get := func(query string) (p timelinePage) {
		t.Helper()
		rr := call(mux, "GET", "/api/v1/timeline?"+query, "", "")
		if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &p) != nil {
			t.Fatal(query, rr.Code, rr.Body.String())
		}
		return p
	}
	all := get("")
	if len(all.Entries) != 8 || all.Next != 0 || all.DevicesSince != 0 {
		t.Fatalf("%+v", all)
	}
	// Every page size walks the same list, without gaps or repeats.
	for limit := 1; limit <= 9; limit++ {
		seen, until := []string{}, ""
		for n := 0; ; n++ {
			if n > 20 {
				t.Fatalf("limit %d never ends", limit)
			}
			p := get(fmt.Sprintf("limit=%d%s", limit, until))
			for _, e := range p.Entries {
				seen = append(seen, e.ID)
			}
			if p.Next == 0 {
				break
			}
			until = fmt.Sprintf("&until=%d", p.Next)
		}
		if len(seen) != len(all.Entries) {
			t.Fatalf("limit %d saw %v", limit, seen)
		}
		for i, e := range all.Entries {
			if seen[i] != e.ID {
				t.Fatalf("limit %d order differs at %d: %v", limit, i, seen)
			}
		}
	}
	one := get("mac=02-00-00-00-02-01")
	if len(one.Entries) != 4 {
		t.Fatalf("one device: %+v", one.Entries)
	}
	for _, e := range one.Entries {
		if e.Client != nil && e.Client.MAC != phone || e.Audit != nil && e.Audit.Category != "device" {
			t.Fatalf("foreign entry %+v", e)
		}
	}
	for _, bad := range []string{"mac=nope", "since=x", "until=-1", fmt.Sprintf("since=%d&until=%d", base*1000+9000, base*1000)} {
		if rr := call(mux, "GET", "/api/v1/timeline?"+bad, "", ""); rr.Code != 400 {
			t.Fatalf("%s: %d", bad, rr.Code)
		}
	}
	if rr := call(mux, "POST", "/api/v1/timeline", "{}", ""); rr.Code == 200 {
		t.Fatal("the timeline is read-only")
	}
}
