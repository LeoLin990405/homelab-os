package netdevices

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
)

// Static XOR key and lookup dictionary published in Mercury / TP-Link Easy Smart /cryp_new.js.
const (
	mercuryCrypKey  = "RDpbLfCPsJZ7fiv"
	mercuryCrypDict = "yLwVl0zKqws7LgKPRQ84Mdt708T1qQ3Ha7xv3H7NyU84p21BriUWBU43odz3iP4rBL3cD02KZciXTysVXiV8ngg6vL48rPJyAUw0HurW20xqxv9aYb4M9wK1Ae0wlro510qXeU07kV57fQMc8L6aLgMLwygtc0F10a0Dg70TOoouyFhdysuRMO51yY5ZlOZZLEal1h0t9YQW0Ko7oBwmCAHoic4HYbUyVeU3sfQ1xtXcPcf1aT303wAQhv66qzW"
)

var (
	mercuryHostMuGuard sync.Mutex
	mercuryHostLocks   = map[string]*sync.Mutex{}

	reMercuryLogonInfo  = regexp.MustCompile(`var\s+logonInfo\s*=\s*new\s+Array\s*\(([^)]*)\)`)
	reMercuryYear       = regexp.MustCompile(`var\s+g_year\s*=\s*(\d+)`)
	reMercuryEncType    = regexp.MustCompile(`var\s+encryptType\s*=\s*(\d+)`)
	reMercuryMaxPortNum = regexp.MustCompile(`var\s+max_port_num\s*=\s*(\d+)`)
)

// MercuryPortStatus represents a single physical Ethernet port on a Mercury/TP-Link Easy Smart switch.
type MercuryPortStatus struct {
	Port           int    `json:"port"`
	Enabled        bool   `json:"enabled"`
	LinkUp         bool   `json:"linkUp"`
	SpeedConfig    string `json:"speedConfig,omitempty"`
	SpeedActual    string `json:"speedActual"`
	SpeedMbps      int    `json:"speedMbps"`
	FlowControlCfg bool   `json:"flowControlCfg,omitempty"`
	FlowControlAct bool   `json:"flowControlAct,omitempty"`
	TxGoodPkt      int64  `json:"txGoodPkt"`
	TxBadPkt       int64  `json:"txBadPkt"`
	RxGoodPkt      int64  `json:"rxGoodPkt"`
	RxBadPkt       int64  `json:"rxBadPkt"`
}

// SwitchDetailedStatus is the unified status snapshot returned by GET /api/v2/switches and MCP homelab_switches_status.
type SwitchDetailedStatus struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Model        string              `json:"model,omitempty"`
	Location     string              `json:"location,omitempty"`
	IP           string              `json:"ip"`
	MAC          string              `json:"mac,omitempty"`
	Driver       string              `json:"driver"`
	Online       bool                `json:"online"`
	AuthStatus   string              `json:"authStatus"` // "authenticated" | "credentials_required" | "auth_failed" | "unreachable"
	WebURL       string              `json:"webUrl,omitempty"`
	PortalPath   string              `json:"portalPath,omitempty"`
	FirmwareYear int                 `json:"firmwareYear,omitempty"`
	Description  string              `json:"description,omitempty"`
	Hardware     string              `json:"hardware,omitempty"`
	Firmware     string              `json:"firmware,omitempty"`
	MaxPorts     int                 `json:"maxPorts"`
	PortsUp      int                 `json:"portsUp"`
	Ports        []MercuryPortStatus `json:"ports,omitempty"`
	Error        string              `json:"error,omitempty"`
	CheckedAt    int64               `json:"checkedAt"`
}

// MercurySwitchActionRequest is the input payload for POST /api/v2/switches/action and MCP homelab_switch_action.
type MercurySwitchActionRequest struct {
	SwitchID    string `json:"switchId"`
	Action      string `json:"action"` // "refresh" | "set_port" | "clear_stats" | "reboot"
	Port        int    `json:"port,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	SpeedMode   *int   `json:"speedMode,omitempty"` // 1=Auto, 2=10MH, 3=10MF, 4=100MH, 5=100MF, 6=1GF, 7=2.5GF
	FlowControl *bool  `json:"flowControl,omitempty"`
}

func mercuryHostLock(baseURL string) *sync.Mutex {
	mercuryHostMuGuard.Lock()
	defer mercuryHostMuGuard.Unlock()
	m, ok := mercuryHostLocks[baseURL]
	if !ok {
		m = &sync.Mutex{}
		mercuryHostLocks[baseURL] = m
	}
	return m
}

// mercurySecurityEncode reproduces /cryp_new.js hex_md5() -> securityEncode().
func mercurySecurityEncode(plain string) string {
	key := mercuryCrypKey
	dict := mercuryCrypDict
	maxLen := len(plain)
	if len(key) > maxLen {
		maxLen = len(key)
	}
	var sb strings.Builder
	sb.Grow(maxLen)
	for i := 0; i < maxLen; i++ {
		l := byte(187)
		k := byte(187)
		if i < len(plain) {
			l = plain[i]
		}
		if i < len(key) {
			k = key[i]
		}
		sb.WriteByte(dict[int(l^k)%len(dict)])
	}
	return sb.String()
}

func mercuryMD5Hex(plain string) string {
	sum := md5.Sum([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func mercuryBaseURL(sw config.SwitchNode) string {
	ip := strings.TrimSpace(sw.IP)
	if ip == "" {
		return ""
	}
	if strings.HasPrefix(ip, "http://") || strings.HasPrefix(ip, "https://") {
		return strings.TrimRight(ip, "/")
	}
	return "http://" + ip
}

func resolveMercurySwitchNodes(site *config.SiteConfig) []config.SwitchNode {
	if site == nil {
		return nil
	}
	out := make([]config.SwitchNode, 0, len(site.SwitchNodes))
	seen := make(map[string]bool, len(site.SwitchNodes))
	for _, sw := range site.SwitchNodes {
		id := strings.TrimSpace(sw.ID)
		if id == "" || seen[strings.ToLower(id)] {
			continue
		}
		if sw.Driver == "" {
			sw.Driver = "mercury"
		}
		out = append(out, sw)
		seen[strings.ToLower(id)] = true
	}
	// Fallback: include fleetNodes tagged "mercury" if not explicitly declared in switchNodes.
	for _, fn := range site.FleetNodes {
		id := strings.TrimSpace(fn.ID)
		if id == "" || seen[strings.ToLower(id)] {
			continue
		}
		isMercury := false
		for _, tag := range fn.Tags {
			if strings.EqualFold(strings.TrimSpace(tag), "mercury") {
				isMercury = true
				break
			}
		}
		if !isMercury {
			continue
		}
		out = append(out, config.SwitchNode{
			ID:       id,
			Name:     fn.Name,
			Model:    "Mercury Web 网管交换机",
			IP:       fn.Host,
			MAC:      fn.MAC,
			Driver:   "mercury",
			Location: fn.Group,
		})
		seen[strings.ToLower(id)] = true
	}
	return out
}

func resolveMercuryCredentials(sw config.SwitchNode, dataDir string) (user, pass string) {
	defaultUser := strings.TrimSpace(sw.Username)
	if defaultUser == "" {
		defaultUser = "admin"
	}
	candidates := []string{}
	if p := strings.TrimSpace(sw.PasswordFile); p != "" {
		candidates = append(candidates, p)
	}
	if dataDir != "" {
		if sw.ID != "" {
			candidates = append(candidates, filepath.Join(dataDir, "mercury-"+sw.ID+".pass"))
		}
		candidates = append(candidates, filepath.Join(dataDir, "mercury.pass"))
	}
	parseCredLine := func(raw string) (string, string) {
		line := strings.TrimSpace(strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")[0])
		if line == "" {
			return "", ""
		}
		// Optional "username:password" format; otherwise password only with defaultUser.
		if idx := strings.IndexByte(line, ':'); idx > 0 && idx < len(line)-1 {
			u := strings.TrimSpace(line[:idx])
			p := line[idx+1:]
			if u != "" && !strings.ContainsAny(u, " \t") {
				return u, p
			}
		}
		return defaultUser, line
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err == nil {
			if u, p := parseCredLine(string(raw)); p != "" {
				return u, p
			}
		}
	}
	if env := strings.TrimSpace(os.Getenv("MERCURY_SWITCH_PASSWORD")); env != "" {
		return parseCredLine(env)
	}
	return defaultUser, ""
}

func newMercuryHTTPClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Timeout: 5 * time.Second,
		Jar:     jar,
	}
}

func mercuryHTTPGet(ctx context.Context, client *http.Client, baseURL, path string) (string, error) {
	var lastErr error
	backoff := 350 * time.Millisecond
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(backoff):
				backoff = backoff * 2
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Referer", baseURL+"/")
		req.Header.Set("User-Agent", "HomelabOS/3.0")
		req.Close = true
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("HTTP %d on %s", resp.StatusCode, path)
		}
		return string(body), nil
	}
	return "", lastErr
}

func parseMercuryLogonErrCode(html string) (code int, found bool) {
	m := reMercuryLogonInfo.FindStringSubmatch(html)
	if len(m) < 2 {
		return 0, false
	}
	parts := strings.Split(m[1], ",")
	if len(parts) == 0 {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, false
	}
	return v, true
}

func mercuryLogonErrText(code int) string {
	switch code {
	case 1:
		return "用户名或密码错误（请核对 mercury.pass）"
	case 2:
		return "当前账号不允许登录"
	case 3, 4:
		return "交换机登录会话数已满"
	case 5:
		return "登录会话超时"
	default:
		return fmt.Sprintf("登录被拒绝 (code=%d)", code)
	}
}

func mercuryProbeLanding(ctx context.Context, client *http.Client, baseURL string) (year int, encryptType int, ok bool) {
	body, err := mercuryHTTPGet(ctx, client, baseURL, "/")
	if err != nil {
		return 0, 0, false
	}
	if !strings.Contains(body, "logon.cgi") && !strings.Contains(body, "cryp_new.js") && !strings.Contains(body, "SystemInfoRpm") {
		return 0, 0, false
	}
	if m := reMercuryYear.FindStringSubmatch(body); len(m) >= 2 {
		year, _ = strconv.Atoi(m[1])
	}
	if m := reMercuryEncType.FindStringSubmatch(body); len(m) >= 2 {
		encryptType, _ = strconv.Atoi(m[1])
	}
	return year, encryptType, true
}

func mercuryLogin(ctx context.Context, client *http.Client, baseURL, username, password string, encryptType int) error {
	encoded := mercurySecurityEncode(password)
	if encryptType == 5 {
		encoded = mercuryMD5Hex(password)
	}
	// Exact form field order expected by Mercury/TP-Link Easy Smart /logon.cgi.
	payload := "username=" + url.QueryEscape(username) + "&password=" + url.QueryEscape(encoded) + "&logon=%E7%99%BB%E5%BD%95"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/logon.cgi", strings.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", baseURL+"/")
	req.Header.Set("Origin", baseURL)
	req.Header.Set("User-Agent", "HomelabOS/3.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return err
	}
	html := string(body)
	if code, found := parseMercuryLogonErrCode(html); found && code != 0 {
		return errors.New(mercuryLogonErrText(code))
	}
	return nil
}

func mercuryLogout(ctx context.Context, client *http.Client, baseURL string) {
	logoutCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	_, _ = mercuryHTTPGet(logoutCtx, client, baseURL, "/Logout.htm")
}

func extractJSStringArrayField(html, fieldName string) []string {
	re := regexp.MustCompile(`(?s)` + regexp.QuoteMeta(fieldName) + `\s*[:=]\s*\[([^\]]*)\]`)
	m := re.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil
	}
	reStr := regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
	matches := reStr.FindAllStringSubmatch(m[1], -1)
	out := make([]string, 0, len(matches))
	for _, item := range matches {
		if item[1] != "" {
			out = append(out, strings.TrimSpace(item[1]))
		} else {
			out = append(out, strings.TrimSpace(item[2]))
		}
	}
	return out
}

func extractJSIntArrayField(html, fieldName string) []int64 {
	re := regexp.MustCompile(`(?s)(?:var\s+)?` + regexp.QuoteMeta(fieldName) + `\s*[:=]\s*\[([^\]]*)\]`)
	m := re.FindStringSubmatch(html)
	if len(m) < 2 {
		return nil
	}
	parts := strings.Split(m[1], ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(strings.Trim(p, `"'`))
		if s == "" {
			continue
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	return out
}

func mercurySpeedLabel(code int64) (label string, mbps int) {
	switch code {
	case 0:
		return "未连接", 0
	case 1:
		return "自动协商", 0
	case 2:
		return "10M Half", 10
	case 3:
		return "10M Full", 10
	case 4:
		return "100M Half", 100
	case 5:
		return "100M Full", 100
	case 6:
		return "1G Full", 1000
	case 7:
		return "2.5G Full", 2500
	case 8:
		return "10G Full", 10000
	case 9:
		return "10G Full", 10000
	default:
		return fmt.Sprintf("速率代码 %d", code), 0
	}
}

func parseMercurySystemInfo(html string) (desc, mac, firmware, hardware string) {
	if arr := extractJSStringArrayField(html, "descriStr"); len(arr) > 0 {
		desc = arr[0]
	}
	if arr := extractJSStringArrayField(html, "macStr"); len(arr) > 0 {
		mac = strings.ToUpper(strings.ReplaceAll(arr[0], "-", ":"))
	}
	if arr := extractJSStringArrayField(html, "firmwareStr"); len(arr) > 0 {
		firmware = arr[0]
	}
	if arr := extractJSStringArrayField(html, "hardwareStr"); len(arr) > 0 {
		hardware = arr[0]
	}
	return desc, mac, firmware, hardware
}

func parseMercuryPorts(settingHTML, statsHTML string) (maxPorts int, ports []MercuryPortStatus) {
	for _, src := range []string{settingHTML, statsHTML} {
		if m := reMercuryMaxPortNum.FindStringSubmatch(src); len(m) >= 2 {
			if n, err := strconv.Atoi(m[1]); n > maxPorts && err == nil {
				maxPorts = n
			}
		}
	}
	state := extractJSIntArrayField(settingHTML, "state")
	if len(state) == 0 {
		state = extractJSIntArrayField(statsHTML, "state")
	}
	spdCfg := extractJSIntArrayField(settingHTML, "spd_cfg")
	spdAct := extractJSIntArrayField(settingHTML, "spd_act")
	fcCfg := extractJSIntArrayField(settingHTML, "fc_cfg")
	fcAct := extractJSIntArrayField(settingHTML, "fc_act")
	linkStatus := extractJSIntArrayField(statsHTML, "link_status")
	pkts := extractJSIntArrayField(statsHTML, "pkts")

	if maxPorts == 0 {
		for _, n := range []int{len(state), len(spdAct), len(linkStatus), len(pkts) / 4} {
			if n > maxPorts {
				maxPorts = n
			}
		}
	}
	if maxPorts <= 0 {
		return 0, nil
	}
	if maxPorts > 64 {
		maxPorts = 64
	}

	ports = make([]MercuryPortStatus, 0, maxPorts)
	for i := 0; i < maxPorts; i++ {
		p := MercuryPortStatus{
			Port:    i + 1,
			Enabled: true,
		}
		if i < len(state) {
			p.Enabled = state[i] != 0
		}
		if i < len(spdCfg) {
			cfgLbl, _ := mercurySpeedLabel(spdCfg[i])
			p.SpeedConfig = cfgLbl
		}
		actCode := int64(0)
		if i < len(spdAct) {
			actCode = spdAct[i]
		} else if i < len(linkStatus) {
			actCode = linkStatus[i]
		}
		actLbl, mbps := mercurySpeedLabel(actCode)
		p.SpeedActual = actLbl
		p.SpeedMbps = mbps
		p.LinkUp = p.Enabled && actCode >= 2
		if !p.Enabled {
			p.SpeedActual = "已禁用"
			p.SpeedMbps = 0
		}
		if i < len(fcCfg) {
			p.FlowControlCfg = fcCfg[i] != 0
		}
		if i < len(fcAct) {
			p.FlowControlAct = fcAct[i] != 0
		}
		base := i * 4
		if base+3 < len(pkts) {
			p.TxGoodPkt = pkts[base]
			p.TxBadPkt = pkts[base+1]
			p.RxGoodPkt = pkts[base+2]
			p.RxBadPkt = pkts[base+3]
		}
		ports = append(ports, p)
	}
	return maxPorts, ports
}

func collectMercurySwitchStatus(ctx context.Context, sw config.SwitchNode, dataDir string) SwitchDetailedStatus {
	baseURL := mercuryBaseURL(sw)
	st := SwitchDetailedStatus{
		ID:         sw.ID,
		Name:       sw.Name,
		Model:      sw.Model,
		Location:   sw.Location,
		IP:         sw.IP,
		MAC:        strings.ToUpper(strings.TrimSpace(sw.MAC)),
		Driver:     "mercury",
		WebURL:     baseURL + "/",
		PortalPath: "/embed/" + sw.ID + "/",
		CheckedAt:  time.Now().UnixMilli(),
	}
	if baseURL == "" {
		st.AuthStatus = "unreachable"
		st.Error = "missing switch IP"
		return st
	}

	mu := mercuryHostLock(baseURL)
	mu.Lock()
	defer mu.Unlock()

	client := newMercuryHTTPClient()
	year, encType, ok := mercuryProbeLanding(ctx, client, baseURL)
	if !ok {
		st.AuthStatus = "unreachable"
		st.Error = "Web 管理接口不可达"
		return st
	}
	st.Online = true
	st.FirmwareYear = year

	user, pass := resolveMercuryCredentials(sw, dataDir)
	if pass == "" {
		st.AuthStatus = "credentials_required"
		return st
	}

	if err := mercuryLogin(ctx, client, baseURL, user, pass, encType); err != nil {
		st.AuthStatus = "auth_failed"
		st.Error = err.Error()
		return st
	}
	defer mercuryLogout(ctx, client, baseURL)

	sysHTML, sysErr := mercuryHTTPGet(ctx, client, baseURL, "/SystemInfoRpm.htm")
	if sysErr != nil {
		st.AuthStatus = "auth_failed"
		st.Error = sysErr.Error()
		return st
	}
	if code, found := parseMercuryLogonErrCode(sysHTML); found && strings.Contains(sysHTML, "logon.cgi") {
		st.AuthStatus = "auth_failed"
		st.Error = mercuryLogonErrText(code)
		return st
	}

	st.AuthStatus = "authenticated"
	desc, mac, fw, hw := parseMercurySystemInfo(sysHTML)
	if desc != "" {
		st.Description = desc
		st.Model = desc
	}
	if mac != "" {
		st.MAC = mac
	}
	if fw != "" {
		st.Firmware = fw
	}
	if hw != "" {
		st.Hardware = hw
	}

	// Mercury embedded httpd handles one connection at a time; pace requests slightly to avoid EOF resets.
	pace := func() {
		select {
		case <-ctx.Done():
		case <-time.After(150 * time.Millisecond):
		}
	}
	pace()
	settingHTML, _ := mercuryHTTPGet(ctx, client, baseURL, "/PortSettingRpm.htm")
	pace()
	statsHTML, _ := mercuryHTTPGet(ctx, client, baseURL, "/PortStatisticsRpm.htm")
	maxPorts, ports := parseMercuryPorts(settingHTML, statsHTML)
	st.MaxPorts = maxPorts
	st.Ports = ports
	up := 0
	for _, p := range ports {
		if p.LinkUp {
			up++
		}
	}
	st.PortsUp = up
	return st
}

func CollectAllMercurySwitches(parent context.Context, site *config.SiteConfig, dataDir string) []SwitchDetailedStatus {
	nodes := resolveMercurySwitchNodes(site)
	if len(nodes) == 0 {
		return []SwitchDetailedStatus{}
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	var mu sync.Mutex
	out := make([]SwitchDetailedStatus, 0, len(nodes))
	for _, sw := range nodes {
		sw := sw
		wg.Add(1)
		go func() {
			defer func() {
				_ = recover()
				wg.Done()
			}()
			st := collectMercurySwitchStatus(ctx, sw, dataDir)
			mu.Lock()
			out = append(out, st)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func ExecuteMercurySwitchAction(ctx context.Context, site *config.SiteConfig, dataDir string, req MercurySwitchActionRequest) (map[string]any, error) {
	if site == nil {
		return nil, errors.New("site config unavailable")
	}
	nodes := resolveMercurySwitchNodes(site)
	var target *config.SwitchNode
	for i := range nodes {
		if strings.EqualFold(nodes[i].ID, strings.TrimSpace(req.SwitchID)) {
			target = &nodes[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("unknown switchId %q", req.SwitchID)
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "refresh" {
		st := collectMercurySwitchStatus(ctx, *target, dataDir)
		return map[string]any{"ok": st.Online, "switch": st}, nil
	}

	baseURL := mercuryBaseURL(*target)
	user, pass := resolveMercuryCredentials(*target, dataDir)
	if pass == "" {
		return nil, fmt.Errorf("missing Mercury switch password file for %s (create %s with chmod 600)", target.ID, filepath.Join(dataDir, "mercury.pass"))
	}

	mu := mercuryHostLock(baseURL)
	mu.Lock()
	defer mu.Unlock()

	client := newMercuryHTTPClient()
	_, encType, ok := mercuryProbeLanding(ctx, client, baseURL)
	if !ok {
		return nil, fmt.Errorf("switch %s web UI unreachable", target.ID)
	}
	if err := mercuryLogin(ctx, client, baseURL, user, pass, encType); err != nil {
		return nil, err
	}
	defer mercuryLogout(ctx, client, baseURL)

	switch action {
	case "set_port":
		if req.Port <= 0 || req.Port > 64 {
			return nil, errors.New("port must be between 1 and 64")
		}
		// Safe Read-Modify-Write: read current PortSettingRpm.htm first so unspecified settings stay intact.
		settingHTML, err := mercuryHTTPGet(ctx, client, baseURL, "/PortSettingRpm.htm")
		if err != nil {
			return nil, fmt.Errorf("read PortSettingRpm.htm failed: %w", err)
		}
		stateArr := extractJSIntArrayField(settingHTML, "state")
		spdCfgArr := extractJSIntArrayField(settingHTML, "spd_cfg")
		fcCfgArr := extractJSIntArrayField(settingHTML, "fc_cfg")
		idx := req.Port - 1
		if len(stateArr) > 0 && idx >= len(stateArr) {
			return nil, fmt.Errorf("port %d out of range (max %d)", req.Port, len(stateArr))
		}
		curState := int64(1)
		if idx < len(stateArr) {
			curState = stateArr[idx]
		}
		curSpd := int64(1)
		if idx < len(spdCfgArr) {
			curSpd = spdCfgArr[idx]
		}
		curFC := int64(0)
		if idx < len(fcCfgArr) {
			curFC = fcCfgArr[idx]
		}
		if req.Enabled != nil {
			if *req.Enabled {
				curState = 1
			} else {
				curState = 0
			}
		}
		if req.SpeedMode != nil {
			if *req.SpeedMode < 1 || *req.SpeedMode > 9 {
				return nil, errors.New("speedMode must be between 1 (Auto) and 9 (10G)")
			}
			curSpd = int64(*req.SpeedMode)
		}
		if req.FlowControl != nil {
			if *req.FlowControl {
				curFC = 1
			} else {
				curFC = 0
			}
		}
		q := url.Values{
			"portid":      {strconv.Itoa(req.Port)},
			"state":       {strconv.FormatInt(curState, 10)},
			"speed":       {strconv.FormatInt(curSpd, 10)},
			"flowcontrol": {strconv.FormatInt(curFC, 10)},
			"apply":       {"Apply"},
		}
		if _, err := mercuryHTTPGet(ctx, client, baseURL, "/port_setting.cgi?"+q.Encode()); err != nil {
			return nil, fmt.Errorf("port_setting.cgi failed: %w", err)
		}
		return map[string]any{
			"ok":          true,
			"switchId":    target.ID,
			"action":      "set_port",
			"port":        req.Port,
			"enabled":     curState != 0,
			"speedMode":   curSpd,
			"flowControl": curFC != 0,
		}, nil

	case "clear_stats":
		if _, err := mercuryHTTPGet(ctx, client, baseURL, "/port_statistics_set.cgi?clear=Clear"); err != nil {
			return nil, fmt.Errorf("clear_stats failed: %w", err)
		}
		return map[string]any{"ok": true, "switchId": target.ID, "action": "clear_stats"}, nil

	case "reboot":
		form := url.Values{"reboot_op": {"reboot"}, "save_op": {"false"}}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/reboot.cgi", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		httpReq.Header.Set("Referer", baseURL+"/")
		resp, err := client.Do(httpReq)
		if err != nil {
			return nil, err
		}
		_ = resp.Body.Close()
		return map[string]any{"ok": true, "switchId": target.ID, "action": "reboot"}, nil

	default:
		return nil, fmt.Errorf("unsupported switch action %q (allowed: refresh, set_port, clear_stats, reboot)", req.Action)
	}
}
