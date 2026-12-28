package main

import (
	"testing"

	"homelab-agent/internal/config"
)

func TestClassifyTopoKindPrecedence(t *testing.T) {
	cases := []struct {
		name      string
		fn        config.FleetNodeConfig
		osName    string
		isLocalGw bool
		want      string
	}{
		{
			name: "modem tag wins",
			fn:   config.FleetNodeConfig{ID: "modem-fttr", Tags: []string{"router", "modem"}},
			want: "modem",
		},
		{
			name:      "local gateway wins over ap/switch tags",
			fn:        config.FleetNodeConfig{ID: "n100", Tags: []string{"router", "gateway"}},
			isLocalGw: true,
			want:      "router",
		},
		{
			name: "fttr mesh ap tagged with router classifies as ap",
			fn:   config.FleetNodeConfig{ID: "ap-ljca503-a", Tags: []string{"ap", "router", "ljca503"}},
			want: "ap",
		},
		{
			name: "switch tagged with router classifies as switch",
			fn:   config.FleetNodeConfig{ID: "mercury-switch-a", Tags: []string{"switch", "router", "mercury"}},
			want: "switch",
		},
		{
			name: "secondary openwrt router classifies as router",
			fn:   config.FleetNodeConfig{ID: "r4s", Tags: []string{"router", "downstairs"}},
			want: "router",
		},
	}

	for _, tc := range cases {
		if got := classifyTopoKind(tc.fn, tc.osName, tc.isLocalGw); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
