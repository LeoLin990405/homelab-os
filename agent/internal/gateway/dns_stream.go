package gateway

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// dnsmasq evidence only: who asked for which name and how dnsmasq answered
// (cache, upstream, local data, NXDOMAIN). It never reports an upstream
// latency: the log has one-second timestamps and no per-server timing.
const (
	DNSStreamCapacity  = 512
	DNSStreamLease     = 12 * time.Second
	DNSStreamPerSecond = 120
	DNSStreamPageLimit = 200
	DNSStatMinutes     = 60
	DNSGapCapacity     = 16
	dnsSeenCapacity    = 1024
)

// ID names the query and never changes. Seq is the update cursor: every
// change to a row (the query itself, a forward, an answer) takes the next
// value, so a client paging by Seq also receives late answers and replaces
// the row it already has by ID.
type DNSQueryEvent struct {
	ID       uint64 `json:"id"`
	Seq      uint64 `json:"seq"`
	Ts       int64  `json:"ts"`
	Client   string `json:"client"`
	MAC      string `json:"mac,omitempty"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Result   string `json:"result"` // pending | cached | forwarded | local | nxdomain | nodata
	Answer   string `json:"answer,omitempty"`
	Upstream string `json:"upstream,omitempty"`
}

// A gap is a stretch the reader did not get: another process emptied the log,
// the file was replaced or disappeared, or rows left the buffer or a page
// before this reader fetched them.
type DNSLogGap struct {
	At     int64  `json:"at"`
	Since  int64  `json:"since,omitempty"`
	Reason string `json:"reason"`          // truncated | replaced | rewritten | missing | overwritten | limit
	Count  uint64 `json:"count,omitempty"` // rows left out of a page (limit)
}

type DNSStats struct {
	WindowMin int    `json:"windowMin"`
	Queries   uint32 `json:"queries"`
	Cached    uint32 `json:"cached"`
	Forwarded uint32 `json:"forwarded"`
	Local     uint32 `json:"local"`
	NXDomain  uint32 `json:"nxdomain"`
}

type dnsMinuteStat struct {
	minute                                      int64
	queries, cached, forwarded, local, nxdomain uint32
}

const (
	dnsSeenCached uint8 = 1 << iota
	dnsSeenForwarded
	dnsSeenLocal
	dnsSeenNX
)

type DNSSlot struct {
	Ev  DNSQueryEvent
	Key string // serial|client, to drop the open entry when the slot is reused
}

type DNSObserver struct {
	lease   atomic.Int64 // unix ms until which the stream is being watched
	mu      sync.Mutex
	Ring    [DNSStreamCapacity]DNSSlot
	nextID  uint64
	Cursor  uint64            // last update cursor handed out
	evicted uint64            // highest cursor of a row the ring has overwritten
	Open    map[string]uint64 // serial|client -> query ID
	seen    map[string]uint8  // serial|client -> counted outcomes
	stats   [DNSStatMinutes]dnsMinuteStat
	gaps    []DNSLogGap
	dropped uint64
	secUnix int64
	secN    int
	onSlot  func(idx int, slot DNSSlot, cursor uint64)
}

func NewDNSObserver() *DNSObserver {
	return &DNSObserver{nextID: 1, Open: make(map[string]uint64, 64), seen: make(map[string]uint8, 64)}
}

// Attach connects a root bridge slot-mirror callback invoked under o.mu.
func (o *DNSObserver) Attach(onSlot func(idx int, slot DNSSlot, cursor uint64)) {
	o.mu.Lock()
	o.onSlot = onSlot
	o.mu.Unlock()
}

// Watch renews the stream lease. Without a viewer no event is stored.
func (o *DNSObserver) Watch(now time.Time) { o.lease.Store(now.Add(DNSStreamLease).UnixMilli()) }

// Watched reports whether an active viewer lease is held at now.
func (o *DNSObserver) Watched(now time.Time) bool { return now.UnixMilli() < o.lease.Load() }

func (o *DNSObserver) Gap(now time.Time, since time.Time, reason string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	g := DNSLogGap{At: now.UnixMilli(), Reason: reason}
	if !since.IsZero() {
		g.Since = since.UnixMilli()
	}
	if len(o.gaps) >= DNSGapCapacity {
		o.gaps = append(o.gaps[:0], o.gaps[1:]...)
	}
	o.gaps = append(o.gaps, g)
	// Half-finished exchanges cannot be completed across a gap.
	clear(o.Open)
	clear(o.seen)
}

func (o *DNSObserver) minute(ts time.Time) *dnsMinuteStat {
	m := ts.Unix() / 60
	s := &o.stats[m%DNSStatMinutes]
	if s.minute != m {
		*s = dnsMinuteStat{minute: m}
	}
	return s
}

func dnsOutcome(action, value string) (result string, flag uint8) {
	switch {
	case value == "NXDOMAIN":
		return "nxdomain", dnsSeenNX
	case strings.HasPrefix(value, "NODATA"):
		if action == "cached" {
			return "nodata", dnsSeenCached
		}
		return "nodata", 0
	case action == "cached" || action == "cached-stale":
		return "cached", dnsSeenCached
	case action == "reply":
		return "forwarded", 0
	case action == "config" || action == "DHCP" || strings.HasPrefix(action, "/"):
		return "local", dnsSeenLocal
	}
	return "", 0
}

// Record consumes one parsed dnsmasq line. fields starts at the action word.
func (o *DNSObserver) Record(now, ts time.Time, serial, client, mac string, fields []string) {
	if len(fields) < 4 {
		return
	}
	action, name, link, value := fields[0], fields[1], fields[2], fields[3]
	key := serial + "|" + client
	o.mu.Lock()
	defer o.mu.Unlock()
	st := o.minute(ts)
	if len(o.seen) > dnsSeenCapacity {
		clear(o.seen)
	}
	watch := o.Watched(now)
	switch {
	case strings.HasPrefix(action, "query[") && link == "from":
		st.queries++
		// A reused serial starts a new exchange even if capture is throttled.
		delete(o.Open, key)
		delete(o.seen, key)
		if !watch || serial == "" || client == "" {
			return
		}
		if sec := ts.Unix(); sec != o.secUnix {
			o.secUnix, o.secN = sec, 0
		}
		if o.secN++; o.secN > DNSStreamPerSecond {
			o.dropped++
			return
		}
		id := o.nextID
		o.nextID++
		o.Cursor++
		idx := int(id % DNSStreamCapacity)
		slot := &o.Ring[idx]
		if slot.Ev.ID != 0 {
			o.evicted = max(o.evicted, slot.Ev.Seq)
			if o.Open[slot.Key] == slot.Ev.ID {
				delete(o.Open, slot.Key)
			}
		}
		*slot = DNSSlot{Key: key, Ev: DNSQueryEvent{ID: id, Seq: o.Cursor, Ts: ts.UnixMilli(), Client: client, MAC: mac,
			Name: NormalizeDNSDomain(name), Type: strings.TrimSuffix(strings.TrimPrefix(action, "query["), "]"), Result: "pending"}}
		o.Open[key] = id
		if o.onSlot != nil {
			o.onSlot(idx, *slot, o.Cursor)
		}
	case action == "forwarded" && link == "to":
		if o.seen[key]&dnsSeenForwarded == 0 {
			o.seen[key] |= dnsSeenForwarded
			st.forwarded++
		}
		if idx, ev := o.pendingSlot(key); ev != nil && ev.Upstream == "" {
			ev.Upstream, ev.Result = value, "forwarded"
			o.touch(idx, ev)
		}
	case link == "is":
		result, flag := dnsOutcome(action, value)
		if result == "" {
			return
		}
		if flag != 0 && o.seen[key]&flag == 0 {
			o.seen[key] |= flag
			switch flag {
			case dnsSeenCached:
				st.cached++
			case dnsSeenLocal:
				st.local++
			case dnsSeenNX:
				st.nxdomain++
			}
		}
		idx, ev := o.pendingSlot(key)
		if ev == nil {
			return
		}
		before := *ev
		if ev.Result == "pending" || ev.Result == "forwarded" && result != "forwarded" || result == "nxdomain" {
			ev.Result = result
		}
		if ev.Answer == "" && result != "nxdomain" && result != "nodata" && !strings.HasPrefix(value, "<") {
			ev.Answer = value
		}
		if *ev != before {
			o.touch(idx, ev)
		}
	}
}

// touch gives a changed row the next cursor so readers fetch it again.
func (o *DNSObserver) touch(idx int, ev *DNSQueryEvent) {
	o.Cursor++
	ev.Seq = o.Cursor
	if o.onSlot != nil {
		o.onSlot(idx, o.Ring[idx], o.Cursor)
	}
}

func (o *DNSObserver) pendingSlot(key string) (int, *DNSQueryEvent) {
	id, ok := o.Open[key]
	if !ok {
		return -1, nil
	}
	idx := int(id % DNSStreamCapacity)
	slot := &o.Ring[idx]
	if slot.Ev.ID != id {
		delete(o.Open, key)
		return -1, nil
	}
	return idx, &slot.Ev
}

// Page coalesces multiple changes to one query. Copy under the lock, then
// sort and trim outside it so readers do not stall log ingestion.
func (o *DNSObserver) Page(after uint64, limit int) (events []DNSQueryEvent, next, dropped uint64, gaps []DNSLogGap) {
	if limit <= 0 || limit > DNSStreamPageLimit {
		limit = DNSStreamPageLimit
	}
	o.mu.Lock()
	next, dropped, evicted := o.Cursor, o.dropped, o.evicted
	if after > next {
		after = 0
	} // restarted
	gaps = append([]DNSLogGap{}, o.gaps...)
	events = make([]DNSQueryEvent, 0, min(int(next-after), limit))
	for i := range o.Ring {
		if ev := o.Ring[i].Ev; ev.Seq > after {
			events = append(events, ev)
		}
	}
	o.mu.Unlock()
	sort.Slice(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	cut := len(events) - limit
	if cut > 0 {
		events = events[cut:]
	}
	// Zero is also the cursor returned to a viewer before the first query.
	if len(events) > 0 {
		at := events[0].Ts
		if evicted > after {
			gaps = append(gaps, DNSLogGap{At: at, Reason: "overwritten"})
		}
		if cut > 0 {
			gaps = append(gaps, DNSLogGap{At: at, Reason: "limit", Count: uint64(cut)})
		}
	}
	return events, next, dropped, gaps
}

func (o *DNSObserver) Stats(now time.Time) DNSStats {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := DNSStats{WindowMin: DNSStatMinutes}
	oldest := now.Unix()/60 - DNSStatMinutes
	for i := range o.stats {
		if s := o.stats[i]; s.minute > oldest {
			out.Queries += s.queries
			out.Cached += s.cached
			out.Forwarded += s.forwarded
			out.Local += s.local
			out.NXDomain += s.nxdomain
		}
	}
	return out
}
