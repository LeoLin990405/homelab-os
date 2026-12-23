package traffic

import (
	"fmt"
	"strings"
	"time"

	"homelab-agent/internal/model"
)

// ObserveWithAPState inspects the latest client snapshot every 2s and records debounced state transitions.
func (s *ClientAuditStore) ObserveWithAPState(clients []model.ClientTelemetry, apReady bool) {
	s.syncIn()
	now := time.Now()
	nowUnix := now.Unix()
	nowStr := now.In(cstZone).Format("2006-01-02 15:04:05")

	s.Mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.pruneTracks(nowUnix)
			s.Mu.Unlock()
		}
	}()
	if !s.initialized {
		if s.seedInitialTracksLocked(clients, apReady, nowUnix) {
			s.initialized = true
		}
		return
	}

	seenMAC := make(map[string]bool, len(clients))
	var newEvents []ClientEvent

	for _, c := range clients {
		mac := strings.ToUpper(strings.TrimSpace(c.MAC))
		if mac == "" {
			continue
		}
		seenMAC[mac] = true
		name := ClientDisplayName(c)

		tr, existed := s.Tracks[mac]
		if !existed {
			if ev, ok := s.observeNewClientLocked(mac, name, c, apReady, nowUnix, nowStr); ok {
				newEvents = append(newEvents, ev)
			}
			continue
		}

		tr.Name = name
		if c.Online {
			newEvents = append(newEvents, observeClientOnlineLocked(tr, mac, name, c, apReady, nowUnix, nowStr)...)
		} else if tr.Online {
			if ev, ok := observeClientOfflineLocked(tr, mac, name, nowUnix); ok {
				newEvents = append(newEvents, ev)
			}
		}
	}

	newEvents = append(newEvents, s.sweepDisappearedClientsLocked(seenMAC, nowUnix)...)

	var pendingEvents []ClientEvent
	var onEventsFn func([]ClientEvent)
	if len(newEvents) > 0 {
		pendingEvents, onEventsFn = s.appendEventsLocked(newEvents)
	}
	s.pruneTracks(nowUnix)
	locked = false
	s.Mu.Unlock()
	if onEventsFn != nil && len(pendingEvents) > 0 {
		onEventsFn(pendingEvents)
	}
}

func (s *ClientAuditStore) seedInitialTracksLocked(clients []model.ClientTelemetry, apReady bool, nowUnix int64) bool {
	// Wait briefly on startup until AP association table is populated
	// so Wi-Fi clients are never seeded with fallback "有线直连 (ETH)".
	if !apReady && time.Since(s.startedAt) < 20*time.Second {
		return false
	}
	for _, c := range clients {
		mac := strings.ToUpper(strings.TrimSpace(c.MAC))
		if mac == "" {
			continue
		}
		tr, ok := s.Tracks[mac]
		if !ok {
			tr = &ClientLiveTrack{FirstSeen: nowUnix}
			s.Tracks[mac] = tr
		}
		tr.Online = c.Online
		tr.IP = c.IP
		tr.Name = ClientDisplayName(c)
		if apReady || !isWiredFallbackSSID(c.SSID) {
			tr.Uplink = c.UplinkNode
			tr.SSID = c.SSID
			tr.Band = c.Band
		}
		if c.Online {
			tr.LastSeen = nowUnix
			if c.UptimeSec > 0 {
				tr.OnlineSince = nowUnix - c.UptimeSec
			} else {
				tr.OnlineSince = nowUnix
			}
			if tr.FirstSeen == 0 || tr.OnlineSince < tr.FirstSeen {
				tr.FirstSeen = tr.OnlineSince
			}
		}
	}
	return true
}

func (s *ClientAuditStore) observeNewClientLocked(mac, name string, c model.ClientTelemetry, apReady bool, nowUnix int64, nowStr string) (ClientEvent, bool) {
	evUplink, evSSID, evBand := c.UplinkNode, c.SSID, c.Band
	if !apReady && (isWiredFallbackSSID(c.SSID) || c.Band == "wired") {
		evUplink, evSSID, evBand = "", "", ""
	}
	tr := &ClientLiveTrack{
		Online:    c.Online,
		FirstSeen: nowUnix,
		IP:        c.IP,
		Name:      name,
		Uplink:    evUplink,
		SSID:      evSSID,
		Band:      evBand,
		LastRSSI:  c.SignalDbm,
	}
	s.Tracks[mac] = tr
	if !c.Online {
		return ClientEvent{}, false
	}
	tr.LastSeen = nowUnix
	tr.OnlineSince = nowUnix
	detail := "新设备上线"
	if evSSID != "" {
		detail = fmt.Sprintf("新设备接入 %s", evSSID)
	}
	return ClientEvent{
		Ts: nowUnix, Time: nowStr, MAC: mac, IP: c.IP, Name: name,
		Kind: "online", Detail: detail, Uplink: evUplink, SSID: evSSID, Band: evBand,
		RSSIDbm: c.SignalDbm,
	}, true
}

func observeClientOnlineLocked(tr *ClientLiveTrack, mac, name string, c model.ClientTelemetry, apReady bool, nowUnix int64, nowStr string) []ClientEvent {
	var events []ClientEvent
	tr.LastSeen = nowUnix
	if tr.FirstSeen == 0 {
		tr.FirstSeen = nowUnix
	}
	if !tr.Online {
		events = append(events, transitionClientOnlineLocked(tr, mac, name, c, apReady, nowUnix, nowStr))
	} else {
		// Cancel transient offline debounce if it bounced back within 45s
		tr.PendingOfflineSince = 0

		// Detect IPv4 address change
		if c.IP != "" && tr.IP != "" && c.IP != tr.IP {
			events = append(events, ClientEvent{
				Ts: nowUnix, Time: nowStr, MAC: mac, IP: c.IP, Name: name,
				Kind: "ip_change", Detail: fmt.Sprintf("IP 变更：%s → %s", tr.IP, c.IP),
				Uplink: c.UplinkNode, SSID: c.SSID, Band: c.Band,
			})
		}
		if ev, ok := observeClientRoamLocked(tr, mac, name, c, apReady, nowUnix, nowStr); ok {
			events = append(events, ev)
		}
	}
	if c.IP != "" {
		tr.IP = c.IP
	}
	if c.SignalDbm < 0 {
		tr.LastRSSI = c.SignalDbm
	}
	return events
}

func transitionClientOnlineLocked(tr *ClientLiveTrack, mac, name string, c model.ClientTelemetry, apReady bool, nowUnix int64, nowStr string) ClientEvent {
	tr.Online = true
	tr.OnlineSince = nowUnix
	tr.PendingOfflineSince = 0
	evUplink, evSSID, evBand := c.UplinkNode, c.SSID, c.Band
	knownWiFi := tr.SSID != "" && !isWiredFallbackSSID(tr.SSID) && tr.Band != "wired"
	fallbackWired := isWiredFallbackSSID(c.SSID) || (!apReady && c.Band == "wired")
	if fallbackWired {
		if knownWiFi {
			// Preserve known Wi-Fi identity while AP telemetry catches up after an AP reboot or outage.
			evUplink, evSSID, evBand = tr.Uplink, tr.SSID, tr.Band
		} else if !apReady {
			// AP telemetry unavailable: avoid falsely asserting wired ETH.
			evUplink, evSSID, evBand = "", "", ""
		}
	} else if c.SSID != "" {
		tr.Uplink = c.UplinkNode
		tr.SSID = c.SSID
		tr.Band = c.Band
	}
	detail := "设备上线"
	if evSSID != "" {
		detail = fmt.Sprintf("连入 %s", evSSID)
	} else if evBand == "wired" {
		detail = "有线接入局域网"
	}
	return ClientEvent{
		Ts: nowUnix, Time: nowStr, MAC: mac, IP: c.IP, Name: name,
		Kind: "online", Detail: detail, Uplink: evUplink, SSID: evSSID, Band: evBand,
		RSSIDbm: c.SignalDbm,
	}
}

func observeClientRoamLocked(tr *ClientLiveTrack, mac, name string, c model.ClientTelemetry, apReady bool, nowUnix int64, nowStr string) (ClientEvent, bool) {
	// Detect real Wi-Fi AP / SSID roaming (debounced >= 10s).
	// Ignore phantom transitions to/from fallback "有线直连 (ETH)" when AP telemetry refreshes or drops an idle client.
	isPhantomWiredFlip := strings.Contains(tr.SSID, "有线直连") || strings.Contains(c.SSID, "有线直连")
	if !apReady {
		tr.PendingRoamSSID = ""
		tr.PendingRoamSince = 0
		return ClientEvent{}, false
	}
	if c.SSID != "" && tr.SSID != "" && c.SSID != tr.SSID {
		if isPhantomWiredFlip {
			// Silently correct stale wired fallback to real Wi-Fi SSID without logging a fake roam
			if !strings.Contains(c.SSID, "有线直连") {
				tr.SSID = c.SSID
				tr.Uplink = c.UplinkNode
				tr.Band = c.Band
			}
			tr.PendingRoamSSID = ""
			tr.PendingRoamSince = 0
			return ClientEvent{}, false
		}
		if tr.PendingRoamSSID != c.SSID {
			tr.PendingRoamSSID = c.SSID
			tr.PendingRoamSince = nowUnix
			return ClientEvent{}, false
		}
		if nowUnix-tr.PendingRoamSince >= 10 {
			ev := ClientEvent{
				Ts: nowUnix, Time: nowStr, MAC: mac, IP: c.IP, Name: name,
				Kind: "roam", Detail: fmt.Sprintf("切换网络：%s → %s", tr.SSID, c.SSID),
				Uplink: c.UplinkNode, SSID: c.SSID, Band: c.Band,
				RSSIDbm: c.SignalDbm,
			}
			tr.SSID = c.SSID
			tr.Uplink = c.UplinkNode
			tr.Band = c.Band
			tr.PendingRoamSSID = ""
			tr.PendingRoamSince = 0
			return ev, true
		}
		return ClientEvent{}, false
	}
	tr.PendingRoamSSID = ""
	tr.PendingRoamSince = 0
	ignoreWiredFallback := isWiredFallbackSSID(c.SSID) && (!apReady || (tr.SSID != "" && !isWiredFallbackSSID(tr.SSID)))
	if !ignoreWiredFallback {
		if c.SSID != "" {
			tr.SSID = c.SSID
		}
		if c.UplinkNode != "" {
			tr.Uplink = c.UplinkNode
		}
		if c.Band != "" {
			tr.Band = c.Band
		}
	}
	return ClientEvent{}, false
}

func observeClientOfflineLocked(tr *ClientLiveTrack, mac, name string, nowUnix int64) (ClientEvent, bool) {
	// Debounce offline for 45s so brief ARP / power-save blips never create false drops
	if tr.PendingOfflineSince == 0 {
		tr.PendingOfflineSince = nowUnix
		return ClientEvent{}, false
	}
	if nowUnix-tr.PendingOfflineSince < 45 {
		return ClientEvent{}, false
	}
	dur := nowUnix - tr.OnlineSince
	if tr.OnlineSince == 0 || dur < 0 {
		dur = 0
	}
	detail := "设备离线"
	if dur >= 60 {
		detail = fmt.Sprintf("设备离线（本次在线 %s）", formatDurationBrief(dur))
	}
	ev := ClientEvent{
		Ts: tr.PendingOfflineSince, Time: time.Unix(tr.PendingOfflineSince, 0).In(cstZone).Format("2006-01-02 15:04:05"),
		MAC: mac, IP: tr.IP, Name: name,
		Kind: "offline", Detail: detail, Uplink: tr.Uplink, SSID: tr.SSID, Band: tr.Band,
		RSSIDbm: tr.LastRSSI, DurationSec: dur,
	}
	tr.Online = false
	tr.PendingOfflineSince = 0
	tr.PendingRoamSSID = ""
	return ev, true
}

func (s *ClientAuditStore) sweepDisappearedClientsLocked(seenMAC map[string]bool, nowUnix int64) []ClientEvent {
	var events []ClientEvent
	for mac, tr := range s.Tracks {
		if seenMAC[mac] || !tr.Online {
			continue
		}
		if tr.PendingOfflineSince == 0 {
			tr.PendingOfflineSince = nowUnix
		} else if nowUnix-tr.PendingOfflineSince >= 45 {
			dur := nowUnix - tr.OnlineSince
			detail := "设备离线"
			if tr.OnlineSince > 0 && dur >= 60 {
				detail = fmt.Sprintf("设备离线（本次在线 %s）", formatDurationBrief(dur))
			}
			events = append(events, ClientEvent{
				Ts: tr.PendingOfflineSince, Time: time.Unix(tr.PendingOfflineSince, 0).In(cstZone).Format("2006-01-02 15:04:05"),
				MAC: mac, IP: tr.IP, Name: tr.Name,
				Kind: "offline", Detail: detail, Uplink: tr.Uplink, SSID: tr.SSID, Band: tr.Band,
				RSSIDbm: tr.LastRSSI, DurationSec: dur,
			})
			tr.Online = false
			tr.PendingOfflineSince = 0
		}
	}
	return events
}
