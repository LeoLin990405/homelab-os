package main

import (
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/ops"
)

// timelineEntry is one event of the whole-home timeline. Exactly one of Client
// and Audit is set, each in the shape its own endpoint already uses.
type timelineEntry struct {
	ID     string       `json:"id"`
	Ts     int64        `json:"ts"` // ms
	Client *ClientEvent `json:"client,omitempty"`
	Audit  *AuditEvent  `json:"audit,omitempty"`
}

type timelinePage struct {
	OK      bool            `json:"ok"`
	Entries []timelineEntry `json:"entries"` // newest first
	// Next is the `until` of the following page; 0 when this one reaches `since`.
	Next int64 `json:"next"`
	// DevicesSince is set when device events older than it are no longer in memory.
	DevicesSince int64 `json:"devicesSince,omitempty"`
}

const timelinePageMax = ops.AuditPageMax

// cutTimelinePage sorts newest first and ends the page between two different
// timestamps, so that `next` never skips or repeats an event. olderCut is the
// oldest timestamp of a source that itself had more to give, unreadTo the newest
// one that was not looked at yet; each is 0 when there is none.
func cutTimelinePage(entries []timelineEntry, limit int, olderCut, unreadTo int64) ([]timelineEntry, int64) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Ts != entries[j].Ts {
			return entries[i].Ts > entries[j].Ts
		}
		return entries[i].ID > entries[j].ID
	})
	edge := max(olderCut, unreadTo)
	if len(entries) > limit {
		edge = max(edge, entries[limit-1].Ts)
	}
	if edge == 0 {
		return entries, 0
	}
	n := sort.Search(len(entries), func(i int) bool { return entries[i].Ts <= edge })
	if n > 0 || edge == unreadTo {
		return entries[:n], edge
	}
	// A single timestamp fills the page: keep all of it, or the reader never gets past it.
	n = sort.Search(len(entries), func(i int) bool { return entries[i].Ts < edge })
	return entries[:n], edge - 1
}

type timelineRoutes struct{ a *Agent }

func (h timelineRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/timeline", h.serve)
}

func (h timelineRoutes) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	now := time.Now().UnixMilli()
	params := r.URL.Query()
	since, until := now-86400_000, now
	for name, dst := range map[string]*int64{"since": &since, "until": &until} {
		if raw := params.Get(name); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v <= 0 {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效时间范围")
				return
			}
			*dst = v
		}
	}
	since, until = max(since, now-int64(auditKeepDays)*86400_000), min(until, now)
	if since > until {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效时间范围")
		return
	}
	mac := ""
	if raw := strings.TrimSpace(params.Get("mac")); raw != "" {
		hw, err := net.ParseMAC(raw)
		if err != nil || len(hw) != 6 {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效设备地址")
			return
		}
		mac = strings.ToUpper(hw.String())
	}
	limit, _ := strconv.Atoi(params.Get("limit"))
	if limit < 1 || limit > timelinePageMax {
		limit = timelinePageMax
	}

	t := h.a.toolbox()
	if !trySlot(t.auditReadSlots) {
		busy(w, "读取繁忙，请稍后重试")
		return
	}
	defer func() { <-t.auditReadSlots }()

	page := timelinePage{OK: true}
	entries := []timelineEntry{}
	if h.a.sub.audit != nil {
		events, full, oldest := h.a.sub.audit.EventsBetween(mac, since/1000, until/1000)
		if full && oldest*1000 > since {
			page.DevicesSince = oldest * 1000
		}
		seen := make(map[string]int, len(events))
		for i := range events {
			ev := &events[i]
			ts := ev.Ts * 1000
			if ts < since || ts > until {
				continue
			}
			id := fmt.Sprintf("c-%d-%s-%s", ev.Ts, ev.MAC, ev.Kind)
			if seen[id]++; seen[id] > 1 {
				id = fmt.Sprintf("%s-%d", id, seen[id])
			}
			entries = append(entries, timelineEntry{ID: id, Ts: ts, Client: ev})
		}
	}
	// Audit entries name a device only through their fields, so the MAC is matched as text.
	audit := t.audit.query(auditQuery{Since: since, Until: until, Text: mac, Limit: timelinePageMax})
	for i := range audit.Events {
		ev := &audit.Events[i]
		entries = append(entries, timelineEntry{ID: "a-" + ev.ID, Ts: ev.Ts, Audit: ev})
	}
	var olderCut int64
	if audit.Next != "" {
		olderCut = audit.Events[len(audit.Events)-1].Ts
	}
	page.Entries, page.Next = cutTimelinePage(entries, limit, olderCut, audit.UnreadTo)
	if page.Next != 0 && page.Next < since {
		page.Next = 0
	}
	writeJSON(w, page)
}
