package main

import (
	"context"

	"homelab-agent/internal/config"
	"homelab-agent/internal/netdevices"
)

type (
	APDetailedStatus           = netdevices.APDetailedStatus
	MiWiFiRadioSummary         = netdevices.MiWiFiRadioSummary
	MiWiFiClientEntry          = netdevices.MiWiFiClientEntry
	MiWiFiActionRequest        = netdevices.MiWiFiActionRequest
	MercuryPortStatus          = netdevices.MercuryPortStatus
	SwitchDetailedStatus       = netdevices.SwitchDetailedStatus
	MercurySwitchActionRequest = netdevices.MercurySwitchActionRequest
)

func isMiWiFiAP(ap config.APNode) bool { return netdevices.IsMiWiFiAP(ap) }

func collectAllMiWiFiTelemetry(parent context.Context, site *config.SiteConfig, dataDir string) (map[string]apClientInfo, []RadioTelemetry, []APDetailedStatus) {
	rawClients, rawRadios, statuses := netdevices.CollectAllMiWiFiTelemetry(parent, site, dataDir)
	clients := make(map[string]apClientInfo, len(rawClients))
	for k, v := range rawClients {
		clients[k] = apClientInfo{
			Ifname: v.Ifname, UplinkNode: v.UplinkNode, Band: v.Band, SSID: v.SSID,
			Hostname: v.Hostname, Online: v.Online, SignalDbm: v.SignalDbm,
			UptimeSec: v.UptimeSec, RxMbps: v.RxMbps, TxMbps: v.TxMbps,
		}
	}
	radios := make([]RadioTelemetry, 0, len(rawRadios))
	for _, r := range rawRadios {
		radios = append(radios, RadioTelemetry{
			Iface: r.Iface, Band: r.Band, SSID: r.SSID, Channel: r.Channel,
			WidthMHz: r.WidthMHz, ClientsCount: r.ClientsCount,
		})
	}
	return clients, radios, statuses
}

func executeMiWiFiAction(ctx context.Context, site *config.SiteConfig, dataDir string, req MiWiFiActionRequest) (map[string]any, error) {
	return netdevices.ExecuteMiWiFiAction(ctx, site, dataDir, req)
}

func collectAllMercurySwitches(parent context.Context, site *config.SiteConfig, dataDir string) []SwitchDetailedStatus {
	return netdevices.CollectAllMercurySwitches(parent, site, dataDir)
}

func executeMercurySwitchAction(ctx context.Context, site *config.SiteConfig, dataDir string, req MercurySwitchActionRequest) (map[string]any, error) {
	return netdevices.ExecuteMercurySwitchAction(ctx, site, dataDir, req)
}
