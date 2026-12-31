package config

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// PrimaryAP returns the primary non-mesh AP node (or the first AP with an SSH host/IP).
func (s *SiteConfig) PrimaryAP() (APNode, bool) {
	if s == nil || len(s.APNodes) == 0 {
		return APNode{}, false
	}
	for _, ap := range s.APNodes {
		if !ap.IsMesh && (ap.SSHHost != "" || ap.IP != "") {
			return ap, true
		}
	}
	for _, ap := range s.APNodes {
		if ap.SSHHost != "" || ap.IP != "" {
			return ap, true
		}
	}
	return s.APNodes[0], true
}

// PrimaryAPSSHTarget returns "user@host" for the primary AP, or "" if unconfigured.
func (s *SiteConfig) PrimaryAPSSHTarget() string {
	ap, ok := s.PrimaryAP()
	if !ok {
		return ""
	}
	host := ap.SSHHost
	if host == "" {
		host = ap.IP
	}
	if host == "" {
		return ""
	}
	user := ap.SSHUser
	if user == "" {
		user = "root"
	}
	return user + "@" + host
}

// PrimaryAPSourceLabel returns a human-readable source string for /api/v1/radios.
func (s *SiteConfig) PrimaryAPSourceLabel() string {
	ap, ok := s.PrimaryAP()
	if !ok {
		return "AP / iwinfo"
	}
	label := ap.Model
	if label == "" {
		label = ap.Name
	}
	if label == "" {
		label = "AP"
	}
	if ap.IP != "" {
		return fmt.Sprintf("%s (%s) / iwinfo", label, ap.IP)
	}
	return label + " / iwinfo"
}

// APByMAC looks up an AP node by MAC address (case-insensitive).
func (s *SiteConfig) APByMAC(mac string) (APNode, bool) {
	if s == nil {
		return APNode{}, false
	}
	ap, ok := s.apByMAC[normalizeMAC(mac)]
	return ap, ok
}

// ClassifyRadioIface maps a wireless interface name using APNodes radio rules.
func (s *SiteConfig) ClassifyRadioIface(ifname string) (uplink, band, ssid string, matched bool) {
	if s != nil {
		for _, ap := range s.APNodes {
			for _, r := range ap.Radios {
				if r.Ifname != "" && r.Ifname == ifname {
					return r.UplinkNode, r.Band, r.SSID, true
				}
			}
		}
		for _, ap := range s.APNodes {
			for _, r := range ap.Radios {
				if r.IfnamePrefix != "" && strings.HasPrefix(ifname, r.IfnamePrefix) {
					return r.UplinkNode, r.Band, r.SSID, true
				}
			}
		}
	}
	if ap, ok := s.PrimaryAP(); ok && ap.ID != "" {
		return ap.ID, "wired", "LAN", false
	}
	return "ap-main", "wired", "LAN", false
}

// FindRadioIfaceBySSID returns the configured radio ifname for an SSID, if any.
func (s *SiteConfig) FindRadioIfaceBySSID(ssid string) string {
	if s == nil || ssid == "" {
		return ""
	}
	for _, ap := range s.APNodes {
		for _, r := range ap.Radios {
			if r.Ifname != "" && r.SSID == ssid {
				return r.Ifname
			}
		}
	}
	return ""
}

// ResolveMeshBackhaulAP returns the mesh APNode whose RadioMACPrefix matches mac.
func (s *SiteConfig) ResolveMeshBackhaulAP(mac string) (APNode, bool) {
	if s == nil {
		return APNode{}, false
	}
	lower := strings.ToLower(strings.TrimSpace(mac))
	for _, ap := range s.APNodes {
		if ap.IsMesh && ap.RadioMACPrefix != "" && strings.Contains(lower, ap.RadioMACPrefix) {
			return ap, true
		}
	}
	return APNode{}, false
}

// IsMeshUplinkNode reports whether an uplinkNode ID belongs to a mesh satellite AP.
func (s *SiteConfig) IsMeshUplinkNode(uplinkNode string) bool {
	if s == nil || uplinkNode == "" {
		return false
	}
	for _, ap := range s.APNodes {
		if ap.IsMesh && ap.ID == uplinkNode {
			return true
		}
	}
	return false
}

// AllInfraMACs returns a deduplicated sorted list of all infrastructure MAC addresses.
func (s *SiteConfig) AllInfraMACs() []string {
	if s == nil || len(s.infraMACSet) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.infraMACSet))
	for m := range s.infraMACSet {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// IsInfraMAC reports whether mac is a configured infrastructure/AP MAC or matches InfraMACMasks.
func (s *SiteConfig) IsInfraMAC(mac string) bool {
	if s == nil {
		return false
	}
	norm := normalizeMAC(mac)
	if norm == "" {
		return false
	}
	if s.infraMACSet[norm] {
		return true
	}
	hw, err := net.ParseMAC(norm)
	if err != nil || len(hw) != 6 {
		return false
	}
	for _, pair := range s.InfraMACMasks {
		mask, _ := net.ParseMAC(pair[0])
		want, _ := net.ParseMAC(pair[1])
		if len(mask) != 6 || len(want) != 6 {
			continue
		}
		match := true
		for i := range hw {
			if hw[i]&mask[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// IsOwnRadioBSSID reports whether a scanned wireless BSSID belongs to this site's own APs.
func (s *SiteConfig) IsOwnRadioBSSID(mac string) bool {
	if s == nil {
		return false
	}
	m := strings.ToLower(strings.TrimSpace(mac))
	if idx := strings.IndexByte(m, '('); idx != -1 {
		m = m[:idx]
	}
	for _, ap := range s.APNodes {
		if ap.RadioMACPrefix != "" && strings.Contains(m, ap.RadioMACPrefix) {
			return true
		}
	}
	return s.IsInfraMAC(m)
}
