package ops

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	SQMOff            = "off"
	SQMUpload         = "upload"
	SQMBoth           = "both"
	SQMManagedSection = "homelab_wan"
)

var (
	ErrSQMInvalidDown = errors.New("下行带宽无效")
	ErrSQMInvalidMode = errors.New("无效模式")
	ErrSQMInvalidUp   = errors.New("上行带宽无效")
)

type SQMQueue struct {
	Dev           string `json:"dev"`
	Direction     string `json:"direction"` // up | down
	Kind          string `json:"kind"`
	BandwidthKbps int64  `json:"bandwidthKbps,omitempty"`
	SentBytes     uint64 `json:"sentBytes"`
	Packets       uint64 `json:"packets"`
	Drops         uint64 `json:"drops"`
	Overlimits    uint64 `json:"overlimits"`
	EcnMarks      uint64 `json:"ecnMarks"`
	BacklogBytes  uint64 `json:"backlogBytes"`
	BacklogPkts   uint64 `json:"backlogPkts"`
}

type SQMMode struct {
	Mode         string     `json:"mode"`
	Iface        string     `json:"iface"`
	Qdisc        string     `json:"-"`
	Section      string     `json:"-"`
	DownKbps     int        `json:"downKbps"`
	UpKbps       int        `json:"upKbps"`
	Queues       []SQMQueue `json:"queues"`
	Conflict     string     `json:"-"`
	OtherEnabled bool       `json:"-"`
}

func ParseSQMMode(show, wanDev string) SQMMode {
	type sec struct {
		enabled, managed bool
		iface, qdisc     string
		down, up         int
		hasD             bool
	}
	secs := map[string]*sec{}
	var order []string
	var conflict string
	for _, line := range strings.Split(show, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		segs := strings.Split(k, ".")
		if !ok || len(segs) < 2 || segs[0] != "sqm" {
			continue
		}
		v = strings.Trim(v, `"'`)
		if len(segs) == 2 && segs[1] == SQMManagedSection && v != "queue" {
			conflict = "HomeLab 队列名称已被其他配置使用"
		}
		s := secs[segs[1]]
		if s == nil {
			if len(segs) != 2 || v != "queue" {
				continue
			}
			s = &sec{}
			secs[segs[1]] = s
			order = append(order, segs[1])
			continue
		}
		if len(segs) != 3 {
			continue
		}
		switch segs[2] {
		case "enabled":
			switch strings.ToLower(v) {
			case "1", "true", "yes", "on":
				s.enabled = true
			case "0", "false", "no", "off":
				s.enabled = false
			default:
				conflict = "无法确定 SQM 队列启用状态"
			}
		case "homelab_managed":
			s.managed = v == "1"
		case "qdisc":
			s.qdisc = v
		case "interface":
			s.iface = v
		case "download":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				s.down, s.hasD = n, true
			}
		case "upload":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				s.up = n
			}
		}
	}
	res := SQMMode{Conflict: conflict, Mode: SQMOff, Iface: wanDev, Queues: []SQMQueue{}}
	var onWan []string
	if wanDev != "" {
		for _, name := range order {
			if secs[name].iface == wanDev {
				onWan = append(onWan, name)
			}
		}
	}
	switch {
	case !RegexpIface(wanDev):
		res.Conflict = "无法确定 WAN 接口"
	case len(onWan) == 1:
		res.Section = onWan[0]
	case len(onWan) > 1:
		res.Conflict = "有 " + strconv.Itoa(len(onWan)) + " 条 SQM 队列指向 " + wanDev + "，未写入，请先只保留一条"
	case secs[SQMManagedSection] != nil && secs[SQMManagedSection].managed:
		res.Section = SQMManagedSection
	case secs[SQMManagedSection] != nil:
		res.Conflict = "HomeLab 队列名称已被其他接口使用"
	}
	for _, name := range order {
		if s := secs[name]; name != res.Section && s.enabled {
			res.OtherEnabled = true
		}
	}
	if s := secs[res.Section]; s != nil {
		res.DownKbps, res.UpKbps, res.Qdisc = s.down, s.up, s.qdisc
		if s.iface != "" {
			res.Iface = s.iface
		}
		if s.enabled {
			res.Mode = SQMBoth
			if s.hasD && s.down == 0 {
				res.Mode = SQMUpload
			}
		}
	}
	return res
}

func SQMServicePlan(cur SQMMode, mode string, boot bool) (old, next safeops.Service) {
	old = safeops.Service{Name: "sqm", Boot: boot, Active: cur.Mode != SQMOff || cur.OtherEnabled}
	on := mode != SQMOff
	next = safeops.Service{Name: "sqm", Boot: on || cur.OtherEnabled && boot, Active: on || cur.OtherEnabled}
	return old, next
}

func SQMOps(section, wanDev, mode string, downKbps, upKbps int) ([][]string, error) {
	valid := func(n int) bool { return n >= 1000 && n <= 10000000 }
	p := "sqm." + section
	switch mode {
	case SQMOff:
		return [][]string{{"set", p + "=queue"}, {"set", p + ".enabled=0"}}, nil
	case SQMUpload:
		downKbps = 0
	case SQMBoth:
		if !valid(downKbps) {
			return nil, ErrSQMInvalidDown
		}
	default:
		return nil, ErrSQMInvalidMode
	}
	if !valid(upKbps) {
		return nil, ErrSQMInvalidUp
	}
	ops := [][]string{
		{"set", p + "=queue"},
		{"set", p + ".interface=" + wanDev},
		{"set", p + ".qdisc=cake"},
		{"set", p + ".script=piece_of_cake.qos"},
		{"set", p + ".download=" + strconv.Itoa(downKbps)},
		{"set", p + ".upload=" + strconv.Itoa(upKbps)},
		{"set", p + ".enabled=1"},
	}
	return ops, nil
}

func ParseTCQdisc(raw []byte, dev, direction string) (SQMQueue, bool) {
	var list []struct {
		Kind    string `json:"kind"`
		Root    bool   `json:"root"`
		Options struct {
			Bandwidth json.RawMessage `json:"bandwidth"`
		} `json:"options"`
		Bytes      uint64  `json:"bytes"`
		Packets    uint64  `json:"packets"`
		Drops      uint64  `json:"drops"`
		Overlimits uint64  `json:"overlimits"`
		Backlog    uint64  `json:"backlog"`
		Qlen       uint64  `json:"qlen"`
		EcnMark    *uint64 `json:"ecn_mark"`
		Tins       []struct {
			EcnMark uint64 `json:"ecn_mark"`
		} `json:"tins"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return SQMQueue{}, false
	}
	for _, q := range list {
		if !q.Root || (q.Kind != "cake" && q.Kind != "fq_codel" && q.Kind != "htb" && q.Kind != "tbf") {
			continue
		}
		out := SQMQueue{
			Dev: dev, Direction: direction, Kind: q.Kind,
			SentBytes: q.Bytes, Packets: q.Packets, Drops: q.Drops,
			Overlimits: q.Overlimits, BacklogBytes: q.Backlog, BacklogPkts: q.Qlen,
		}
		if q.EcnMark != nil {
			out.EcnMarks = *q.EcnMark
		}
		for _, t := range q.Tins {
			out.EcnMarks += t.EcnMark
		}
		var bytesPerSec int64
		if json.Unmarshal(q.Options.Bandwidth, &bytesPerSec) == nil {
			out.BandwidthKbps = bytesPerSec * 8 / 1000
		}
		return out, true
	}
	return SQMQueue{}, false
}

func ReadSQMQueues(ctx context.Context, iface string) []SQMQueue {
	out := []SQMQueue{}
	if !RegexpIface(iface) {
		return out
	}
	ifb := "ifb4" + iface
	if len(ifb) > 15 {
		ifb = ifb[:15]
	}
	for _, d := range [][2]string{{iface, "up"}, {ifb, "down"}} {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		raw, err := sysx.Command(cctx, "tc", "-s", "-j", "qdisc", "show", "dev", d[0]).Output()
		cancel()
		if err != nil {
			continue
		}
		if q, ok := ParseTCQdisc(raw, d[0], d[1]); ok && q.Kind == "cake" {
			out = append(out, q)
		}
	}
	return out
}

func RegexpIface(s string) bool {
	if s == "" || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

type SQMDeps struct {
	InstalledRouter  bool
	UCIMu            *sync.Mutex
	CurrentWanDevice func() string
	ReadInitdEnabled func(service string) (bool, error)
	UCIExecRun       func(context.Context, ...string) error
	UCIExecOutput    func(context.Context, ...string) ([]byte, error)
	StageConfig      func(w http.ResponseWriter, r *http.Request, old, next safeops.Service, before, after []byte)
}

func HandleSQMMode(w http.ResponseWriter, r *http.Request, d SQMDeps) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if !d.InstalledRouter {
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "仅限网关")
		return
	}
	if r.Method == http.MethodGet {
		wanDev := d.CurrentWanDevice()
		show, err := cmdOutputTimeout(4*time.Second, "uci", "show", "sqm")
		if err != nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "SQM 配置不可读")
			return
		}
		st := ParseSQMMode(string(show), wanDev)
		if st.Conflict != "" {
			httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, st.Conflict)
			return
		}
		if st.Mode != SQMOff {
			st.Queues = ReadSQMQueues(r.Context(), st.Iface)
		}
		httpx.WriteJSON(w, st)
		return
	}
	var body struct {
		Mode     string `json:"mode"`
		DownKbps int    `json:"downKbps"`
		UpKbps   int    `json:"upKbps"`
	}
	if httpx.DecodeJSONBody(w, r, &body, 4096) != nil {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "bad json")
		return
	}
	ApplySQM(w, r, body.Mode, body.DownKbps, body.UpKbps, d)
}

func ApplySQM(w http.ResponseWriter, r *http.Request, mode string, down, up int, d SQMDeps) {
	if !d.InstalledRouter {
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "仅限网关")
		return
	}
	d.UCIMu.Lock()
	defer d.UCIMu.Unlock()
	wanDev := d.CurrentWanDevice()
	before, err := safeops.Read("/etc/config/sqm", safeops.MaxConfig)
	if err != nil {
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "SQM 配置不可读")
		return
	}
	show, err := cmdOutputTimeout(4*time.Second, "uci", "show", "sqm")
	boot, bootErr := d.ReadInitdEnabled("sqm")
	if err != nil || bootErr != nil {
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "SQM 状态不可读")
		return
	}
	cur := ParseSQMMode(string(show), wanDev)
	if cur.Conflict != "" {
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, cur.Conflict)
		return
	}
	section := cur.Section
	if section == "" {
		section = SQMManagedSection
	}
	opsList, err := SQMOps(section, wanDev, mode, down, up)
	if err != nil {
		log.Printf("applySQM invalid parameters: %v", err)
		msg := "SQM 参数无效"
		switch {
		case errors.Is(err, ErrSQMInvalidDown):
			msg = "下行带宽无效"
		case errors.Is(err, ErrSQMInvalidMode):
			msg = "无效模式"
		case errors.Is(err, ErrSQMInvalidUp):
			msg = "上行带宽无效"
		}
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, msg)
		return
	}
	if cur.Section == "" && mode != SQMOff {
		opsList = append(opsList, []string{"set", "sqm." + section + ".homelab_managed=1"})
	}
	if mode == SQMOff && cur.Mode == SQMOff {
		httpx.WriteJSON(w, map[string]any{"ok": true, "unchanged": true})
		return
	}
	if !CleanUCI("sqm", d.UCIExecOutput) {
		httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, "存在未提交的 SQM 配置")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	after, err := StageUCI(ctx, "sqm", before, opsList, d.UCIExecRun)
	if err != nil {
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "SQM 预检失败")
		return
	}
	old, next := SQMServicePlan(cur, mode, boot)
	d.StageConfig(w, r, old, next, before, after)
}
