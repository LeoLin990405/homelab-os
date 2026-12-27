package main

import (
	"context"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/model"
)

type routerInterfaceInfo struct {
	Name  string   `json:"name"`
	State string   `json:"state"`
	Addrs []string `json:"addrs"`
}

type routerWifiRadio struct {
	Interface string `json:"interface"`
	SSID      string `json:"ssid"`
	Mode      string `json:"mode,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Signal    string `json:"signal,omitempty"`
	Clients   int    `json:"clients"`
}

type routerDHCPLease struct {
	ExpiresAt int64  `json:"expiresAt"`
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Hostname  string `json:"hostname"`
}

type routerServiceInfo struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Enabled bool   `json:"enabled"`
}

type routerOverviewResult struct {
	Host       string                `json:"host"`
	Hostname   string                `json:"hostname"`
	Model      string                `json:"model,omitempty"`
	UptimeSec  int64                 `json:"uptimeSec"`
	Uptime     string                `json:"uptime"`
	Load       string                `json:"load"`
	Interfaces []routerInterfaceInfo `json:"interfaces"`
	Wifi       []routerWifiRadio     `json:"wifi"`
	DHCPLeases []routerDHCPLease     `json:"dhcpLeases"`
	Services   []routerServiceInfo   `json:"services"`
	Logs       []string              `json:"logs"`
}

const openwrtOverviewScript = `echo "===META==="
printf "hostname=%s\n" "$(cat /proc/sys/kernel/hostname 2>/dev/null || hostname 2>/dev/null)"
printf "model=%s\n" "$(cat /tmp/sysinfo/model 2>/dev/null || uname -m 2>/dev/null)"
printf "uptime=%s\n" "$(cat /proc/uptime 2>/dev/null)"
printf "load=%s\n" "$(cat /proc/loadavg 2>/dev/null)"
echo "===IFACES==="
ip -4 -br addr 2>/dev/null || true
echo "===WIFI==="
if command -v iwinfo >/dev/null 2>&1; then
  iwinfo 2>/dev/null || true
  echo "===WIFI_CLIENTS==="
  for dev in $(iwinfo 2>/dev/null | awk '/ESSID:/{print $1}'); do
    cnt=$(iwinfo "$dev" assoclist 2>/dev/null | grep -c 'dBm' || true)
    printf "%s %s\n" "$dev" "$cnt"
  done
fi
echo "===DHCP==="
head -n 100 /tmp/dhcp.leases 2>/dev/null || true
echo "===SERVICES==="
for s in dropbear dnsmasq firewall network uhttpd odhcpd sing-box mihomo openclash nikki tailscale tailscaled cron sysntpd homelab-agent homelab-guardian sqm miniupnpd dockerd samba4 ksmbd; do
  if [ -x "/etc/init.d/$s" ]; then
    run=0
    if "/etc/init.d/$s" running >/dev/null 2>&1; then
      run=1
    elif pidof "$s" >/dev/null 2>&1; then
      run=1
    fi
    en=0
    if ls /etc/rc.d/S*"$s" >/dev/null 2>&1; then
      en=1
    fi
    printf "%s %s %s\n" "$s" "$run" "$en"
  fi
done
echo "===LOGS==="
logread -l 40 2>/dev/null || true
`

const openwrtRestartServiceScript = `SVC="$1"
if [ -z "$SVC" ] || [ ! -x "/etc/init.d/$SVC" ]; then
  echo "init.d script not found: $SVC" >&2
  exit 1
fi
"/etc/init.d/$SVC" restart
`

func (c spokeConfig) execRouterOverview(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	out, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s", openwrtOverviewScript)
	if err != nil {
		return nil, err
	}
	return parseRouterOverview(target.Host, string(out)), nil
}

func (c spokeConfig) execRouterServiceRestart(ctx context.Context, args map[string]any) (any, error) {
	target, err := resolveNativeHost(c.SpokeID, strField(args, "host"))
	if err != nil {
		return nil, err
	}
	service := strings.TrimSpace(strField(args, "service"))
	if err := cp.ValidateRouterServiceID(service); err != nil {
		return nil, err
	}
	if err := cp.CheckServiceControlAllowed(service, "restart"); err != nil {
		return nil, err
	}
	out, err := nativeSSHRunner(ctx, target.SSHTarget, "sh -s -- "+service, openwrtRestartServiceScript)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":      true,
		"host":    target.Host,
		"service": service,
		"action":  "restart",
		"output":  trimBound(string(out), 1024),
	}, nil
}

func splitDelimitedSections(raw string) map[string][]string {
	sections := make(map[string][]string)
	cur := ""
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "===") && strings.HasSuffix(trimmed, "===") && len(trimmed) > 6 {
			cur = strings.TrimSuffix(strings.TrimPrefix(trimmed, "==="), "===")
			continue
		}
		if cur != "" {
			sections[cur] = append(sections[cur], line)
		}
	}
	return sections
}

func parseRouterOverview(host, raw string) routerOverviewResult {
	sec := splitDelimitedSections(raw)
	res := routerOverviewResult{
		Host:       host,
		Interfaces: []routerInterfaceInfo{},
		Wifi:       []routerWifiRadio{},
		DHCPLeases: []routerDHCPLease{},
		Services:   []routerServiceInfo{},
		Logs:       []string{},
	}

	for _, line := range sec["META"] {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "hostname":
			res.Hostname = v
		case "model":
			res.Model = v
		case "uptime":
			if f := strings.Fields(v); len(f) > 0 {
				if secs, err := strconv.ParseFloat(f[0], 64); err == nil && secs >= 0 {
					res.UptimeSec = int64(math.Floor(secs))
					res.Uptime = formatRouterUptime(res.UptimeSec)
				}
			}
		case "load":
			if f := strings.Fields(v); len(f) >= 3 {
				res.Load = strings.Join(f[:3], " ")
			}
		}
	}

	res.Interfaces = parseRouterInterfaces(sec["IFACES"])
	res.Wifi = parseRouterWifi(sec["WIFI"], sec["WIFI_CLIENTS"])
	res.DHCPLeases = parseRouterDHCP(sec["DHCP"])
	res.Services = parseRouterServices(sec["SERVICES"])
	for _, line := range sec["LOGS"] {
		if s := strings.TrimSpace(line); s != "" {
			res.Logs = append(res.Logs, trimBound(s, 300))
		}
	}
	return res
}

func formatRouterUptime(sec int64) string {
	days := sec / 86400
	hours := (sec % 86400) / 3600
	mins := (sec % 3600) / 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", mins)
}

func parseRouterInterfaces(lines []string) []routerInterfaceInfo {
	out := make([]routerInterfaceInfo, 0, len(lines))
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		var addrs []string
		if len(f) > 2 {
			addrs = append(addrs, f[2:]...)
		}
		out = append(out, routerInterfaceInfo{Name: f[0], State: f[1], Addrs: addrs})
	}
	return out
}

func parseRouterWifi(lines, clientLines []string) []routerWifiRadio {
	clientsByDev := make(map[string]int)
	for _, line := range clientLines {
		f := strings.Fields(line)
		if len(f) >= 2 {
			if n, err := strconv.Atoi(f[1]); err == nil && n >= 0 {
				clientsByDev[f[0]] = n
			}
		}
	}

	var out []routerWifiRadio
	var cur *routerWifiRadio
	flush := func() {
		if cur != nil {
			cur.Clients = clientsByDev[cur.Interface]
			out = append(out, *cur)
			cur = nil
		}
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && strings.Contains(line, "ESSID:") {
			flush()
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			ssid := ""
			if idx := strings.Index(line, "ESSID:"); idx >= 0 {
				ssid = strings.Trim(strings.TrimSpace(line[idx+len("ESSID:"):]), `"`)
			}
			cur = &routerWifiRadio{Interface: f[0], SSID: ssid}
			continue
		}
		if cur == nil {
			continue
		}
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "Mode:") {
			if idx := strings.Index(s, "Channel:"); idx >= 0 {
				cur.Mode = strings.TrimSpace(strings.TrimPrefix(s[:idx], "Mode:"))
				ch := strings.TrimSpace(s[idx+len("Channel:"):])
				if sp := strings.IndexByte(ch, ' '); sp > 0 {
					ch = ch[:sp]
				}
				cur.Channel = ch
			}
		} else if strings.HasPrefix(s, "Signal:") {
			if idx := strings.Index(s, "Noise:"); idx >= 0 {
				cur.Signal = strings.TrimSpace(strings.TrimPrefix(s[:idx], "Signal:"))
			} else {
				cur.Signal = strings.TrimSpace(strings.TrimPrefix(s, "Signal:"))
			}
		}
	}
	flush()
	return out
}

func parseRouterDHCP(lines []string) []routerDHCPLease {
	out := make([]routerDHCPLease, 0, len(lines))
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		exp, _ := strconv.ParseInt(f[0], 10, 64)
		out = append(out, routerDHCPLease{
			ExpiresAt: exp,
			MAC:       strings.ToLower(f[1]),
			IP:        f[2],
			Hostname:  f[3],
		})
	}
	return out
}

func parseRouterServices(lines []string) []routerServiceInfo {
	out := make([]routerServiceInfo, 0, len(lines))
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		out = append(out, routerServiceInfo{
			Name:    f[0],
			Running: f[1] == "1",
			Enabled: f[2] == "1",
		})
	}
	return out
}

const secondaryRouterClientsScript = `cat /tmp/dhcp.leases 2>/dev/null || true
echo "===ARP==="
ip -4 neigh show dev br-lan 2>/dev/null || ip -4 neigh show 2>/dev/null || true
`

var (
	routerClientsMu   sync.Mutex
	routerClientsLast time.Time
	routerClientsData map[string][]model.SpokeRouterClient
)

const routerClientsCacheTTL = 45 * time.Second

func collectSecondaryRouterClients(ctx context.Context, routers []string) map[string][]model.SpokeRouterClient {
	if len(routers) == 0 {
		return nil
	}
	var want []string
	for _, rawID := range routers {
		if id := strings.ToLower(strings.TrimSpace(rawID)); id != "" && !spokePolicy.isBlocked(id) {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return nil
	}
	routerClientsMu.Lock()
	if len(routerClientsData) > 0 && time.Since(routerClientsLast) < routerClientsCacheTTL {
		allPresent := true
		for _, id := range want {
			if _, ok := routerClientsData[id]; !ok {
				allPresent = false
				break
			}
		}
		if allPresent {
			cached := cloneRouterClientsMap(routerClientsData)
			routerClientsMu.Unlock()
			return cached
		}
	}
	routerClientsMu.Unlock()

	out := make(map[string][]model.SpokeRouterClient, len(want))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, routerID := range want {
		sshTarget, _ := spokePolicy.hostTarget(routerID)
		wg.Add(1)
		go func(id, target string) {
			defer recoverTask("router.clients." + id)
			defer wg.Done()
			rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			raw, err := nativeSSHRunner(rctx, target, "sh -s", secondaryRouterClientsScript)
			if err != nil {
				return
			}
			clients := parseSecondaryRouterClients(string(raw))
			mu.Lock()
			out[id] = clients
			mu.Unlock()
		}(routerID, sshTarget)
	}
	wg.Wait()

	if len(out) > 0 {
		routerClientsMu.Lock()
		routerClientsData = cloneRouterClientsMap(out)
		routerClientsLast = time.Now()
		routerClientsMu.Unlock()
	}
	return out
}

func cloneRouterClientsMap(in map[string][]model.SpokeRouterClient) map[string][]model.SpokeRouterClient {
	cpMap := make(map[string][]model.SpokeRouterClient, len(in))
	for k, v := range in {
		list := make([]model.SpokeRouterClient, len(v))
		copy(list, v)
		cpMap[k] = list
	}
	return cpMap
}

func normalizeRouterMAC(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "-", ":")))
	if _, err := net.ParseMAC(s); err != nil || len(s) != 17 {
		return ""
	}
	return s
}

func parseSecondaryRouterClients(raw string) []model.SpokeRouterClient {
	dhcpPart, arpPart, _ := strings.Cut(strings.ReplaceAll(raw, "\r", ""), "===ARP===")
	hostByMAC := make(map[string]string)
	hostByIP := make(map[string]string)
	macByIP := make(map[string]string)
	dhcpByIP := make(map[string]model.SpokeRouterClient)

	for _, line := range strings.Split(dhcpPart, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		mac := normalizeRouterMAC(f[1])
		ip := strings.TrimSpace(f[2])
		host := strings.TrimSpace(f[3])
		if host == "*" {
			host = ""
		}
		if mac != "" && host != "" {
			hostByMAC[mac] = host
		}
		if ip != "" && host != "" {
			hostByIP[ip] = host
		}
		if ip != "" && mac != "" {
			macByIP[ip] = mac
		}
		if ip != "" {
			dhcpByIP[ip] = model.SpokeRouterClient{
				IP:       ip,
				MAC:      mac,
				Hostname: host,
				Online:   false,
				Source:   "dhcp",
			}
		}
	}

	byIP := make(map[string]model.SpokeRouterClient)
	for _, line := range strings.Split(arpPart, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		ip := strings.TrimSpace(f[0])
		state := strings.ToUpper(strings.TrimSpace(f[len(f)-1]))
		if state == "FAILED" || state == "INCOMPLETE" {
			continue
		}
		mac := ""
		for i := 0; i < len(f)-1; i++ {
			if f[i] == "lladdr" {
				mac = normalizeRouterMAC(f[i+1])
				break
			}
		}
		if mac == "" {
			mac = macByIP[ip]
		}
		if mac == "" {
			continue
		}
		host := hostByMAC[mac]
		if host == "" {
			host = hostByIP[ip]
		}
		byIP[ip] = model.SpokeRouterClient{
			IP:       ip,
			MAC:      mac,
			Hostname: host,
			Online:   state != "FAILED" && state != "INCOMPLETE",
			Source:   "arp",
		}
	}

	for ip, c := range dhcpByIP {
		if _, exists := byIP[ip]; !exists {
			byIP[ip] = c
		}
	}

	out := make([]model.SpokeRouterClient, 0, len(byIP))
	for _, c := range byIP {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].IP < out[j].IP
	})
	return out
}
