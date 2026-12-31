package main

import (
	"net"
	"slices"
	"strings"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

func normTopoMAC(mac string) string {
	return strings.NewReplacer(":", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(mac)))
}

func isTopoWordMatch(s, word string) bool {
	return slices.Contains(strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}), word)
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func inferClientTopoKind(name, role string) string {
	s := strings.ToLower(strings.TrimSpace(name + " " + role))
	if s == "" {
		return "desktop"
	}
	if isTopoWordMatch(s, "ap") || containsAnySubstr(s, "ax6000", "ax3000", "openwrt", "mesh", "router") {
		return "ap"
	}
	if containsAnySubstr(s, "switch", "mercury") {
		return "switch"
	}
	if containsAnySubstr(s, "nas", "synology", "qnap", "zspace", "fnos") {
		return "nas"
	}
	if containsAnySubstr(s, "iphone", "android", "phone", "xiaomi", "huawei", "pixel", "galaxy", "oppo", "vivo") {
		return "phone"
	}
	if containsAnySubstr(s, "ubuntu", "debian", "proxmox", "k3s", "server", "linux") {
		return "server"
	}
	return "desktop"
}

func clientTopoNodeID(prefix, mac, ip string) string {
	if nm := normTopoMAC(mac); nm != "" {
		return prefix + "-" + nm
	}
	return prefix + "-" + strings.ReplaceAll(strings.TrimSpace(ip), ".", "-")
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mergeRouterClients(prev, cur map[string][]model.SpokeRouterClient) map[string][]model.SpokeRouterClient {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	out := make(map[string][]model.SpokeRouterClient, len(prev)+len(cur))
	for k, v := range prev {
		out[k] = append([]model.SpokeRouterClient(nil), v...)
	}
	for k, v := range cur {
		if len(v) > 0 || len(out[k]) == 0 {
			out[k] = append([]model.SpokeRouterClient(nil), v...)
		}
	}
	return out
}

func isSecondaryOpenWrtRouter(site *config.SiteConfig, fn config.FleetNodeConfig, osName, alias string) bool {
	if alias == "" || osName != "openwrt" || isLocalGatewayNode(site, fn) || nodeHasTag(fn.Tags, "ap") {
		return false
	}
	if !nodeHasTag(fn.Tags, "router") && !nodeHasTag(fn.Tags, "downstairs") {
		return false
	}
	if nodeHasTag(fn.Tags, "downstairs") {
		return true
	}
	if site != nil && site.LANNet() != nil {
		if ip := net.ParseIP(strings.TrimSpace(fn.Host)); ip != nil {
			return !site.ContainsLANIP(ip)
		}
	}
	return !slices.Contains([]string{"", "127.0.0.1"}, strings.TrimSpace(fn.Host))
}
