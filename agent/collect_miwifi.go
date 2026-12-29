package main

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
)

// Official Xiaomi MiWiFi web login salt (published in the router's /cgi-bin/luci/web login page).
const miwifiLoginSalt = "a2ffa5c9be07488bbb04a3a47d3c5f6a"

var miwifiHTTPClient = &http.Client{
	Timeout: 4 * time.Second,
}

type miwifiTokenEntry struct {
	token   string
	fetched time.Time
}

var (
	miwifiTokenMu sync.Mutex
	miwifiTokens  = map[string]miwifiTokenEntry{}
)

// APDetailedStatus is the unified status snapshot returned by GET /api/v2/aps and MCP homelab_aps_status.
type APDetailedStatus struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Model         string               `json:"model,omitempty"`
	Location      string               `json:"location,omitempty"`
	IP            string               `json:"ip"`
	MAC           string               `json:"mac,omitempty"`
	Driver        string               `json:"driver"`
	Online        bool                 `json:"online"`
	AuthStatus    string               `json:"authStatus"` // "authenticated" | "credentials_required" | "auth_failed" | "ssh" | "unreachable"
	Hardware      string               `json:"hardware,omitempty"`
	RomVersion    string               `json:"romVersion,omitempty"`
	RouterName    string               `json:"routerName,omitempty"`
	UptimeSec     int64                `json:"uptimeSec,omitempty"`
	CPULoad       float64              `json:"cpuLoad,omitempty"`
	CPUCores      int                  `json:"cpuCores,omitempty"`
	MemUsagePct   float64              `json:"memUsagePct,omitempty"`
	MemTotalText  string               `json:"memTotalText,omitempty"`
	OnlineClients int                  `json:"onlineClients"`
	Radios        []MiWiFiRadioSummary `json:"radios,omitempty"`
	Clients       []MiWiFiClientEntry  `json:"clients,omitempty"`
	Error         string               `json:"error,omitempty"`
	CheckedAt     int64                `json:"checkedAt"`
}

type MiWiFiRadioSummary struct {
	WifiIndex    int    `json:"wifiIndex"` // 1 = 2.4G, 2 = 5G
	Band         string `json:"band"`
	SSID         string `json:"ssid"`
	Channel      int    `json:"channel"`
	Bandwidth    string `json:"bandwidth,omitempty"`
	TxPower      string `json:"txPower,omitempty"` // "max" | "mid" | "min"
	Encryption   string `json:"encryption,omitempty"`
	Enabled      bool   `json:"enabled"`
	BSSID        string `json:"bssid,omitempty"`
	ClientsCount int    `json:"clientsCount"`
}

type MiWiFiClientEntry struct {
	MAC           string  `json:"mac"`
	IP            string  `json:"ip,omitempty"`
	Name          string  `json:"name,omitempty"`
	Band          string  `json:"band"` // "2.4g" | "5g" | "wired"
	Online        bool    `json:"online"`
	SignalDbm     int     `json:"signalDbm,omitempty"`
	UptimeSec     int64   `json:"uptimeSec,omitempty"`
	DownSpeedMbps float64 `json:"downSpeedMbps,omitempty"`
	UpSpeedMbps   float64 `json:"upSpeedMbps,omitempty"`
}

type MiWiFiActionRequest struct {
	APID      string `json:"apId"`
	Action    string `json:"action"` // "refresh" | "set_wifi" | "reboot"
	WifiIndex int    `json:"wifiIndex,omitempty"`
	Channel   int    `json:"channel,omitempty"`
	TxPower   string `json:"txPower,omitempty"`   // "max" | "mid" | "min"
	Bandwidth string `json:"bandwidth,omitempty"` // "0" | "20" | "40" | "80" | "160"
	Enabled   *bool  `json:"enabled,omitempty"`
}

func isMiWiFiAP(ap config.APNode) bool {
	if strings.EqualFold(strings.TrimSpace(ap.Driver), "miwifi") {
		return true
	}
	if strings.TrimSpace(ap.Driver) != "" || strings.TrimSpace(ap.SSHKeyPath) != "" {
		return false
	}
	low := strings.ToLower(ap.Model + " " + ap.Name)
	return strings.Contains(low, "ra72") || (strings.Contains(low, "xiaomi") && !strings.Contains(low, "openwrt"))
}

func miwifiBaseURL(ap config.APNode) string {
	ip := strings.TrimSpace(ap.IP)
	if ip == "" {
		return ""
	}
	if strings.HasPrefix(ip, "http://") || strings.HasPrefix(ip, "https://") {
		return strings.TrimRight(ip, "/")
	}
	return "http://" + ip
}

func resolveMiWiFiPassword(ap config.APNode, dataDir string) string {
	candidates := []string{}
	if p := strings.TrimSpace(ap.PasswordFile); p != "" {
		candidates = append(candidates, p)
	}
	if dataDir != "" {
		if ap.ID != "" {
			candidates = append(candidates, filepath.Join(dataDir, "miwifi-"+ap.ID+".pass"))
		}
		candidates = append(candidates, filepath.Join(dataDir, "miwifi.pass"))
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err == nil {
			pwd := strings.TrimSpace(string(raw))
			if pwd != "" {
				return pwd
			}
		}
	}
	return strings.TrimSpace(os.Getenv("MIWIFI_AP_PASSWORD"))
}

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func buildMiWiFiNonce(mac string) string {
	cleanMAC := strings.ToLower(strings.TrimSpace(mac))
	if cleanMAC == "" {
		cleanMAC = "00:00:00:00:00:00"
	}
	nBig, err := rand.Int(rand.Reader, big.NewInt(9000))
	rnd := int64(1000)
	if err == nil {
		rnd += nBig.Int64()
	}
	return fmt.Sprintf("0_%s_%d_%d", cleanMAC, time.Now().Unix(), rnd)
}

func miwifiLogin(ctx context.Context, baseURL, mac, password string) (string, error) {
	nonce := buildMiWiFiNonce(mac)
	oldPwd := sha1Hex(password + miwifiLoginSalt)
	loginPwd := sha1Hex(nonce + oldPwd)
	form := url.Values{
		"username": {"admin"},
		"password": {loginPwd},
		"logtype":  {"2"},
		"nonce":    {nonce},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/cgi-bin/luci/api/xqsystem/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := miwifiHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", err
	}
	var out struct {
		Code  int    `json:"code"`
		Token string `json:"token"`
		Msg   string `json:"msg"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("miwifi login decode failed: %w", err)
	}
	if out.Code != 0 || strings.TrimSpace(out.Token) == "" {
		return "", fmt.Errorf("miwifi login rejected (code=%d msg=%s)", out.Code, out.Msg)
	}
	return out.Token, nil
}

func miwifiGetToken(ctx context.Context, baseURL, mac, password string, forceRefresh bool) (string, error) {
	miwifiTokenMu.Lock()
	if !forceRefresh {
		if ent, ok := miwifiTokens[baseURL]; ok && ent.token != "" && time.Since(ent.fetched) < 20*time.Minute {
			miwifiTokenMu.Unlock()
			return ent.token, nil
		}
	}
	miwifiTokenMu.Unlock()

	tok, err := miwifiLogin(ctx, baseURL, mac, password)
	if err != nil {
		return "", err
	}
	miwifiTokenMu.Lock()
	miwifiTokens[baseURL] = miwifiTokenEntry{token: tok, fetched: time.Now()}
	miwifiTokenMu.Unlock()
	return tok, nil
}

func miwifiAuthedRequest(ctx context.Context, baseURL, mac, password, method, apiPath string, form url.Values) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := miwifiGetToken(ctx, baseURL, mac, password, attempt > 0)
		if err != nil {
			return nil, err
		}
		target := fmt.Sprintf("%s/cgi-bin/luci/;stok=%s/api/%s", baseURL, url.PathEscape(tok), strings.TrimPrefix(apiPath, "/"))
		var bodyReader io.Reader
		if method == http.MethodPost && form != nil {
			bodyReader = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
		if err != nil {
			return nil, err
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := miwifiHTTPClient.Do(req)
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		var probe struct {
			Code int `json:"code"`
		}
		if json.Unmarshal(data, &probe) == nil && probe.Code == 401 && attempt == 0 {
			continue
		}
		return data, nil
	}
	return nil, errors.New("miwifi auth failed after retry")
}

func fetchMiWiFiInitInfo(ctx context.Context, baseURL string) (hardware, romVersion, routerName string, ok bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/cgi-bin/luci/api/xqsystem/init_info", nil)
	if err != nil {
		return "", "", "", false
	}
	resp, err := miwifiHTTPClient.Do(req)
	if err != nil {
		return "", "", "", false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", "", "", false
	}
	var info struct {
		Code       int    `json:"code"`
		Hardware   string `json:"hardware"`
		RomVersion string `json:"romversion"`
		RouterName string `json:"routername"`
	}
	if json.Unmarshal(body, &info) != nil || info.Code != 0 {
		return "", "", "", false
	}
	return info.Hardware, info.RomVersion, info.RouterName, true
}

func parseMiWiFiFlexFloat(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v
	}
	return 0
}

func parseMiWiFiFlexInt(raw json.RawMessage) int {
	return int(parseMiWiFiFlexFloat(raw))
}

func parseMiWiFiBand(typ int) string {
	switch typ {
	case 1:
		return "2.4g"
	case 2, 3, 6:
		return "5g"
	default:
		return "wired"
	}
}

func collectMiWiFiAPStatus(ctx context.Context, ap config.APNode, dataDir string) APDetailedStatus {
	st := APDetailedStatus{
		ID:        ap.ID,
		Name:      ap.Name,
		Model:     ap.Model,
		Location:  ap.Location,
		IP:        ap.IP,
		MAC:       strings.ToUpper(strings.TrimSpace(ap.MAC)),
		Driver:    "miwifi",
		CheckedAt: time.Now().UnixMilli(),
	}
	baseURL := miwifiBaseURL(ap)
	if baseURL == "" {
		st.AuthStatus = "unreachable"
		st.Error = "missing AP IP"
		return st
	}
	hw, rom, rname, ok := fetchMiWiFiInitInfo(ctx, baseURL)
	if !ok {
		st.AuthStatus = "unreachable"
		st.Error = "init_info probe failed"
		return st
	}
	st.Online = true
	st.Hardware = hw
	st.RomVersion = rom
	st.RouterName = rname

	pwd := resolveMiWiFiPassword(ap, dataDir)
	if pwd == "" {
		st.AuthStatus = "credentials_required"
		return st
	}

	// 1. misystem/status
	statusRaw, err := miwifiAuthedRequest(ctx, baseURL, ap.MAC, pwd, http.MethodGet, "misystem/status", nil)
	if err != nil {
		st.AuthStatus = "auth_failed"
		st.Error = err.Error()
		return st
	}
	st.AuthStatus = "authenticated"
	var sysStatus struct {
		Code int `json:"code"`
		CPU  struct {
			Core int             `json:"core"`
			Load json.RawMessage `json:"load"`
		} `json:"cpu"`
		Mem struct {
			Usage json.RawMessage `json:"usage"`
			Total string          `json:"total"`
		} `json:"mem"`
		Count struct {
			Online json.RawMessage `json:"online"`
		} `json:"count"`
		UpTime json.RawMessage `json:"upTime"`
	}
	if json.Unmarshal(statusRaw, &sysStatus) == nil && sysStatus.Code == 0 {
		st.CPUCores = sysStatus.CPU.Core
		st.CPULoad = round2(parseMiWiFiFlexFloat(sysStatus.CPU.Load))
		memUsage := parseMiWiFiFlexFloat(sysStatus.Mem.Usage)
		if memUsage > 0 && memUsage <= 1.0 {
			memUsage *= 100.0
		}
		st.MemUsagePct = round1(memUsage)
		st.MemTotalText = strings.TrimSpace(sysStatus.Mem.Total)
		st.UptimeSec = int64(parseMiWiFiFlexFloat(sysStatus.UpTime))
		st.OnlineClients = parseMiWiFiFlexInt(sysStatus.Count.Online)
	}

	// 2. misystem/devicelist
	devRaw, err := miwifiAuthedRequest(ctx, baseURL, ap.MAC, pwd, http.MethodGet, "misystem/devicelist", nil)
	if err == nil {
		var devResp struct {
			Code int `json:"code"`
			List []struct {
				MAC    string          `json:"mac"`
				Name   string          `json:"name"`
				Oname  string          `json:"oname"`
				Online json.RawMessage `json:"online"`
				Type   json.RawMessage `json:"type"`
				IP     []struct {
					IP        string          `json:"ip"`
					DownSpeed json.RawMessage `json:"downspeed"`
					UpSpeed   json.RawMessage `json:"upspeed"`
					Online    json.RawMessage `json:"online"`
				} `json:"ip"`
				Statistics struct {
					DownSpeed json.RawMessage `json:"downspeed"`
					UpSpeed   json.RawMessage `json:"upspeed"`
					Online    json.RawMessage `json:"online"`
				} `json:"statistics"`
				Signal json.RawMessage `json:"signal"`
			} `json:"list"`
		}
		if json.Unmarshal(devRaw, &devResp) == nil && devResp.Code == 0 {
			onlineCount := 0
			for _, item := range devResp.List {
				isOnline := parseMiWiFiFlexInt(item.Online) != 0
				if !isOnline {
					continue
				}
				onlineCount++
				name := strings.TrimSpace(item.Name)
				if name == "" {
					name = strings.TrimSpace(item.Oname)
				}
				ipAddr := ""
				downBps := parseMiWiFiFlexFloat(item.Statistics.DownSpeed)
				upBps := parseMiWiFiFlexFloat(item.Statistics.UpSpeed)
				upSec := int64(parseMiWiFiFlexFloat(item.Statistics.Online))
				if len(item.IP) > 0 {
					ipAddr = strings.TrimSpace(item.IP[0].IP)
					if downBps == 0 {
						downBps = parseMiWiFiFlexFloat(item.IP[0].DownSpeed)
					}
					if upBps == 0 {
						upBps = parseMiWiFiFlexFloat(item.IP[0].UpSpeed)
					}
					if upSec == 0 {
						upSec = int64(parseMiWiFiFlexFloat(item.IP[0].Online))
					}
				}
				st.Clients = append(st.Clients, MiWiFiClientEntry{
					MAC:           strings.ToUpper(strings.TrimSpace(item.MAC)),
					IP:            ipAddr,
					Name:          name,
					Band:          parseMiWiFiBand(parseMiWiFiFlexInt(item.Type)),
					Online:        true,
					SignalDbm:     parseMiWiFiFlexInt(item.Signal),
					UptimeSec:     upSec,
					DownSpeedMbps: round4(downBps * 8.0 / 1e6),
					UpSpeedMbps:   round4(upBps * 8.0 / 1e6),
				})
			}
			if onlineCount > 0 {
				st.OnlineClients = onlineCount
			}
		}
	}

	// 2b. Wired-AP fallback: xqnetwork/wifi_connect_devices when misystem/devicelist returns 0 clients.
	if len(st.Clients) == 0 {
		wdevRaw, wdevErr := miwifiAuthedRequest(ctx, baseURL, ap.MAC, pwd, http.MethodGet, "xqnetwork/wifi_connect_devices", nil)
		if wdevErr == nil {
			var wdevResp struct {
				Code int `json:"code"`
				List []struct {
					MAC       string          `json:"mac"`
					IP        string          `json:"ip"`
					Name      string          `json:"name"`
					Oname     string          `json:"oname"`
					Type      json.RawMessage `json:"type"`
					Band      string          `json:"band"`
					Signal    json.RawMessage `json:"signal"`
					Online    json.RawMessage `json:"online"`
					DownSpeed json.RawMessage `json:"downspeed"`
					UpSpeed   json.RawMessage `json:"upspeed"`
				} `json:"list"`
			}
			if json.Unmarshal(wdevRaw, &wdevResp) == nil && wdevResp.Code == 0 && len(wdevResp.List) > 0 {
				for _, item := range wdevResp.List {
					mac := strings.ToUpper(strings.TrimSpace(item.MAC))
					if mac == "" {
						continue
					}
					name := strings.TrimSpace(item.Name)
					if name == "" {
						name = strings.TrimSpace(item.Oname)
					}
					band := strings.ToLower(strings.TrimSpace(item.Band))
					if band == "" {
						band = parseMiWiFiBand(parseMiWiFiFlexInt(item.Type))
					}
					st.Clients = append(st.Clients, MiWiFiClientEntry{
						MAC:           mac,
						IP:            strings.TrimSpace(item.IP),
						Name:          name,
						Band:          band,
						Online:        true,
						SignalDbm:     parseMiWiFiFlexInt(item.Signal),
						UptimeSec:     int64(parseMiWiFiFlexFloat(item.Online)),
						DownSpeedMbps: round4(parseMiWiFiFlexFloat(item.DownSpeed) * 8.0 / 1e6),
						UpSpeedMbps:   round4(parseMiWiFiFlexFloat(item.UpSpeed) * 8.0 / 1e6),
					})
				}
				st.OnlineClients = len(st.Clients)
			}
		}
	}

	// 3. xqnetwork/wifi_detail_all
	wifiRaw, err := miwifiAuthedRequest(ctx, baseURL, ap.MAC, pwd, http.MethodGet, "xqnetwork/wifi_detail_all", nil)
	if err == nil {
		var wifiResp struct {
			Code int `json:"code"`
			Info []struct {
				SSID        string          `json:"ssid"`
				Status      json.RawMessage `json:"status"`
				Channel     json.RawMessage `json:"channel"`
				Bandwidth   json.RawMessage `json:"bandwidth"`
				Txpwr       string          `json:"txpwr"`
				Encryption  string          `json:"encryption"`
				BSSID       string          `json:"bssid"`
				WifiIndex   json.RawMessage `json:"wifiIndex"`
				ChannelInfo struct {
					Channel   json.RawMessage `json:"channel"`
					Bandwidth json.RawMessage `json:"bandwidth"`
				} `json:"channelInfo"`
			} `json:"info"`
		}
		if json.Unmarshal(wifiRaw, &wifiResp) == nil && wifiResp.Code == 0 {
			for idx, w := range wifiResp.Info {
				wIdx := parseMiWiFiFlexInt(w.WifiIndex)
				if wIdx <= 0 {
					wIdx = idx + 1
				}
				ch := parseMiWiFiFlexInt(w.Channel)
				if ch == 0 {
					ch = parseMiWiFiFlexInt(w.ChannelInfo.Channel)
				}
				bw := strings.Trim(strings.TrimSpace(string(w.Bandwidth)), `"`)
				if bw == "" || bw == "0" {
					bw = strings.Trim(strings.TrimSpace(string(w.ChannelInfo.Bandwidth)), `"`)
				}
				band := "2.4 GHz"
				bandKey := "2.4g"
				if wIdx == 2 || ch > 14 {
					band = "5 GHz"
					bandKey = "5g"
				}
				cnt := 0
				for _, c := range st.Clients {
					if c.Band == bandKey {
						cnt++
					}
				}
				st.Radios = append(st.Radios, MiWiFiRadioSummary{
					WifiIndex:    wIdx,
					Band:         band,
					SSID:         strings.TrimSpace(w.SSID),
					Channel:      ch,
					Bandwidth:    bw,
					TxPower:      strings.TrimSpace(w.Txpwr),
					Encryption:   strings.TrimSpace(w.Encryption),
					Enabled:      parseMiWiFiFlexInt(w.Status) != 0,
					BSSID:        strings.ToUpper(strings.TrimSpace(w.BSSID)),
					ClientsCount: cnt,
				})
			}
		}
	}
	return st
}

// collectAllMiWiFiTelemetry gathers client & radio maps from all MiWiFi APs in site.json.
func collectAllMiWiFiTelemetry(parent context.Context, site *config.SiteConfig, dataDir string) (map[string]apClientInfo, []RadioTelemetry, []APDetailedStatus) {
	clients := make(map[string]apClientInfo)
	var radios []RadioTelemetry
	var statuses []APDetailedStatus
	if site == nil || len(site.APNodes) == 0 {
		return clients, radios, statuses
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, ap := range site.APNodes {
		if !isMiWiFiAP(ap) {
			continue
		}
		ap := ap
		wg.Add(1)
		go func() {
			defer func() {
				_ = recover()
				wg.Done()
			}()
			st := collectMiWiFiAPStatus(ctx, ap, dataDir)
			mu.Lock()
			defer mu.Unlock()
			statuses = append(statuses, st)
			for _, c := range st.Clients {
				if c.MAC == "" || !c.Online {
					continue
				}
				ssid := ap.UplinkSSID
				for _, r := range st.Radios {
					if (c.Band == "5g" && r.Band == "5 GHz") || (c.Band == "2.4g" && r.Band == "2.4 GHz") {
						if r.SSID != "" {
							ssid = r.SSID
						}
					}
				}
				clients[c.MAC] = apClientInfo{
					Ifname:     fmt.Sprintf("%s:%s", ap.ID, c.Band),
					UplinkNode: ap.ID,
					Band:       c.Band,
					SSID:       ssid,
					Hostname:   c.Name,
					Online:     true,
					SignalDbm:  c.SignalDbm,
					UptimeSec:  c.UptimeSec,
					RxMbps:     c.DownSpeedMbps,
					TxMbps:     c.UpSpeedMbps,
				}
			}
			for _, r := range st.Radios {
				if !r.Enabled && r.SSID == "" {
					continue
				}
				bwInt, _ := strconv.Atoi(r.Bandwidth)
				radios = append(radios, RadioTelemetry{
					Iface:        fmt.Sprintf("%s:wifi%d", ap.ID, r.WifiIndex),
					Band:         r.Band,
					SSID:         r.SSID,
					Channel:      r.Channel,
					WidthMHz:     bwInt,
					ClientsCount: r.ClientsCount,
				})
			}
		}()
	}
	wg.Wait()
	return clients, radios, statuses
}

func executeMiWiFiAction(ctx context.Context, site *config.SiteConfig, dataDir string, req MiWiFiActionRequest) (map[string]any, error) {
	if site == nil {
		return nil, errors.New("site config unavailable")
	}
	var target *config.APNode
	for i := range site.APNodes {
		if strings.EqualFold(site.APNodes[i].ID, strings.TrimSpace(req.APID)) {
			target = &site.APNodes[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("unknown AP id %q", req.APID)
	}
	if !isMiWiFiAP(*target) {
		return nil, fmt.Errorf("AP %q does not use miwifi driver", target.ID)
	}
	baseURL := miwifiBaseURL(*target)
	pwd := resolveMiWiFiPassword(*target, dataDir)
	if pwd == "" {
		return nil, fmt.Errorf("missing MiWiFi password file for %s (create %s with chmod 600)", target.ID, filepath.Join(dataDir, "miwifi.pass"))
	}

	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "refresh":
		st := collectMiWiFiAPStatus(ctx, *target, dataDir)
		return map[string]any{"ok": st.Online, "ap": st}, nil
	case "reboot":
		raw, err := miwifiAuthedRequest(ctx, baseURL, target.MAC, pwd, http.MethodGet, "xqsystem/reboot", nil)
		if err != nil {
			return nil, err
		}
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(raw, &out) == nil && out.Code != 0 {
			return nil, fmt.Errorf("miwifi reboot failed (code=%d msg=%s)", out.Code, out.Msg)
		}
		return map[string]any{"ok": true, "apId": target.ID, "action": "reboot"}, nil
	case "set_wifi":
		if req.WifiIndex != 1 && req.WifiIndex != 2 {
			return nil, errors.New("wifiIndex must be 1 (2.4G) or 2 (5G)")
		}
		// Safe Read-Modify-Write: fetch current radio config from xqnetwork/wifi_detail_all
		// so SSID, passphrase, encryption, hidden flag, and unmodified fields are preserved
		// (Xiaomi's xqnetwork/set_wifi validates ssid via XQWifiUtil.checkSSID).
		wifiRaw, err := miwifiAuthedRequest(ctx, baseURL, target.MAC, pwd, http.MethodGet, "xqnetwork/wifi_detail_all", nil)
		if err != nil {
			return nil, fmt.Errorf("read current wifi config failed: %w", err)
		}
		var wifiResp struct {
			Code int `json:"code"`
			Info []struct {
				SSID        string          `json:"ssid"`
				Password    string          `json:"password"`
				Encryption  string          `json:"encryption"`
				Hidden      json.RawMessage `json:"hidden"`
				Status      json.RawMessage `json:"status"`
				Channel     json.RawMessage `json:"channel"`
				Bandwidth   json.RawMessage `json:"bandwidth"`
				Txpwr       string          `json:"txpwr"`
				WifiIndex   json.RawMessage `json:"wifiIndex"`
				ChannelInfo struct {
					Channel   json.RawMessage `json:"channel"`
					Bandwidth json.RawMessage `json:"bandwidth"`
				} `json:"channelInfo"`
			} `json:"info"`
		}
		if err := json.Unmarshal(wifiRaw, &wifiResp); err != nil || wifiResp.Code != 0 {
			return nil, fmt.Errorf("decode current wifi config failed (code=%d)", wifiResp.Code)
		}
		var curIdx = -1
		for i, w := range wifiResp.Info {
			idx := parseMiWiFiFlexInt(w.WifiIndex)
			if idx <= 0 {
				idx = i + 1
			}
			if idx == req.WifiIndex {
				curIdx = i
				break
			}
		}
		if curIdx < 0 {
			return nil, fmt.Errorf("wifiIndex %d not found on %s", req.WifiIndex, target.ID)
		}
		cur := wifiResp.Info[curIdx]
		curCh := parseMiWiFiFlexInt(cur.Channel)
		if curCh == 0 {
			curCh = parseMiWiFiFlexInt(cur.ChannelInfo.Channel)
		}
		curBW := strings.Trim(strings.TrimSpace(string(cur.Bandwidth)), `"`)
		if curBW == "" || curBW == "0" {
			curBW = strings.Trim(strings.TrimSpace(string(cur.ChannelInfo.Bandwidth)), `"`)
		}
		curOn := "1"
		if parseMiWiFiFlexInt(cur.Status) == 0 {
			curOn = "0"
		}
		curHidden := "0"
		if parseMiWiFiFlexInt(cur.Hidden) != 0 {
			curHidden = "1"
		}

		form := url.Values{
			"wifiIndex":  {strconv.Itoa(req.WifiIndex)},
			"ssid":       {strings.TrimSpace(cur.SSID)},
			"encryption": {strings.TrimSpace(cur.Encryption)},
			"hidden":     {curHidden},
			"on":         {curOn},
		}
		if cur.Password != "" {
			form.Set("pwd", cur.Password)
		}
		if curCh > 0 {
			form.Set("channel", strconv.Itoa(curCh))
		}
		if curBW != "" {
			form.Set("bandwidth", curBW)
		}
		if strings.TrimSpace(cur.Txpwr) != "" {
			form.Set("txpwr", strings.TrimSpace(cur.Txpwr))
		}
		if req.Enabled != nil {
			if *req.Enabled {
				form.Set("on", "1")
			} else {
				form.Set("on", "0")
			}
		}
		if req.Channel > 0 {
			form.Set("channel", strconv.Itoa(req.Channel))
		}
		if req.Bandwidth != "" {
			form.Set("bandwidth", strings.TrimSpace(req.Bandwidth))
		}
		if req.TxPower != "" {
			tx := strings.ToLower(strings.TrimSpace(req.TxPower))
			if tx != "max" && tx != "mid" && tx != "min" {
				return nil, errors.New("txPower must be max, mid, or min")
			}
			form.Set("txpwr", tx)
		}
		raw, err := miwifiAuthedRequest(ctx, baseURL, target.MAC, pwd, http.MethodPost, "xqnetwork/set_wifi", form)
		if err != nil {
			return nil, err
		}
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(raw, &out) == nil && out.Code != 0 {
			return nil, fmt.Errorf("miwifi set_wifi failed (code=%d msg=%s)", out.Code, out.Msg)
		}
		return map[string]any{
			"ok":        true,
			"apId":      target.ID,
			"action":    "set_wifi",
			"wifiIndex": req.WifiIndex,
			"channel":   form.Get("channel"),
			"bandwidth": form.Get("bandwidth"),
			"txPower":   form.Get("txpwr"),
			"enabled":   form.Get("on") == "1",
		}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q (allowed: refresh, set_wifi, reboot)", req.Action)
	}
}
