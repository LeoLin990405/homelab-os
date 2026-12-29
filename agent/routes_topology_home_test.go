package main

import (
	"testing"

	"homelab-agent/internal/config"
)

func TestBuildHomeTopologyTree_RespectsExplicitAPUplinkNode(t *testing.T) {
	site := &config.SiteConfig{
		GatewayIP:  "192.0.2.1",
		RouterName: "Main Router",
		FleetNodes: []config.FleetNodeConfig{
			{ID: "gateway", Name: "Main Router", Host: "192.0.2.1", OS: "openwrt", Tags: []string{"router", "gateway"}},
			{ID: "r4s", Name: "Downstairs Router R4S", Host: "100.64.0.10", OS: "openwrt", SSHAlias: "r4s", Tags: []string{"router", "downstairs"}},
			{ID: "r6s", Name: "Bedroom Router R6S", Host: "100.64.0.11", OS: "openwrt", SSHAlias: "r6s", Tags: []string{"router", "bedroom"}},
			{ID: "ap-main", Name: "Main AP", Host: "192.0.2.203", Tags: []string{"ap"}},
			{ID: "ap-downstairs", Name: "Downstairs AP", Host: "192.0.2.108", Tags: []string{"ap", "downstairs"}},
			{ID: "ap-upstairs", Name: "Bedroom AP", Host: "192.0.2.196", Tags: []string{"ap", "bedroom"}},
		},
		APNodes: []config.APNode{
			{ID: "ap-main", Name: "Main AP", IP: "192.0.2.203", UplinkNode: "router"},
			{ID: "ap-downstairs", Name: "Downstairs AP", IP: "192.0.2.108", UplinkNode: "r4s"},
			{ID: "ap-upstairs", Name: "Bedroom AP", IP: "192.0.2.196", UplinkNode: "r6s"},
		},
	}

	tree, _ := buildHomeTopologyTree(site, SystemTelemetry{}, map[string]FleetNodeTelemetry{}, nil, nil, nil)

	findByID := func(root HomeTopoNode, target string) *HomeTopoNode {
		var walk func(n HomeTopoNode) *HomeTopoNode
		walk = func(n HomeTopoNode) *HomeTopoNode {
			if n.ID == target {
				cp := n
				return &cp
			}
			for _, c := range n.Children {
				if got := walk(c); got != nil {
					return got
				}
			}
			return nil
		}
		return walk(root)
	}
	hasChild := func(parent *HomeTopoNode, childID string) bool {
		if parent == nil {
			return false
		}
		for _, c := range parent.Children {
			if c.ID == childID {
				return true
			}
		}
		return false
	}

	gw := findByID(tree, "gateway")
	r4s := findByID(tree, "r4s")
	r6s := findByID(tree, "r6s")

	if !hasChild(gw, "ap-main") || hasChild(gw, "ap-upstairs") || hasChild(gw, "ap-downstairs") {
		t.Fatalf("unexpected gateway children: %+v", gw)
	}
	if !hasChild(r4s, "ap-downstairs") || hasChild(r4s, "ap-upstairs") {
		t.Fatalf("unexpected r4s children: %+v", r4s)
	}
	if !hasChild(r6s, "ap-upstairs") || hasChild(r6s, "ap-downstairs") {
		t.Fatalf("unexpected r6s children: %+v", r6s)
	}
}
