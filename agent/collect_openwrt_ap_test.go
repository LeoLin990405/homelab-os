package main

import (
	"testing"

	"homelab-agent/internal/config"
)

func TestParseOpenWrtAPProbe(t *testing.T) {
	sample := `===IF:phy0-ap0===
phy0-ap0 ESSID: "LabNet-Demo"
         Access Point: 02:00:00:00:00:53
         Mode: Master  Channel: 11 (2.462 GHz)  HT Mode: HE20
         Tx-Power: 17 dBm  Link Quality: 70/70
         Signal: 0 dBm  Noise: -88 dBm
         Bit Rate: unknown
         Encryption: WPA-PSK (CCMP)
	channel 11 (2462 MHz), width: 20 MHz, center1: 2462 MHz
	txpower 17.00 dBm
===ASSOC:phy0-ap0===
===IF:phy1-ap0===
phy1-ap0 ESSID: "LabNet-Demo"
         Access Point: 02:00:00:00:00:54
         Mode: Master  Channel: 36 (5.180 GHz)  HT Mode: HE80
         Tx-Power: 23 dBm  Link Quality: 67/70
         Signal: -43 dBm  Noise: -92 dBm
         Bit Rate: 1200.9 MBit/s
         Encryption: WPA-PSK (CCMP)
	channel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz
	txpower 23.00 dBm
===ASSOC:phy1-ap0===
02:00:00:00:01:01  -41 dBm / -92 dBm (SNR 51)  0 ms ago
	RX: 1200.9 MBit/s, HE-MCS 11, 80MHz, HE-NSS 2, HE-GI 0, HE-DCM 0    220374 Pkts.
	TX: 1200.9 MBit/s, HE-MCS 11, 80MHz, HE-NSS 2, HE-GI 0, HE-DCM 0    112737 Pkts.
02:00:00:00:01:02  -45 dBm / -92 dBm (SNR 47)  250 ms ago
	RX: 1134.2 MBit/s, HE-MCS 11, 80MHz, HE-NSS 2, HE-GI 1, HE-DCM 0      8199 Pkts.
	TX: 1200.9 MBit/s, HE-MCS 11, 80MHz, HE-NSS 2, HE-GI 0, HE-DCM 0      9610 Pkts.
`
	ap := config.APNode{
		ID:       "ap-main",
		Name:     "Main AP",
		Model:    "Redmi AX6000 (OpenWrt MT7986A)",
		Location: "Lab",
		IP:       "192.0.2.203",
		MAC:      "02:00:00:00:00:52",
	}

	clients, radios, st, ok := parseOpenWrtAPProbe(ap, sample)
	if !ok {
		t.Fatal("expected parseOpenWrtAPProbe to succeed")
	}
	if len(radios) != 2 {
		t.Fatalf("expected 2 radios, got %d", len(radios))
	}
	if st.OnlineClients != 2 || len(st.Clients) != 2 || len(st.Radios) != 2 {
		t.Fatalf("unexpected AP status counts: online=%d clients=%d radios=%d", st.OnlineClients, len(st.Clients), len(st.Radios))
	}
	if st.Radios[0].Band != "2.4 GHz" || st.Radios[0].Channel != 11 || st.Radios[0].Bandwidth != "20" || st.Radios[0].TxPower != "17 dBm" {
		t.Fatalf("unexpected 2.4G radio summary: %+v", st.Radios[0])
	}
	if st.Radios[1].Band != "5 GHz" || st.Radios[1].Channel != 36 || st.Radios[1].Bandwidth != "80" || st.Radios[1].TxPower != "23 dBm" || st.Radios[1].ClientsCount != 2 {
		t.Fatalf("unexpected 5G radio summary: %+v", st.Radios[1])
	}
	c, exists := clients["02:00:00:00:01:01"]
	if !exists || c.UplinkNode != "ap-main" || c.Band != "5g" || c.SignalDbm != -41 || c.SNR != 51 || c.LinkSpeedMbps != 1201 {
		t.Fatalf("unexpected parsed apClientInfo: %+v", c)
	}
}

func TestParseOpenWrtAPProbe_NormalizesHexMACUppercaseAndMergePreference(t *testing.T) {
	sample := `===IF:phy1-ap0===
phy1-ap0 ESSID: "LabNet-Demo"
         Mode: Master  Channel: 36 (5.180 GHz)  HT Mode: HE80
===ASSOC:phy1-ap0===
d2:5a:c9:14:9e:60  -46 dBm / -92 dBm (SNR 46)  20 ms ago
	RX: 960.7 MBit/s
	TX: 1200.9 MBit/s
`
	ap := config.APNode{ID: "ap-main", Name: "Main AP", Model: "OpenWrt", IP: "192.0.2.203"}
	clients, _, _, ok := parseOpenWrtAPProbe(ap, sample)
	if !ok {
		t.Fatal("expected parseOpenWrtAPProbe to succeed")
	}
	ow, exists := clients["D2:5A:C9:14:9E:60"]
	if !exists {
		t.Fatalf("expected UPPERCASE MAC key in clients map, got keys: %+v", clients)
	}
	// Stale MiWiFi positive-quality entry must NOT overwrite live OpenWrt negative RSSI entry.
	merged := map[string]apClientInfo{}
	mergeAPClient(merged, "D2:5A:C9:14:9E:60", ow)
	mergeAPClient(merged, "d2:5a:c9:14:9e:60", apClientInfo{UplinkNode: "ap-downstairs", Band: "5g", Online: true, SignalDbm: 66})
	if merged["D2:5A:C9:14:9E:60"].UplinkNode != "ap-main" {
		t.Fatalf("expected live ap-main RSSI to beat stale positive MiWiFi entry, got %+v", merged["D2:5A:C9:14:9E:60"])
	}
	// Stronger live negative RSSI on another AP DOES win (roaming).
	mergeAPClient(merged, "D2:5A:C9:14:9E:60", apClientInfo{UplinkNode: "ap-downstairs", Band: "5g", Online: true, SignalDbm: -38})
	if merged["D2:5A:C9:14:9E:60"].UplinkNode != "ap-downstairs" {
		t.Fatalf("expected stronger live RSSI on ap-downstairs to win roam, got %+v", merged["D2:5A:C9:14:9E:60"])
	}
}
