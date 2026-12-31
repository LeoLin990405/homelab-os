package controlplane

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"homelab-agent/internal/auth"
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
	criticalServices     = []string{"sshd", "ssh", "tailscaled", "tailscale", "tailscale.ipn", "dropbear", "dnsmasq", "network", "winmgmt", "rpcss"}
	criticalProcesses    = []string{"sshd", "tailscaled", "dropbear", "dnsmasq", "windowserver", "launchd", "systemd", "init", "homelab-agent", "homelab-spoke", "k3s", "containerd", "dockerd", "csrss", "lsass", "wininit", "services", "smss", "svchost"}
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
	if strings.HasPrefix(s, "systemd-") || strings.HasPrefix(s, "com.apple.") {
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
	if slash := strings.LastIndexAny(p, `/\`); slash >= 0 {
		p = p[slash+1:]
	}
	p = strings.TrimSuffix(p, ".exe")
	if p == "" {
		return true
	}
	if strings.HasPrefix(p, "systemd-") || strings.HasPrefix(p, "com.apple.") {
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

// DefaultSpecs returns the full allowlisted Spoke action catalog.
func DefaultSpecs() map[string]ActionSpec {
	var all []ActionSpec
	all = append(all, nasSpecs()...)
	all = append(all, computeSpecs()...)
	all = append(all, thermalOpsSpecs()...)
	all = append(all, machineNativeSpecs()...)
	all = append(all, machineResourceSpecs()...)
	all = append(all, workspaceSpecs()...)
	all = append(all, memfwSpecs()...)
	out := make(map[string]ActionSpec, len(all))
	for _, s := range all {
		out[s.Name] = s
	}
	return out
}

func nasSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "nas.status", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "Query fnOS NAS CPU, temperature, RAM, RAID arrays, and disk inventory", TimeoutSec: 20,
			validate: validateProfileArg,
		},
		{
			Name: "nas.storage", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "Inspect fnOS storage pools, physical disks, or specific disk health/SMART", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := validateProfileArg(args); err != nil {
					return err
				}
				if d := strArg(args, "disk"); d != "" && !safeIDRe.MatchString(d) {
					return errors.New("invalid disk name")
				}
				return nil
			},
		},
		{
			Name: "nas.docker_ls", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "List fnOS Docker containers on a NAS profile", TimeoutSec: 20,
			validate: validateProfileArg,
		},
		{
			Name: "nas.docker_action", Tier: "L1", Scope: auth.ScopeOps, Capability: "fnos",
			Description: "Allowlisted start/stop/restart on a fnOS Docker container", TimeoutSec: 30,
			validate: func(args map[string]any) error {
				if err := validateProfileArg(args); err != nil {
					return err
				}
				cid := strArg(args, "container")
				if cid == "" || !safeTokenRe.MatchString(cid) {
					return errors.New("valid container id or name is required")
				}
				act := strings.ToLower(strArg(args, "action"))
				if !slices.Contains(allowedDockerActs, act) {
					return errors.New("action must be start, stop, or restart")
				}
				return nil
			},
		},
		{
			Name: "nas.apps", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "List installed fnOS App Center packages", TimeoutSec: 20,
			validate: validateProfileArg,
		},
		{
			Name: "nas.files", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "Read-only fnOS directory listing or filename search", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := validateProfileArg(args); err != nil {
					return err
				}
				if q := strArg(args, "query"); q != "" {
					if len(q) > 100 {
						return errors.New("query too long")
					}
					return nil
				}
				p := strArg(args, "path")
				if p == "" {
					return nil
				}
				if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
					return errors.New("path must be absolute without '..'")
				}
				return nil
			},
		},
		{
			Name: "nas.downloads", Tier: "L0", Scope: auth.ScopeRead, Capability: "fnos",
			Description: "Inspect fnOS Download Center tasks and stats", TimeoutSec: 20,
			validate: validateProfileArg,
		},
	}
}

func computeSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "compute.k3s_overview", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "Inspect K3s nodes, namespaces, unhealthy pods, and dev URLs", TimeoutSec: 20,
		},
		{
			Name: "compute.k3s_pods", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "List K3s pods optionally filtered by namespace or unhealthy state", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if ns := strArg(args, "namespace"); ns != "" && !safeK8sRe.MatchString(ns) {
					return errors.New("invalid namespace")
				}
				return nil
			},
		},
		{
			Name: "compute.k3s_pod_logs", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "Fetch trailing logs (max 200 lines) for a K3s pod", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				ns, pod := strArg(args, "namespace"), strArg(args, "pod")
				if !safeK8sRe.MatchString(ns) || !safeK8sRe.MatchString(pod) {
					return errors.New("valid namespace and pod are required")
				}
				if c := strArg(args, "container"); c != "" && !safeK8sRe.MatchString(c) {
					return errors.New("invalid container name")
				}
				if tail, ok := intArg(args, "tailLines"); ok && (tail < 1 || tail > 200) {
					return errors.New("tailLines must be between 1 and 200")
				}
				return nil
			},
		},
		{
			Name: "compute.k3s_events", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "Inspect recent K3s cluster events", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if ns := strArg(args, "namespace"); ns != "" && !safeK8sRe.MatchString(ns) {
					return errors.New("invalid namespace")
				}
				return nil
			},
		},
		{
			Name: "compute.longhorn_status", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "Inspect K3s Longhorn distributed volumes health, state, and attached nodes", TimeoutSec: 20,
		},
		{
			Name: "compute.velero_status", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "Inspect Velero BackupStorageLocations and recent cluster backup status", TimeoutSec: 20,
		},
		{
			Name: "compute.workloads", Tier: "L0", Scope: auth.ScopeRead, Capability: "k3s",
			Description: "List K3s Deployments and StatefulSets with ready/desired replicas", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if ns := strArg(args, "namespace"); ns != "" && !safeK8sRe.MatchString(ns) {
					return errors.New("invalid namespace")
				}
				return nil
			},
		},
		{
			Name: "compute.k3s_rollout_restart", Tier: "L1", Scope: auth.ScopeOps, Capability: "k3s",
			Description: "Controlled rollout restart of a K3s Deployment or StatefulSet in non-system namespaces", TimeoutSec: 25,
			validate: func(args map[string]any) error {
				ns, dep := strArg(args, "namespace"), strArg(args, "deployment")
				if !safeK8sRe.MatchString(ns) || !safeK8sRe.MatchString(dep) {
					return errors.New("valid namespace and deployment are required")
				}
				if kind := strings.ToLower(strArg(args, "kind")); kind != "" && kind != "deployment" && kind != "statefulset" {
					return errors.New("kind must be deployment or statefulset")
				}
				if slices.Contains(protectedK8sNS, ns) {
					return fmt.Errorf("namespace %q is protected", ns)
				}
				return nil
			},
		},
	}
}

func thermalOpsSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "thermal.status", Tier: "L0", Scope: auth.ScopeRead, Capability: "thermal",
			Description: "Read hardware-direct thermal, fan, and battery telemetry via fleet-thermal", TimeoutSec: 30,
			validate: func(args map[string]any) error {
				h := strArg(args, "host")
				if h == "all" {
					return nil
				}
				return checkHostAllowed(h)
			},
		},
		{
			Name: "thermal.diagnose", Tier: "L0", Scope: auth.ScopeRead, Capability: "thermal",
			Description: "Run read-only thermal root-cause diagnosis", TimeoutSec: 25,
			validate: func(args map[string]any) error { return checkHostAllowed(strArg(args, "host")) },
		},
		{
			Name: "thermal.set_policy", Tier: "L1", Scope: auth.ScopeOps, Capability: "thermal",
			Description: "Set TTL-bounded thermal or battery policy override (Tier 0 Hard Guard enforced)", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				h := strArg(args, "host")
				if h == "" {
					return errors.New("host is required")
				}
				if err := checkHostAllowed(h); err != nil {
					return err
				}
				if t := strArg(args, "thermal"); t != "" && !slices.Contains(allowedThermal, t) {
					return errors.New("invalid thermal mode")
				}
				if b := strArg(args, "battery"); b != "" && !slices.Contains(allowedBattery, b) {
					return errors.New("invalid battery mode")
				}
				if lim, ok := intArg(args, "limit"); ok && (lim < 50 || lim > 100) {
					return errors.New("limit must be 50-100")
				}
				if ttl, ok := intArg(args, "ttl"); ok && (ttl < 5 || ttl > 1440) {
					return errors.New("ttl must be 5-1440")
				}
				return nil
			},
		},
		{
			Name: "thermal.fan_control", Tier: "L1", Scope: auth.ScopeOps, Capability: "fanctl",
			Description: "Control macOS AppleSMC hardware fans (status / auto / boost 72% / max 95%, clamped >= minRpm with TTL watchdog)", TimeoutSec: 15,
			validate: func(args map[string]any) error {
				h := strArg(args, "host")
				if h == "" {
					return errors.New("host is required")
				}
				if err := checkHostAllowed(h); err != nil {
					return err
				}
				m := strArg(args, "mode")
				if m != "" && !slices.Contains([]string{"status", "auto", "boost", "max"}, m) {
					return errors.New("mode must be status, auto, boost, or max")
				}
				if ttl, ok := intArg(args, "ttlMin"); ok && (ttl < 5 || ttl > 120) {
					return errors.New("ttlMin must be 5-120")
				}
				return nil
			},
		},
		{
			Name: "cooler.control", Tier: "L1", Scope: auth.ScopeOps, Capability: "cooler",
			Description: "Query, switch, or configure external liquid cooler mode & auto-governor policy via TempMonitor CLI", TimeoutSec: 25,
			validate: func(args map[string]any) error {
				if h := strArg(args, "host"); h != "" {
					if err := checkHostAllowed(h); err != nil {
						return err
					}
				}
				op := strings.ToLower(strArg(args, "op"))
				if op == "" {
					op = "status"
				}
				if !slices.Contains([]string{"status", "mode", "policy", "ensure", "restart"}, op) {
					return errors.New("op must be status, mode, policy, ensure, or restart")
				}
				if op == "mode" {
					m := strings.ToLower(strArg(args, "mode"))
					if !slices.Contains([]string{"conservative", "strong", "const", "weak", "3stage-conservative", "3stage-strong"}, m) {
						return errors.New("mode must be conservative, strong, const, weak, 3stage-conservative, or 3stage-strong")
					}
				}
				return nil
			},
		},
		{
			Name: "ops.tri_layer_status", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Parallel 3-layer check (Tailscale SSH + CrossDesk 52888 + Ego-lite + lock state)", TimeoutSec: 25,
			validate: func(args map[string]any) error {
				only := strArg(args, "only")
				if only == "" {
					return nil
				}
				for _, part := range strings.Split(only, ",") {
					if err := checkHostAllowed(part); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Name: "ops.ego_route", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Show static cross-host Ego-lite browser routing table", TimeoutSec: 12,
		},
		{
			Name: "ops.ego_check", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Verify Ego-lite browser readiness on an authorized host", TimeoutSec: 25,
			validate: func(args map[string]any) error {
				n := strings.ToLower(strArg(args, "node"))
				if n == "" {
					return errors.New("node is required")
				}
				if err := checkHostAllowed(n); err != nil {
					return err
				}
				if allowed := currentAllowedEgoNodes(); len(allowed) > 0 && !slices.Contains(allowed, n) {
					return fmt.Errorf("node %q is not in configured allowedEgoNodes", n)
				}
				return nil
			},
		},
		{
			Name: "knowledge.status", Tier: "L0", Scope: auth.ScopeRead, Capability: "knowledge",
			Description: "Inspect read-only Knowledge Base (QMD/LanceDB), memfw memory/conversation/Qdrant counts, and Vectorization Workflow status", TimeoutSec: 20,
		},
		{
			Name: "knowledge.vector_run", Tier: "L1", Scope: auth.ScopeOps, Capability: "knowledge",
			Description: "Trigger incremental vectorization workflow (lancedb, memfw, or tunnel_reconnect) on the registered knowledge host", TimeoutSec: 30,
			validate: func(args map[string]any) error {
				p := strings.ToLower(strArg(args, "pipeline"))
				if p != "lancedb" && p != "memfw" && p != "tunnel_reconnect" {
					return errors.New("pipeline must be one of lancedb, memfw, tunnel_reconnect")
				}
				if s := strings.ToLower(strArg(args, "scope")); s != "" && s != "all" && s != "memory" && s != "knowledge" {
					return errors.New("scope must be one of all, memory, knowledge")
				}
				return nil
			},
		},
		{
			Name: "machine.services", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Inspect live running services, listening TCP ports, and top processes on an authorized machine", TimeoutSec: 20,
			validate: requireAllowedHost,
		},
	}
}

func machineNativeSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "machine.service_logs", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Fetch recent native service logs across OpenWrt, Linux, macOS, and Windows hosts", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				if err := ValidateServiceName(strArg(args, "service")); err != nil {
					return err
				}
				if args != nil && args["lines"] != nil {
					lines, ok := intArg(args, "lines")
					if !ok || lines < 1 || lines > 200 {
						return errors.New("lines must be an integer between 1 and 200")
					}
				}
				return nil
			},
		},
		{
			Name: "machine.service_control", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Start, stop, or restart a non-critical native service across OpenWrt, Linux, macOS, and Windows hosts", TimeoutSec: 25,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				return CheckServiceControlAllowed(strArg(args, "service"), strArg(args, "action"))
			},
		},
		{
			Name: "machine.os_inspect", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Run read-only OS-native inspection (updates, wsl, uci, pmset, or info) on an authorized host", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				kind := strings.ToLower(strArg(args, "kind"))
				if !slices.Contains(allowedInspectKinds, kind) {
					return errors.New("kind must be one of updates, wsl, uci, pmset, info")
				}
				return nil
			},
		},
		{
			Name: "machine.power", Tier: "L2", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Guarded native host power operation (reboot, sleep, poweroff, k3s-s5, win-s3, macos-lowpower-on/off) requiring explicit confirm=true", TimeoutSec: 45,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				act := strings.ToLower(strArg(args, "action"))
				allowed := []string{"reboot", "sleep", "poweroff", "k3s-s5", "linux-s5", "linux-s3", "win-s3", "macos-lowpower-on", "macos-lowpower-off"}
				if !slices.Contains(allowed, act) {
					return errors.New("action must be one of reboot, sleep, poweroff, k3s-s5, linux-s5, linux-s3, win-s3, macos-lowpower-on, macos-lowpower-off")
				}
				confirmed, ok := args["confirm"].(bool)
				if !ok || !confirmed {
					return errors.New("confirm=true is required for machine.power")
				}
				return nil
			},
		},
		{
			Name: "nas.spindown", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Zero-wake SATA/SAS HDD spindown inspection and low-power/full container+standby control on mechanical NAS hosts (never touches NVMe)", TimeoutSec: 60,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				act := strings.ToLower(strArg(args, "action"))
				if act == "" {
					act = "status"
				}
				if !slices.Contains([]string{"status", "low-power", "full", "standby"}, act) {
					return errors.New("action must be status, low-power, full, or standby")
				}
				if args != nil && args["idleMinutes"] != nil {
					m, ok := intArg(args, "idleMinutes")
					if !ok || m < 0 || m > 240 {
						return errors.New("idleMinutes must be between 0 and 240")
					}
				}
				return nil
			},
		},
		{
			Name: "machine.upgrade", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Run non-destructive package manager upgrade on an authorized host (openwrt requires confirm=true; blocked/readonly/fnOS rejected)", TimeoutSec: 300,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				if strings.EqualFold(strArg(args, "host"), "q2c") {
					return errors.New("host is readonly and cannot be upgraded")
				}
				if args != nil && args["confirm"] != nil {
					if _, ok := args["confirm"].(bool); !ok {
						return errors.New("confirm must be a boolean")
					}
				}
				return nil
			},
		},
	}
}

func machineResourceSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "machine.memory_inspect", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Inspect live RAM breakdown, swap, memory pressure, OOM events, top memory processes, and loaded Ollama models", TimeoutSec: 20,
			validate: requireAllowedHost,
		},
		{
			Name: "machine.storage_inspect", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Inspect filesystem mounts and zero-risk regenerable cache sizes on an authorized host", TimeoutSec: 25,
			validate: requireAllowedHost,
		},
		{
			Name: "machine.ollama_unload", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Unload an active Ollama model from RAM/VRAM via ollama stop (never removes weights)", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				return ValidateModelName(strArg(args, "model"))
			},
		},
		{
			Name: "machine.cache_clean", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Clean one allowlisted zero-risk regenerable cache target (arbitrary paths rejected)", TimeoutSec: 30,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				return ValidateCacheCleanTarget(strArg(args, "target"))
			},
		},
		{
			Name: "machine.process_kill", Tier: "L2", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Send SIGTERM to a non-critical process by PID requiring confirm=true (critical infra processes hard-blocked)", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				pid, ok := intArg(args, "pid")
				if !ok || pid <= 1 {
					return errors.New("pid must be an integer > 1")
				}
				confirmed, ok := args["confirm"].(bool)
				if !ok || !confirmed {
					return errors.New("confirm=true is required for machine.process_kill")
				}
				return nil
			},
		},
	}
}

func workspaceSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "router.overview", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Inspect OpenWrt router hostname, model, uptime, load, interfaces, Wi-Fi radios, DHCP leases, init.d services, and recent logs via SSH",
			TimeoutSec:  25,
			validate:    requireAllowedHost,
		},
		{
			Name: "router.service_restart", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Restart a safe /etc/init.d/<service> daemon on an authorized OpenWrt router via SSH",
			TimeoutSec:  25,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				svc := strArg(args, "service")
				if err := ValidateRouterServiceID(svc); err != nil {
					return err
				}
				return CheckServiceControlAllowed(svc, "restart")
			},
		},
		{
			Name: "terminal.exec", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Run a single-line command (<=512 chars, 20s timeout, 32KB output cap) on an authorized host via SSH or local Spoke",
			TimeoutSec:  25,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				if err := ValidateTerminalCommand(strArg(args, "cmd")); err != nil {
					return err
				}
				return ValidateTerminalCwd(strArg(args, "cwd"))
			},
		},
		{
			Name: "desktop.launch", Tier: "L1", Scope: auth.ScopeOps, Capability: "ops",
			Description: "Copy optional CrossDesk ID to clipboard and launch CrossDesk.app on the local macOS desktop Spoke",
			TimeoutSec:  15,
			validate: func(args map[string]any) error {
				if err := requireAllowedHost(args); err != nil {
					return err
				}
				return ValidateCrossDeskID(strArg(args, "crossdeskId"))
			},
		},
		{
			Name: "desktop.screenshot", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Capture a resized JPEG desktop preview (max 960px, <=220KB) over SSH or local desktop Spoke",
			TimeoutSec:  25,
			validate:    requireAllowedHost,
		},
	}
}
