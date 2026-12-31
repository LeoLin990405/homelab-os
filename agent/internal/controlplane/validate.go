package controlplane

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var (
	safeIDRe          = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	safeTokenRe       = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,128}$`)
	safeK8sRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,126}[a-z0-9]?$`)
	safeCwdRe         = regexp.MustCompile(`^[a-zA-Z0-9._/\\:~ -]{1,256}$`)
	safeCrossDeskIDRe = regexp.MustCompile(`^[a-zA-Z0-9._ -]{1,64}$`)

	policyMu             sync.RWMutex
	blockedHosts         []string
	allowedEgoNodes      []string
	protectedK8sNS       = []string{"kube-system", "longhorn-system", "cert-manager", "kube-public", "kube-node-lease"}
	allowedDockerActs    = []string{"start", "stop", "restart"}
	allowedServiceActs   = []string{"restart", "start", "stop"}
	allowedInspectKinds  = []string{"updates", "wsl", "uci", "pmset", "info"}
	allowedCacheTargets  = []string{"ollama_kv", "go_build", "pnpm", "npm", "brew", "docker_dangling", "journalctl"}
	criticalServices     = []string{"sshd", "ssh", "tailscaled", "tailscale", "tailscale.ipn", "dropbear", "dnsmasq", "network", "winmgmt", "rpcss", "homelab-agent", "homelab-spoke", "homelab-fanctl", "hl-home", "sing-box", "mihomo", "firewall", "uhttpd"}
	criticalProcesses    = []string{"sshd", "tailscaled", "dropbear", "dnsmasq", "windowserver", "launchd", "systemd", "init", "homelab-agent", "homelab-spoke", "homelab-fanctl", "hl-home", "sing-box", "mihomo", "kernel_task", "loginwindow", "k3s", "containerd", "dockerd", "csrss", "lsass", "wininit", "services", "smss", "svchost"}
	allowedThermal       = []string{"server_balanced", "heavy_compute", "meeting_quiet"}
	allowedBattery       = []string{"hold_65", "pause_charge", "topup_100"}
)

func normalizePolicyList(items []string) []string {
	var out []string
	for _, item := range items {
		v := strings.ToLower(strings.TrimSpace(item))
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// SetPolicy updates the runtime host-isolation blocklist and optional Ego-lite node allowlist.
func SetPolicy(blocked, egoNodes []string) {
	b := normalizePolicyList(blocked)
	e := normalizePolicyList(egoNodes)
	policyMu.Lock()
	blockedHosts = b
	allowedEgoNodes = e
	policyMu.Unlock()
}

// IsBlockedHost reports whether host is in the configured runtime blocklist.
func IsBlockedHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	policyMu.RLock()
	blocked := slices.Contains(blockedHosts, h)
	policyMu.RUnlock()
	return blocked
}

func currentAllowedEgoNodes() []string {
	policyMu.RLock()
	out := append([]string(nil), allowedEgoNodes...)
	policyMu.RUnlock()
	return out
}

// ActionSpec describes one allowlisted control-plane action executed by a Spoke.
type ActionSpec struct {
	Name        string `json:"name"`
	Tier        string `json:"tier"` // "L0" read-only | "L1" reversible write | "L2" high-impact guarded
	Scope       string `json:"scope"`
	Capability  string `json:"capability"` // "fnos" | "k3s" | "thermal" | "fanctl" | "ops"
	Description string `json:"description"`
	TimeoutSec  int    `json:"timeoutSec"`
	validate    func(args map[string]any) error
}

func strArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func intArg(args map[string]any, key string) (int, bool) {
	if args == nil {
		return 0, false
	}
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	default:
		return 0, false
	}
}

func checkHostAllowed(host string) error {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return nil
	}
	if IsBlockedHost(h) {
		return fmt.Errorf("host %q is blocked by Homelab isolation policy", h)
	}
	if !safeIDRe.MatchString(h) {
		return errors.New("invalid host identifier")
	}
	return nil
}

func validateProfileArg(args map[string]any) error {
	p := strArg(args, "profile")
	if p == "" || !safeIDRe.MatchString(p) {
		return errors.New("valid profile is required")
	}
	return nil
}

// ValidateServiceName ensures a service/unit/label name is safe for cross-OS CLI use.
func ValidateServiceName(service string) error {
	svc := strings.TrimSpace(service)
	if svc == "" {
		return errors.New("service is required")
	}
	if strings.HasPrefix(svc, "-") || strings.Contains(svc, "/") || strings.Contains(svc, "..") {
		return errors.New("invalid service identifier")
	}
	if !safeTokenRe.MatchString(svc) {
		return errors.New("invalid service identifier")
	}
	return nil
}

// IsCriticalService reports whether stopping the service would risk host/network lockout.
func IsCriticalService(service string) bool {
	s := strings.ToLower(strings.TrimSpace(service))
	s = strings.TrimSuffix(s, ".service")
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "systemd-") || strings.HasPrefix(s, "com.apple.") || strings.HasPrefix(s, "com.leo.homelab") {
		return true
	}
	return slices.Contains(criticalServices, s)
}

// CheckServiceControlAllowed enforces cross-OS service control guardrails.
func CheckServiceControlAllowed(service, action string) error {
	if err := ValidateServiceName(service); err != nil {
		return err
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if !slices.Contains(allowedServiceActs, act) {
		return errors.New("action must be restart, start, or stop")
	}
	low := strings.ToLower(strings.TrimSpace(service))
	if strings.HasPrefix(low, "com.apple.") {
		return fmt.Errorf("service %q is protected macOS system service", service)
	}
	if act == "stop" && IsCriticalService(service) {
		return fmt.Errorf("stopping critical service %q is blocked by safety guard", service)
	}
	return nil
}

// ValidateModelName ensures an Ollama model identifier is safe for CLI invocation.
func ValidateModelName(model string) error {
	m := strings.TrimSpace(model)
	if m == "" {
		return errors.New("model is required")
	}
	if strings.HasPrefix(m, "-") || strings.Contains(m, "..") || !safeTokenRe.MatchString(m) {
		return errors.New("invalid model identifier")
	}
	return nil
}

// ValidateCacheCleanTarget ensures target belongs to the strict zero-risk cache allowlist.
func ValidateCacheCleanTarget(target string) error {
	t := strings.ToLower(strings.TrimSpace(target))
	if !slices.Contains(allowedCacheTargets, t) {
		return errors.New("target must be one of ollama_kv, go_build, pnpm, npm, brew, docker_dangling, journalctl")
	}
	return nil
}

// IsCriticalProcessName reports whether killing the given process name is hard-blocked.
func IsCriticalProcessName(name string) bool {
	p := strings.ToLower(strings.TrimSpace(name))
	// Strip Windows drive prefix (e.g. "c:\windows\system32\csrss.exe") BEFORE splitting on ':',
	// so the drive colon doesn't truncate the path into "c".
	if len(p) >= 2 && p[0] >= 'a' && p[0] <= 'z' && p[1] == ':' {
		p = p[2:]
	}
	// Strip OpenSSH/Linux argument suffixes (e.g. "sshd: leo@pts/0", "sshd [priv]") before basename extraction,
	// because tty suffixes like "pts/0" contain '/' that would otherwise fool LastIndexAny.
	if idx := strings.IndexAny(p, ":["); idx > 0 {
		p = strings.TrimSpace(p[:idx])
	}
	if slash := strings.LastIndexAny(p, `/\`); slash >= 0 {
		p = p[slash+1:]
	}
	p = strings.Trim(strings.TrimSpace(p), "()")
	if idx := strings.IndexByte(p, ' '); idx > 0 {
		p = p[:idx]
	}
	p = strings.TrimSuffix(p, ".exe")
	if p == "" {
		return true
	}
	if strings.HasPrefix(p, "systemd-") || strings.HasPrefix(p, "com.apple.") || strings.HasPrefix(p, "com.leo.homelab") {
		return true
	}
	return slices.Contains(criticalProcesses, p)
}

// ValidateRouterServiceID ensures an OpenWrt /etc/init.d/<service> name is safe.
func ValidateRouterServiceID(service string) error {
	svc := strings.TrimSpace(service)
	if svc == "" {
		return errors.New("service is required")
	}
	if strings.HasPrefix(svc, "-") || strings.Contains(svc, "..") || !safeIDRe.MatchString(svc) {
		return errors.New("invalid router service identifier")
	}
	return nil
}

// ValidateTerminalCommand ensures a terminal command is non-empty, single-line, and bounded.
func ValidateTerminalCommand(cmd string) error {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return errors.New("cmd is required")
	}
	if len(trimmed) > 512 {
		return errors.New("cmd exceeds 512 character limit")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return errors.New("cmd must be single-line")
	}
	return nil
}

// ValidateTerminalCwd ensures an optional working directory path contains no shell metacharacters or traversal.
func ValidateTerminalCwd(cwd string) error {
	trimmed := strings.TrimSpace(cwd)
	if trimmed == "" {
		return nil
	}
	if strings.Contains(trimmed, "..") || !safeCwdRe.MatchString(trimmed) {
		return errors.New("invalid cwd path")
	}
	return nil
}

// ValidateCrossDeskID ensures an optional CrossDesk device ID is safe for clipboard copy.
func ValidateCrossDeskID(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return nil
	}
	if !safeCrossDeskIDRe.MatchString(trimmed) {
		return errors.New("invalid crossdeskId")
	}
	return nil
}

func requireAllowedHost(args map[string]any) error {
	h := strings.ToLower(strArg(args, "host"))
	if h == "" {
		return errors.New("host is required")
	}
	return checkHostAllowed(h)
}
