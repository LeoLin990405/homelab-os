package config

import (
	"errors"
	"fmt"
	"strings"
)

// AutopilotProtocol is one switchable protocol of a self-hosted exit, with the dedicated
// single-node Mihomo group and local listener port used to probe it.
type AutopilotProtocol struct {
	ID         string `json:"id"`         // e.g. "reality"
	Label      string `json:"label"`      // e.g. "Reality"
	NodeName   string `json:"nodeName"`   // Mihomo proxy name
	ProbeGroup string `json:"probeGroup"` // Mihomo group containing only NodeName
	Port       int    `json:"port"`       // local Mihomo listener bound to ProbeGroup
}

// AutopilotHost is a self-hosted exit. The first protocol is preferred, the second is its backup.
type AutopilotHost struct {
	ID        string              `json:"id"`
	GroupName string              `json:"groupName"` // Mihomo selector switching between Protocols
	Label     string              `json:"label"`
	Tier      string              `json:"tier"` // "core" | "bulk"
	Protocols []AutopilotProtocol `json:"protocols"`
}

// AutopilotLane is a Mihomo selector whose exit is chosen among PriorityHosts.
type AutopilotLane struct {
	ID             string   `json:"id"`
	GroupName      string   `json:"groupName"`
	Label          string   `json:"label"`
	PriorityHosts  []string `json:"priorityHosts"`  // host group names in order, plus an optional unmanaged fallback
	AllowPublic    bool     `json:"allowPublic"`    // permits a PriorityHosts entry that is not a managed host
	SyncWithCore   bool     `json:"syncWithCore"`   // follows the exit chosen by the "core" lane
	PinnedHost     string   `json:"pinnedHost"`     // never leaves this host once there
	EligibilityKey string   `json:"eligibilityKey"` // "core" | "bulk"
}

// AutopilotConfig describes the exits and lanes managed by the proxy autopilot.
// An empty config disables it: nothing is probed and no Mihomo group is touched.
type AutopilotConfig struct {
	Hosts []AutopilotHost `json:"hosts,omitempty"`
	Lanes []AutopilotLane `json:"lanes,omitempty"`
}

// ProbeGroups adds the groups used only for probing to set.
func (c AutopilotConfig) ProbeGroups(set map[string]bool) {
	for _, h := range c.Hosts {
		for _, p := range h.Protocols {
			set[p.ProbeGroup] = true
		}
	}
}

const coreLaneID = "core"

// Validate rejects any topology the engine could misread. Autopilot rewrites live routing,
// so a partly valid config is refused as a whole.
func (c AutopilotConfig) Validate() error {
	if len(c.Hosts) == 0 && len(c.Lanes) == 0 {
		return nil
	}
	if len(c.Hosts) == 0 || len(c.Lanes) == 0 {
		return errors.New("autopilot needs both hosts and lanes")
	}
	hostIDs, groups, ports := map[string]bool{}, map[string]bool{}, map[int]bool{}
	hostGroups := map[string]bool{}
	for _, h := range c.Hosts {
		if blank(h.ID, h.GroupName) || hostIDs[h.ID] || groups[h.GroupName] {
			return fmt.Errorf("autopilot host %q: id and groupName must be set and unique", h.ID)
		}
		hostIDs[h.ID], groups[h.GroupName], hostGroups[h.GroupName] = true, true, true
		if !validTier(h.Tier) {
			return fmt.Errorf("autopilot host %q: tier must be core or bulk", h.ID)
		}
		if n := len(h.Protocols); n < 1 || n > 2 {
			return fmt.Errorf("autopilot host %q: needs one or two protocols", h.ID)
		}
		protoIDs, nodes := map[string]bool{}, map[string]bool{}
		for _, p := range h.Protocols {
			if blank(p.ID, p.NodeName, p.ProbeGroup) || protoIDs[p.ID] || nodes[p.NodeName] {
				return fmt.Errorf("autopilot host %q: protocol id, nodeName and probeGroup must be set and distinct", h.ID)
			}
			if p.Port < 1 || p.Port > 65535 || ports[p.Port] {
				return fmt.Errorf("autopilot host %q protocol %q: port must be valid and unique", h.ID, p.ID)
			}
			protoIDs[p.ID], nodes[p.NodeName], ports[p.Port] = true, true, true
		}
	}
	laneIDs, wantsCore := map[string]bool{}, false
	for _, l := range c.Lanes {
		if blank(l.ID, l.GroupName) || laneIDs[l.ID] || groups[l.GroupName] {
			return fmt.Errorf("autopilot lane %q: id and groupName must be set and unique", l.ID)
		}
		laneIDs[l.ID], groups[l.GroupName] = true, true
		if !validTier(l.EligibilityKey) {
			return fmt.Errorf("autopilot lane %q: eligibilityKey must be core or bulk", l.ID)
		}
		if l.PinnedHost != "" && !hostGroups[l.PinnedHost] {
			return fmt.Errorf("autopilot lane %q: pinnedHost is not a configured host", l.ID)
		}
		if l.PinnedHost == "" && len(l.PriorityHosts) == 0 {
			return fmt.Errorf("autopilot lane %q: needs priorityHosts or pinnedHost", l.ID)
		}
		for _, name := range l.PriorityHosts {
			if blank(name) || (!hostGroups[name] && !l.AllowPublic) {
				return fmt.Errorf("autopilot lane %q: %q is not a configured host and allowPublic is off", l.ID, name)
			}
		}
		if l.SyncWithCore && (l.ID == coreLaneID || l.PinnedHost != "") {
			return fmt.Errorf("autopilot lane %q: syncWithCore cannot be combined with core or pinnedHost", l.ID)
		}
		wantsCore = wantsCore || l.SyncWithCore
	}
	if wantsCore && !laneIDs[coreLaneID] {
		return errors.New(`autopilot: syncWithCore needs a lane with id "core"`)
	}
	return nil
}

func validTier(v string) bool { return v == "core" || v == "bulk" }

func blank(values ...string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return true
		}
	}
	return false
}
