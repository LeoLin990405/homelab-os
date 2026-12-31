package netdevices

import (
	"math"
	"strings"
)

type APClientInfo struct {
	Ifname     string
	UplinkNode string
	Band       string
	SSID       string
	Hostname   string
	Online     bool
	SignalDbm  int
	UptimeSec  int64
	RxMbps     float64
	TxMbps     float64
}

type RadioInfo struct {
	Iface        string
	Band         string
	SSID         string
	Channel      int
	WidthMHz     int
	ClientsCount int
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
