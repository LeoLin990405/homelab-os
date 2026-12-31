package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

const openWrtAPProbeScript = `for i in $(iw dev 2>/dev/null | awk '$1=="Interface"{print $2}'); do
echo "===IF:$i==="
iwinfo "$i" info 2>/dev/null
iw dev "$i" info 2>/dev/null | grep -E "channel|txpower"
echo "===ASSOC:$i==="
iwinfo "$i" assoclist 2>/dev/null
done`

type openWrtAPResult struct {
	clients map[string]apClientInfo
	radios  []RadioTelemetry
	status  APDetailedStatus
	fetched time.Time
}

var (
	openWrtAPMu    sync.Mutex
	openWrtAPCache = map[string]openWrtAPResult{}
	openWrtAPTTL   = 8 * time.Second
	openWrtAPExec  = runOpenWrtAPSSH
)

var (
	reOWEssid   = regexp.MustCompile(`ESSID:\s*"([^"]*)"`)
	reOWBSSID   = regexp.MustCompile(`Access Point:\s*([0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5})`)
	reOWChannel = regexp.MustCompile(`Channel:\s*(\d+)\s*\(([0-9.]+)\s*GHz\)`)
	reOWWidth   = regexp.MustCompile(`(?:HT Mode:\s*[A-Z]+|width:\s*)(\d+)`)
	reOWTxPower = regexp.MustCompile(`Tx-Power:\s*(-?\d+)\s*dBm`)
	reOWNoise   = regexp.MustCompile(`Noise:\s*(-?\d+)\s*dBm`)
	reOWBitRate = regexp.MustCompile(`Bit Rate:\s*([0-9.]+)\s*MBit/s`)
	reOWEnc     = regexp.MustCompile(`Encryption:\s*(.+)$`)
	reOWStaHead = regexp.MustCompile(`^([0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5})\s+(-?\d+)\s*dBm\s*/\s*(-?\d+)\s*dBm\s*\(SNR\s*(\d+)\)`)
	reOWStaRate = regexp.MustCompile(`^(RX|TX):\s*([0-9.]+)\s*MBit/s`)
)

func isOpenWrtSSHAP(ap config.APNode) bool {
	drv := strings.ToLower(strings.TrimSpace(ap.Driver))
	if drv == "miwifi" || isMiWiFiAP(ap) {
		return false
	}
	return drv == "openwrt-ssh" || drv == "" || strings.Contains(strings.ToLower(ap.Model), "openwrt")
}

func resolveOpenWrtAPKey(ap config.APNode) string {
	candidates := []string{}
	if p := strings.TrimSpace(ap.SSHKeyPath); p != "" {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "/root/.ssh/id_ed25519")
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func runOpenWrtAPSSH(ctx context.Context, ip, keyPath, script string) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	target := "root@" + ip
	if _, err := os.Stat("/usr/bin/dbclient"); err == nil {
		args := []string{"-y", "-i", keyPath, target, script}
		out, err := sysx.Command(tctx, "/usr/bin/dbclient", args...).Output()
		return string(out), err
	}
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=3",
		"-i", keyPath,
		target,
		script,
	}
	out, err := sysx.Command(tctx, "/usr/bin/ssh", args...).Output()
	return string(out), err
}

type parsedOpenWrtIf struct {
	ifname     string
	ssid       string
	bssid      string
	channel    int
	freqGHz    float64
	widthMHz   int
	txPowerDbm int
	noiseDbm   int
	maxRate    float64
	encryption string
	stations   []MiWiFiClientEntry
}

func (it *parsedOpenWrtIf) is24G() bool {
	return (it.channel > 0 && it.channel <= 14) || (it.freqGHz > 0 && it.freqGHz < 3.0)
}

func (it *parsedOpenWrtIf) applyInfoLine(trim string) {
	if m := reOWEssid.FindStringSubmatch(trim); m != nil {
		it.ssid = m[1]
	}
	if m := reOWBSSID.FindStringSubmatch(trim); m != nil {
		it.bssid = strings.ToUpper(m[1])
	}
	if m := reOWChannel.FindStringSubmatch(trim); m != nil {
		it.channel, _ = strconv.Atoi(m[1])
		it.freqGHz, _ = strconv.ParseFloat(m[2], 64)
	}
	if m := reOWWidth.FindStringSubmatch(trim); m != nil && it.widthMHz == 0 {
		it.widthMHz, _ = strconv.Atoi(m[1])
	}
	if m := reOWTxPower.FindStringSubmatch(trim); m != nil {
		it.txPowerDbm, _ = strconv.Atoi(m[1])
	}
	if m := reOWNoise.FindStringSubmatch(trim); m != nil {
		it.noiseDbm, _ = strconv.Atoi(m[1])
	}
	if m := reOWBitRate.FindStringSubmatch(trim); m != nil {
		it.maxRate, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := reOWEnc.FindStringSubmatch(trim); m != nil {
		it.encryption = strings.TrimSpace(m[1])
	}
}

func buildOpenWrtAPStatus(ap config.APNode, items []*parsedOpenWrtIf) ([]RadioTelemetry, APDetailedStatus) {
	var radios []RadioTelemetry
	var summaries []MiWiFiRadioSummary
	var clientList []MiWiFiClientEntry

	for _, it := range items {
		bandLabel, bandShort, wifiIdx := "5 GHz", "5g", 2
		if it.is24G() {
			bandLabel, bandShort, wifiIdx = "2.4 GHz", "2.4g", 1
		}
		freqStr, bwStr, txStr := "", "", ""
		if it.freqGHz > 0 {
			freqStr = fmt.Sprintf("%.3f", it.freqGHz)
		}
		if it.widthMHz > 0 {
			bwStr = strconv.Itoa(it.widthMHz)
		}
		if it.txPowerDbm > 0 {
			txStr = fmt.Sprintf("%d dBm", it.txPowerDbm)
		}
		radios = append(radios, RadioTelemetry{
			Iface: it.ifname, SSID: it.ssid, Band: bandShort, Channel: it.channel,
			FreqGHz: freqStr, WidthMHz: it.widthMHz, TxPowerDbm: it.txPowerDbm,
			NoiseFloorDbm: it.noiseDbm, MaxRateMbps: it.maxRate, ClientsCount: len(it.stations),
		})
		summaries = append(summaries, MiWiFiRadioSummary{
			WifiIndex: wifiIdx, Band: bandLabel, SSID: it.ssid, Channel: it.channel,
			Bandwidth: bwStr, TxPower: txStr, Encryption: it.encryption,
			Enabled: true, BSSID: it.bssid, ClientsCount: len(it.stations),
		})
		clientList = append(clientList, it.stations...)
	}

	sort.Slice(summaries, func(i, j int) bool { return summaries[i].WifiIndex < summaries[j].WifiIndex })
	sort.Slice(clientList, func(i, j int) bool { return clientList[i].MAC < clientList[j].MAC })

	st := APDetailedStatus{
		ID: ap.ID, Name: ap.Name, Model: ap.Model, Location: ap.Location,
		IP: ap.IP, MAC: strings.ToUpper(strings.TrimSpace(ap.MAC)),
		Driver: "openwrt-ssh", Online: true, AuthStatus: "ssh",
		OnlineClients: len(clientList), Radios: summaries, Clients: clientList,
		CheckedAt: time.Now().UnixMilli(),
	}
	return radios, st
}

func parseOpenWrtAPProbe(ap config.APNode, raw string) (map[string]apClientInfo, []RadioTelemetry, APDetailedStatus, bool) {
	clients := map[string]apClientInfo{}
	var items []*parsedOpenWrtIf
	var cur *parsedOpenWrtIf
	inAssoc := false
	var curSta *MiWiFiClientEntry
	curStaSNR := 0

	flushSta := func() {
		if cur == nil || curSta == nil {
			return
		}
		cur.stations = append(cur.stations, *curSta)
		bandKey := "5g"
		if cur.is24G() {
			bandKey = "2.4g"
		}
		linkMbps := int(math.Round(curSta.DownSpeedMbps))
		if linkMbps <= 0 {
			linkMbps = int(math.Round(curSta.UpSpeedMbps))
		}
		clients[strings.ToUpper(strings.TrimSpace(curSta.MAC))] = apClientInfo{
			Ifname: cur.ifname, UplinkNode: ap.ID, Band: bandKey, SSID: cur.ssid,
			Online: true, SignalDbm: curSta.SignalDbm, SNR: curStaSNR, LinkSpeedMbps: linkMbps,
		}
		curSta = nil
		curStaSNR = 0
	}

	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "===IF:") && strings.HasSuffix(trim, "===") {
			flushSta()
			cur = &parsedOpenWrtIf{ifname: strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trim, "===IF:"), "==="))}
			items = append(items, cur)
			inAssoc = false
			continue
		}
		if strings.HasPrefix(trim, "===ASSOC:") && strings.HasSuffix(trim, "===") {
			flushSta()
			inAssoc = true
			continue
		}
		if cur == nil || trim == "" {
			continue
		}
		if !inAssoc {
			cur.applyInfoLine(trim)
			continue
		}
		if m := reOWStaHead.FindStringSubmatch(trim); m != nil {
			flushSta()
			sig, _ := strconv.Atoi(m[2])
			snr, _ := strconv.Atoi(m[4])
			bandKey := "5g"
			if cur.is24G() {
				bandKey = "2.4g"
			}
			curSta = &MiWiFiClientEntry{MAC: strings.ToUpper(m[1]), Band: bandKey, Online: true, SignalDbm: sig}
			curStaSNR = snr
			continue
		}
		if curSta != nil {
			if m := reOWStaRate.FindStringSubmatch(trim); m != nil {
				v, _ := strconv.ParseFloat(m[2], 64)
				if m[1] == "TX" {
					curSta.DownSpeedMbps = math.Round(v*10) / 10
				} else {
					curSta.UpSpeedMbps = math.Round(v*10) / 10
				}
			}
		}
	}
	flushSta()

	if len(items) == 0 {
		return nil, nil, APDetailedStatus{}, false
	}
	radios, st := buildOpenWrtAPStatus(ap, items)
	return clients, radios, st, true
}

func collectAllOpenWrtAPTelemetry(ctx context.Context, site *config.SiteConfig) (map[string]apClientInfo, []RadioTelemetry, map[string]APDetailedStatus) {
	allClients := map[string]apClientInfo{}
	var allRadios []RadioTelemetry
	statuses := map[string]APDetailedStatus{}
	if site == nil {
		return allClients, allRadios, statuses
	}

	now := time.Now()
	for _, ap := range site.APNodes {
		if !isOpenWrtSSHAP(ap) || strings.TrimSpace(ap.IP) == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(ap.ID))
		openWrtAPMu.Lock()
		cached, hit := openWrtAPCache[key]
		openWrtAPMu.Unlock()
		if hit && now.Sub(cached.fetched) < openWrtAPTTL {
			for mac, c := range cached.clients {
				allClients[mac] = c
			}
			allRadios = append(allRadios, cached.radios...)
			statuses[key] = cached.status
			continue
		}

		keyPath := resolveOpenWrtAPKey(ap)
		if keyPath == "" {
			continue
		}
		raw, err := openWrtAPExec(ctx, strings.TrimSpace(ap.IP), keyPath, openWrtAPProbeScript)
		if err != nil || strings.TrimSpace(raw) == "" {
			continue
		}
		cs, rs, st, ok := parseOpenWrtAPProbe(ap, raw)
		if !ok {
			continue
		}
		openWrtAPMu.Lock()
		openWrtAPCache[key] = openWrtAPResult{clients: cs, radios: rs, status: st, fetched: now}
		openWrtAPMu.Unlock()
		for mac, c := range cs {
			allClients[mac] = c
		}
		allRadios = append(allRadios, rs...)
		statuses[key] = st
	}
	return allClients, allRadios, statuses
}
