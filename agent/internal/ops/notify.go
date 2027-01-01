package ops

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	NotifyQueueLimit = 32
	NotifySilence    = 5 * time.Minute
)

var (
	EventKinds           = []string{"wan", "address", "device", "temperature", "rollback", "collection"}
	botTokenRe           = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	chatIDRe             = regexp.MustCompile(`^(-?[0-9]+|@[a-zA-Z0-9_]+)$`)
	notifyCGNATPrefix    = netip.MustParsePrefix("100.64.0.0/10")
	ErrNotifyInput       = errors.New("通知配置无效")
	ErrNotifyUnavailable = errors.New("通知配置暂不可读，未保存")
)

func NotifyPath(dataDir string, installedRouter bool, isSpinning func(string) bool) string {
	if installedRouter {
		return filepath.Join(filepath.Dir(safeops.JournalDir), "notify.json")
	}
	return DataFile(dataDir, "notify.json", isSpinning)
}

// DiskHeat tracks the storage temperature warning threshold. Missing samples
// neither raise an alert nor clear an existing incident.
type DiskHeat bool

func (h *DiskHeat) Observe(n *Notifier, alias string, temp float64) {
	if !(temp > 0 && temp <= 150) {
		return
	}
	hot := DiskHeat(temp >= 46)
	if hot == *h {
		return
	}
	*h = hot
	label := "磁盘温度恢复"
	if hot {
		label = "磁盘温度超阈值"
	}
	n.Publish("temperature", alias, label, alias)
}

type FailureStreak uint8

func (f *FailureStreak) Observe(n *Notifier, key, alias string, ok bool) {
	if ok {
		if *f == 3 {
			n.Publish("collection", key, "采集已恢复", alias)
		}
		*f = 0
		return
	}
	if *f < 3 {
		(*f)++
		if *f == 3 {
			n.Publish("collection", key, "采集连续失败", alias)
		}
	}
}

// ListenForRestores listens on the guardian's rollback unixgram socket and
// forwards completed transaction IDs to the notifier.
func ListenForRestores(ctx context.Context, path string, n *Notifier) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Print("rollback notification socket unavailable")
		return
	}
	addr := &net.UnixAddr{Name: path, Net: "unixgram"}
	conn, err := net.ListenUnixgram("unixgram", addr)
	if errors.Is(err, syscall.EADDRINUSE) {
		// Only reclaim a socket left by a dead process.
		probe, e := net.DialUnix("unixgram", nil, addr)
		if e == nil {
			probe.Close()
			return
		}
		if errors.Is(e, syscall.ECONNREFUSED) {
			if st, e := os.Lstat(path); e == nil && st.Mode()&os.ModeSocket != 0 && os.Remove(path) == nil {
				conn, err = net.ListenUnixgram("unixgram", addr)
			}
		}
	}
	if err != nil {
		log.Print("rollback notification socket unavailable")
		return
	}
	defer os.Remove(path)
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var buf [33]byte
	for {
		nr, _, err := conn.ReadFromUnix(buf[:])
		if err != nil {
			return
		}
		if nr == 32 {
			if _, err := hex.DecodeString(string(buf[:nr])); err == nil {
				n.Publish("rollback", string(buf[:nr]), "配置已自动回滚", "")
			}
		}
	}
}

type NotifyConfig struct {
	Enabled bool            `json:"enabled"`
	Events  map[string]bool `json:"events"`
	Webhook string          `json:"webhook,omitempty"`
	Token   string          `json:"token,omitempty"`
	Chat    string          `json:"chat,omitempty"`
	Lang    string          `json:"lang,omitempty"` // language of outgoing notices, "en" or Chinese
}

func DefaultNotifyConfig() NotifyConfig {
	c := NotifyConfig{Events: make(map[string]bool)}
	for _, k := range EventKinds {
		c.Events[k] = true
	}
	return c
}

func isBlockedWebhookAddr(addr netip.Addr) bool {
	ip := addr.Unmap()
	if !ip.IsValid() {
		return true
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip.Is4() && notifyCGNATPrefix.Contains(ip) {
		return true
	}
	return false
}

// ValidateWebhookURL enforces HTTPS and rejects loopback, RFC1918 private,
// link-local, CGNAT, and DNS-resolved private addresses to prevent blind SSRF.
func ValidateWebhookURL(raw string) error {
	if len(raw) > 2048 {
		return ErrNotifyInput
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return ErrNotifyInput
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return ErrNotifyInput
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if isBlockedWebhookAddr(addr) {
			return ErrNotifyInput
		}
		return nil
	}
	// Best-effort pre-flight DNS check: reject any hostname that currently resolves
	// to a private/loopback/link-local IP. Unresolvable test hosts (e.g. *.invalid)
	// are still guarded at dial time by NotifyDialControl.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host); err == nil {
		for _, a := range addrs {
			if isBlockedWebhookAddr(a) {
				return ErrNotifyInput
			}
		}
	}
	return nil
}

func (c NotifyConfig) Valid() bool {
	if c.Webhook != "" {
		if err := ValidateWebhookURL(c.Webhook); err != nil {
			return false
		}
	}
	if c.Token != "" || c.Chat != "" {
		if !botTokenRe.MatchString(c.Token) || !chatIDRe.MatchString(c.Chat) || len(c.Token) > 256 || len(c.Chat) > 128 {
			return false
		}
	}
	return (!c.Enabled || c.Webhook != "" || c.Token != "") && len(c.Events) == len(EventKinds)
}

type NoticeMessage struct {
	Event string    `json:"event"`
	Alias string    `json:"alias,omitempty"`
	At    time.Time `json:"at"`
}

type QueuedNotice struct {
	Kind string
	Msg  NoticeMessage
}

type SendResult struct {
	At       time.Time         `json:"at"`
	Event    string            `json:"event"`
	Channels map[string]string `json:"channels"`
}

type noticeStamp struct {
	label string
	at    time.Time
}

type Notifier struct {
	path       string
	client     *http.Client
	config     atomic.Pointer[NotifyConfig]
	configMu   sync.Mutex
	loadFailed atomic.Bool
	mu         sync.Mutex // memory only; never held across I/O
	pending    []QueuedNotice
	recent     map[string]noticeStamp
	dropped    uint64
	last       *SendResult
	signal     chan struct{}
}

func NewNotifier(path string) *Notifier {
	n := &Notifier{
		path:   path,
		signal: make(chan struct{}, 1),
		recent: make(map[string]noticeStamp),
		client: &http.Client{
			Timeout:   4 * time.Second,
			Transport: notifyTransport(),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	c := DefaultNotifyConfig()
	if raw, err := safeops.Read(path, 8192); err == nil {
		if json.Unmarshal(raw, &c) != nil || !c.Valid() {
			n.loadFailed.Store(true)
			c = DefaultNotifyConfig()
		}
	} else if !os.IsNotExist(err) {
		n.loadFailed.Store(true)
	}
	n.config.Store(&c)
	return n
}

// Publish enqueues a notice. key is a local deduplication key.
// Only a fixed event label and a verified alias leave the agent.
func (n *Notifier) Publish(kind, key, label, alias string) bool {
	if n == nil {
		return false
	}
	c := n.config.Load()
	if kind == "test" {
		if c.Webhook == "" && c.Token == "" {
			return false
		}
	} else if !c.Enabled || !c.Events[kind] {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if kind != "test" {
		k := kind + "/" + key
		if prev := n.recent[k]; prev.label == label && now.Sub(prev.at) < NotifySilence {
			return false
		}
		if len(n.recent) >= 512 {
			var oldest string
			var stamp time.Time
			for id, v := range n.recent {
				if stamp.IsZero() || v.at.Before(stamp) {
					oldest, stamp = id, v.at
				}
			}
			delete(n.recent, oldest)
		}
		n.recent[k] = noticeStamp{label, now}
	}
	if len(n.pending) == NotifyQueueLimit {
		n.pending = n.pending[1:]
		n.dropped++
	}
	n.pending = append(n.pending, QueuedNotice{Kind: kind, Msg: NoticeMessage{Event: label, Alias: alias, At: now}})
	select {
	case n.signal <- struct{}{}:
	default:
	}
	return true
}

func (n *Notifier) Next() (QueuedNotice, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.pending) == 0 {
		return QueuedNotice{}, false
	}
	e := n.pending[0]
	n.pending[0] = QueuedNotice{}
	n.pending = n.pending[1:]
	return e, true
}

func (n *Notifier) Run(ctx context.Context) {
	if n == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.signal:
		}
		for ctx.Err() == nil {
			e, ok := n.Next()
			if !ok {
				break
			}
			n.Deliver(ctx, e)
		}
	}
}

func (n *Notifier) Deliver(ctx context.Context, e QueuedNotice) {
	c := n.config.Load()
	if e.Kind != "test" && (!c.Enabled || !c.Events[e.Kind]) {
		return
	}
	result := &SendResult{Event: e.Msg.Event, Channels: map[string]string{}}
	send := func(channel, endpoint string, body any) {
		raw, err := json.Marshal(body)
		if err != nil {
			return
		}
		for attempt := 0; attempt < 3 && ctx.Err() == nil && n.config.Load() == c; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Duration(attempt) * time.Second):
				}
				if n.config.Load() != c {
					return
				}
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := n.client.Do(req)
			if err != nil {
				result.Channels[channel] = "发送失败"
				continue
			}
			status := resp.StatusCode
			var bot struct{ OK bool }
			if channel == "telegram" && status >= 200 && status < 300 {
				err = json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&bot)
			}
			resp.Body.Close() // Never log a remote response or an error containing the URL.
			if channel == "telegram" && status >= 200 && status < 300 && (err != nil || !bot.OK) {
				result.Channels[channel] = "Telegram 未确认"
				return
			}
			if status >= 200 && status < 300 {
				result.Channels[channel] = "已发送"
				return
			}
			result.Channels[channel] = fmt.Sprintf("HTTP %d", status)
			if status < 500 && status != 429 && status != 408 {
				return
			}
		}
	}
	if c.Webhook != "" {
		send("webhook", c.Webhook, NoticeMessage{Event: c.localized(e.Msg.Event), Alias: e.Msg.Alias, At: e.Msg.At})
	}
	if c.Token != "" {
		msg := strings.TrimSpace(c.localized(e.Msg.Event)+" "+e.Msg.Alias) + "\n" + e.Msg.At.Format(time.RFC3339)
		send("telegram", "https://api.telegram.org/bot"+c.Token+"/sendMessage", map[string]string{"chat_id": c.Chat, "text": msg})
	}
	if len(result.Channels) > 0 {
		result.At = time.Now()
		n.mu.Lock()
		n.last = result
		n.mu.Unlock()
	}
}

func (n *Notifier) Status() any {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.config.Load()
	return map[string]any{
		"enabled":            c.Enabled,
		"events":             c.Events,
		"webhookConfigured":  c.Webhook != "",
		"telegramConfigured": c.Token != "",
		"last":               n.last,
		"dropped":            n.dropped,
		"configUnavailable":  n.loadFailed.Load(),
	}
}

type NotifyUpdate struct {
	Enabled              *bool           `json:"enabled"`
	Events               map[string]bool `json:"events"`
	Webhook, Token, Chat string
	Lang                 string `json:"lang"`
}

// noticeEnglish covers every label passed to Publish. Records keep the Chinese label.
var noticeEnglish = map[string]string{
	"WAN 断线":           "WAN down",
	"WAN 已恢复":          "WAN recovered",
	"公网地址变化":           "Public IP changed",
	"磁盘温度恢复":           "Disk temperature back to normal",
	"磁盘温度超阈值":          "Disk temperature too high",
	"采集已恢复":            "Collection recovered",
	"采集连续失败":           "Repeated collection failures",
	"配置已自动回滚":          "Config was auto-reverted",
	"测试通知":             "Test notification",
	"发现未确认设备":          "Unconfirmed device found",
	"发现使用私有 MAC 的陌生设备": "Unknown device with a private MAC found",
	"全力工作模式 (full)":      "Full Performance Mode (full)",
	"低功耗休眠模式 (low-power)": "Low-Power Sleep Mode (low-power)",
	"扩展网口":               "Extension Port",
	"Tailscale 隧道":        "Tailscale Tunnel",
}

func (c *NotifyConfig) localized(label string) string {
	if en := noticeEnglish[label]; c.Lang == "en" && en != "" {
		return en
	}
	return label
}

func (n *Notifier) Save(u NotifyUpdate) error {
	n.configMu.Lock()
	defer n.configMu.Unlock()
	c := *n.config.Load()
	if n.loadFailed.Load() {
		raw, err := safeops.Read(n.path, 8192)
		if err != nil && !os.IsNotExist(err) {
			return ErrNotifyUnavailable
		}
		var stored NotifyConfig
		if err == nil && json.Unmarshal(raw, &stored) == nil && stored.Valid() {
			c = stored
		}
	}
	events := make(map[string]bool, len(EventKinds))
	for _, k := range EventKinds {
		events[k] = c.Events[k]
	}
	for k, v := range u.Events {
		if _, ok := events[k]; !ok {
			return ErrNotifyInput
		}
		events[k] = v
	}
	c.Events = events
	if u.Enabled != nil {
		c.Enabled = *u.Enabled
	}
	if u.Webhook != "" {
		c.Webhook = u.Webhook
	}
	if u.Token != "" {
		c.Token = u.Token
	}
	if u.Chat != "" {
		c.Chat = u.Chat
	}
	if u.Lang == "zh" || u.Lang == "en" {
		c.Lang = u.Lang
	}
	if !c.Valid() {
		return ErrNotifyInput
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err = sysx.Replace(n.path, raw, 0o600, true); err != nil {
		return err
	}
	n.config.Store(&c)
	n.loadFailed.Store(false)
	return nil
}

func DecodePanelBody(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := httpx.DecodeJSONBody(w, r, v, limit); err != nil {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "请求格式无效")
		return false
	}
	return true
}

// NotifyRouteDeps supplies callbacks for notification HTTP routes.
type NotifyRouteDeps struct {
	Notifier        *Notifier
	RecordAudit     func(category, level, summary string, fields map[string]string)
	SetAuditOutcome func(ctx context.Context, suffix, level string)
}

func RegisterNotifyRoutes(mux *http.ServeMux, d NotifyRouteDeps) {
	mux.HandleFunc("GET /api/v1/notify", func(w http.ResponseWriter, r *http.Request) {
		if d.Notifier == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "通知配置不可用")
			return
		}
		httpx.WriteJSON(w, d.Notifier.Status())
	})
	mux.HandleFunc("POST /api/v1/notify", func(w http.ResponseWriter, r *http.Request) {
		if d.Notifier == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "通知配置不可用")
			return
		}
		var u NotifyUpdate
		if !DecodePanelBody(w, r, &u, 8192) {
			return
		}
		if err := d.Notifier.Save(u); err != nil {
			log.Printf("notify save failed: %v", err)
			switch {
			case errors.Is(err, ErrNotifyInput):
				httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "通知配置无效")
			case errors.Is(err, ErrNotifyUnavailable):
				httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "通知配置暂不可读，未保存")
			default:
				httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "通知配置保存失败")
			}
			return
		}
		cur := d.Notifier.config.Load()
		if d.RecordAudit != nil {
			d.RecordAudit("operation", "notice", "更新通知配置", map[string]string{
				"enabled":  fmt.Sprintf("%t", cur.Enabled),
				"webhook":  fmt.Sprintf("%t", cur.Webhook != ""),
				"telegram": fmt.Sprintf("%t", cur.Token != ""),
				"client":   httpx.ClientIP(r),
			})
		}
		httpx.WriteJSON(w, d.Notifier.Status())
	})
	mux.HandleFunc("POST /api/v1/notify/test", func(w http.ResponseWriter, r *http.Request) {
		if d.Notifier == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "通知配置不可用")
			return
		}
		cur := d.Notifier.config.Load()
		if cur != nil && cur.Webhook != "" {
			if err := ValidateWebhookURL(cur.Webhook); err != nil {
				log.Printf("notify test webhook validation failed: %v", err)
				httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "通知配置无效")
				return
			}
		}
		if !d.Notifier.Publish("test", "", "测试通知", "") {
			httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, "请先配置通知通道")
			return
		}
		if d.RecordAudit != nil {
			d.RecordAudit("operation", "info", "发送测试通知", map[string]string{"client": httpx.ClientIP(r)})
		}
		if d.SetAuditOutcome != nil {
			d.SetAuditOutcome(r.Context(), "已加入队列", "info")
		}
		httpx.WriteJSONStatus(w, http.StatusAccepted, map[string]bool{"queued": true})
	})
}

// NotifyDialControl rejects loopback, RFC1918 private, link-local, CGNAT, and
// multicast addresses on the resolved IP at dial time so DNS rebinding cannot bypass SSRF checks.
func NotifyDialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if isBlockedWebhookAddr(ap.Addr()) {
		return errors.New("notify target not allowed")
	}
	return nil
}

func notifyTransport() *http.Transport {
	return &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 3 * time.Second, Control: NotifyDialControl}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second,
		MaxIdleConns:        2,
		IdleConnTimeout:     30 * time.Second,
	}
}
