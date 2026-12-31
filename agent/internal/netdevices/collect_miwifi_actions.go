package netdevices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"homelab-agent/internal/config"
)

func ExecuteMiWiFiAction(ctx context.Context, site *config.SiteConfig, dataDir string, req MiWiFiActionRequest) (map[string]any, error) {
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
	if !IsMiWiFiAP(*target) {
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
		return executeMiWiFiSetWiFi(ctx, baseURL, target, pwd, req)
	default:
		return nil, fmt.Errorf("unsupported action %q (allowed: refresh, set_wifi, reboot)", req.Action)
	}
}

func executeMiWiFiSetWiFi(ctx context.Context, baseURL string, target *config.APNode, pwd string, req MiWiFiActionRequest) (map[string]any, error) {
	if req.WifiIndex != 1 && req.WifiIndex != 2 {
		return nil, errors.New("wifiIndex must be 1 (2.4G) or 2 (5G)")
	}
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
	curIdx := -1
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
		"ok": true, "apId": target.ID, "action": "set_wifi", "wifiIndex": req.WifiIndex,
		"channel": form.Get("channel"), "bandwidth": form.Get("bandwidth"),
		"txPower": form.Get("txpwr"), "enabled": form.Get("on") == "1",
	}, nil
}
