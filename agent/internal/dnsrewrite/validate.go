package dnsrewrite

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/config"
)

// Local rewrites are served by the running dnsmasq from one extra hosts file.
// A change rewrites that file and sends SIGHUP: no dnsmasq or DHCP restart.
// The list itself lives in a small overlay file so it can be rebuilt after a
// reboot clears /tmp.
const (
	HostsPath        = "/tmp/hosts/homelab-rewrites"
	StatePath        = "/etc/homelab-rewrites.json"
	MaxEntries       = 64
	MixinHostsBegin  = "# homelab-rewrites:hosts:begin"
	MixinHostsEnd    = "# homelab-rewrites:hosts:end"
	MixinFilterBegin = "# homelab-rewrites:filter:begin"
	MixinFilterEnd   = "# homelab-rewrites:filter:end"
	VerifyTimeout    = 8 * time.Second
)

var (
	ErrClosed     = errors.New("本地解析写入尚未开放")
	ErrProtected  = errors.New("管理域名不可改写")
	ErrRolledBack = errors.New("解析变更失败，已还原")
	ErrPending    = errors.New("上一次变更尚未恢复")
	// Neutral baseline names that stay protected even without site.json;
	// deployment-specific console/service domains come from SiteConfig.
	DefaultProtectedDomains = []string{
		"homeassistant.local", "localhost", "local",
	}
)

// DNSRewrite represents one local DNS A/AAAA override record.
type DNSRewrite struct {
	Domain    string `json:"domain"`
	A         string `json:"a,omitempty"`
	AAAA      string `json:"aaaa,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

// Check is one answer the running dnsmasq must give after a change:
// Want has to be among the answers of the family, Gone must not be.
type Check struct {
	Domain  string
	Network string // ip4 | ip6
	Want    string
	Gone    string
}

// Checks builds verification checks for both families of changed names.
func Checks(from, to []DNSRewrite) []Check {
	old := make(map[string]DNSRewrite, len(from))
	for _, e := range from {
		old[e.Domain] = e
	}
	var out []Check
	add := func(domain, network, was, now string) {
		if was == "" && now == "" {
			return
		}
		if was == now {
			was = ""
		}
		out = append(out, Check{Domain: domain, Network: network, Want: now, Gone: was})
	}
	for _, e := range to {
		was := old[e.Domain]
		delete(old, e.Domain)
		if was.A == e.A && was.AAAA == e.AAAA {
			continue
		}
		add(e.Domain, "ip4", was.A, e.A)
		add(e.Domain, "ip6", was.AAAA, e.AAAA)
	}
	for _, was := range old {
		add(was.Domain, "ip4", was.A, "")
		add(was.Domain, "ip6", was.AAAA, "")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		return out[i].Network < out[j].Network
	})
	return out
}

// HasGone reports whether any check requires confirming removal of an old answer.
func HasGone(checks []Check) bool {
	for _, c := range checks {
		if c.Gone != "" {
			return true
		}
	}
	return false
}

// RebuildChecks merges full Want checks for the confirmed list with any Gone
// checks retained from a prior failed deletion verify.
func RebuildChecks(basis, entries []DNSRewrite) []Check {
	checks := Checks(nil, entries)
	if basis == nil {
		return checks
	}
	seen := make(map[string]bool, len(checks))
	for _, c := range checks {
		seen[c.Domain+"|"+c.Network+"|"+c.Want+"|"+c.Gone] = true
	}
	for _, c := range Checks(basis, entries) {
		key := c.Domain + "|" + c.Network + "|" + c.Want + "|" + c.Gone
		if !seen[key] {
			checks = append(checks, c)
			seen[key] = true
		}
	}
	return checks
}

// NormalizeDomain validates and lowercases a DNS rewrite domain name.
func NormalizeDomain(raw string) (string, error) {
	d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if len(d) < 3 || len(d) > 253 || !strings.Contains(d, ".") {
		return "", errors.New("域名无效")
	}
	labels := strings.Split(d, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("域名无效")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return "", errors.New("域名无效")
			}
		}
	}
	// RFC 1123/3696: top-level label cannot be all-numeric (blocks raw IPv4 literals like 192.0.2.1).
	tld := labels[len(labels)-1]
	allDigits := true
	for _, c := range tld {
		if c < '0' || c > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return "", errors.New("域名无效")
	}
	return d, nil
}

// IsProtected reports whether domain collides with baseline, site-configured, or dnsmasq-reserved names.
func IsProtected(domain string, site *config.SiteConfig, reserved []string) bool {
	if site == nil {
		site = config.Default()
	}
	candidates := append([]string(nil), DefaultProtectedDomains...)
	candidates = append(candidates, site.ProtectedRewriteDomains()...)
	for _, p := range candidates {
		p = strings.ToLower(strings.Trim(p, "."))
		if p != "" && (domain == p || strings.HasSuffix(domain, "."+p) && !strings.Contains(p, ".") || strings.HasSuffix(p, "."+domain)) {
			return true
		}
	}
	// dnsmasq address=/domain/ip shadows both domain and every subdomain *.domain.
	for _, p := range reserved {
		p = strings.ToLower(strings.Trim(p, "."))
		if p != "" && (domain == p || strings.HasSuffix(domain, "."+p) || strings.HasSuffix(p, "."+domain)) {
			return true
		}
	}
	return false
}

func isUsableAddr(a netip.Addr) bool {
	return a.IsValid() && !a.IsUnspecified() && !a.IsLoopback() && !a.IsMulticast() && !a.IsLinkLocalUnicast() && a.Zone() == ""
}

func validatePersistedEntries(entries []DNSRewrite) error {
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		d, err := NormalizeDomain(e.Domain)
		if err != nil || d != e.Domain || seen[d] {
			return errors.New("本地解析记录损坏")
		}
		if e.A == "" && e.AAAA == "" {
			return errors.New("本地解析记录损坏")
		}
		if e.A != "" {
			a, err := netip.ParseAddr(e.A)
			if err != nil || !a.Is4() || !isUsableAddr(a) || a.String() != e.A {
				return errors.New("本地解析记录损坏")
			}
		}
		if e.AAAA != "" {
			a, err := netip.ParseAddr(e.AAAA)
			if err != nil || !a.Is6() || a.Is4In6() || !isUsableAddr(a) || a.String() != e.AAAA {
				return errors.New("本地解析记录损坏")
			}
		}
		seen[d] = true
	}
	return nil
}

// Normalize validates and canonicalizes one DNS rewrite entry.
func Normalize(in DNSRewrite, site *config.SiteConfig, reserved []string) (DNSRewrite, error) {
	d, err := NormalizeDomain(in.Domain)
	if err != nil {
		return DNSRewrite{}, err
	}
	if IsProtected(d, site, reserved) {
		return DNSRewrite{}, ErrProtected
	}
	out := DNSRewrite{Domain: d}
	if v := strings.TrimSpace(in.A); v != "" {
		a, e := netip.ParseAddr(v)
		if e != nil || !a.Is4() || !isUsableAddr(a) {
			return DNSRewrite{}, errors.New("IPv4 地址无效")
		}
		out.A = a.String()
	}
	if v := strings.TrimSpace(in.AAAA); v != "" {
		a, e := netip.ParseAddr(v)
		if e != nil || !a.Is6() || a.Is4In6() || !isUsableAddr(a) {
			return DNSRewrite{}, errors.New("IPv6 地址无效")
		}
		out.AAAA = a.String()
	}
	if out.A == "" && out.AAAA == "" {
		return DNSRewrite{}, errors.New("至少填写一个地址")
	}
	return out, nil
}

// RenderHosts formats DNS rewrites into a dnsmasq hosts file body.
func RenderHosts(entries []DNSRewrite) []byte {
	if len(entries) == 0 {
		return nil
	}
	var b bytes.Buffer
	b.WriteString("# HomeLab local rewrites. Edited by homelab-agent.\n")
	seen := make(map[string]bool, len(entries))
	emitted := 0
	for _, e := range entries {
		d, err := NormalizeDomain(e.Domain)
		if err != nil || d != e.Domain || seen[d] {
			continue
		}
		var aStr, aaaaStr string
		if e.A != "" {
			a, err := netip.ParseAddr(e.A)
			if err != nil || !a.Is4() || !isUsableAddr(a) {
				continue
			}
			aStr = a.String()
		}
		if e.AAAA != "" {
			a, err := netip.ParseAddr(e.AAAA)
			if err != nil || !a.Is6() || a.Is4In6() || !isUsableAddr(a) {
				continue
			}
			aaaaStr = a.String()
		}
		if aStr == "" && aaaaStr == "" {
			continue
		}
		seen[d] = true
		if aStr != "" {
			fmt.Fprintf(&b, "%s %s\n", aStr, d)
			emitted++
		}
		if aaaaStr != "" {
			fmt.Fprintf(&b, "%s %s\n", aaaaStr, d)
			emitted++
		}
	}
	if emitted == 0 {
		return nil
	}
	return b.Bytes()
}

// ParseHosts recovers the list currently published in a dnsmasq hosts file.
func ParseHosts(b []byte) []DNSRewrite {
	byDomain := map[string]*DNSRewrite{}
	var order []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		ip, domain := fields[0], strings.ToLower(strings.TrimSuffix(fields[1], "."))
		e := byDomain[domain]
		if e == nil {
			e = &DNSRewrite{Domain: domain}
			byDomain[domain] = e
			order = append(order, domain)
		}
		if ip4 := net.ParseIP(ip); ip4 != nil && ip4.To4() != nil {
			e.A = ip
		} else if ip6 := net.ParseIP(ip); ip6 != nil {
			e.AAAA = ip
		}
	}
	out := make([]DNSRewrite, 0, len(order))
	for _, d := range order {
		out = append(out, *byDomain[d])
	}
	return out
}

// AnswerOK judges one DNS lookup result against a verification Check.
func AnswerOK(c Check, got []netip.Addr, err error) bool {
	if err != nil {
		var dnsErr *net.DNSError
		return c.Want == "" && errors.As(err, &dnsErr) && dnsErr.IsNotFound
	}
	want, gone := c.Want == "", false
	for _, a := range got {
		ip := a.Unmap().String()
		want = want || ip == c.Want
		gone = gone || c.Gone != "" && ip == c.Gone
	}
	return want && !gone
}
