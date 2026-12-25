package controlplane

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"homelab-agent/internal/auth"
)

var (
	safeIDRe    = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	safeTokenRe = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,128}$`)
	safeK8sRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,126}[a-z0-9]?$`)

	blockedHosts      = []string{"m2"}
	protectedK8sNS    = []string{"kube-system", "longhorn-system", "cert-manager", "kube-public", "kube-node-lease"}
	allowedDockerActs = []string{"start", "stop", "restart"}
	allowedEgoNodes   = []string{"m5", "m4a", "n305", "nucbox"}
	allowedThermal    = []string{"server_balanced", "heavy_compute", "meeting_quiet"}
	allowedBattery    = []string{"hold_65", "pause_charge", "topup_100"}
)

// ActionSpec describes one allowlisted control-plane action executed by a Spoke.
type ActionSpec struct {
	Name        string `json:"name"`
	Tier        string `json:"tier"` // "L0" read-only | "L1" reversible write
	Scope       string `json:"scope"`
	Capability  string `json:"capability"` // "fnos" | "k3s" | "thermal" | "ops"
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
	if slices.Contains(blockedHosts, h) {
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

// DefaultSpecs returns the full allowlisted Spoke action catalog.
func DefaultSpecs() map[string]ActionSpec {
	var all []ActionSpec
	all = append(all, nasSpecs()...)
	all = append(all, computeSpecs()...)
	all = append(all, thermalOpsSpecs()...)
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
				if err := checkHostAllowed(n); err != nil {
					return err
				}
				if !slices.Contains(allowedEgoNodes, n) {
					return errors.New("node must be one of m5, m4a, n305, nucbox")
				}
				return nil
			},
		},
		{
			Name: "knowledge.status", Tier: "L0", Scope: auth.ScopeRead, Capability: "knowledge",
			Description: "Inspect read-only Knowledge Base (QMD/LanceDB) and memfw memory/conversation/Qdrant counts", TimeoutSec: 20,
		},
		{
			Name: "machine.services", Tier: "L0", Scope: auth.ScopeRead, Capability: "ops",
			Description: "Inspect live running services, listening TCP ports, and top processes on an authorized machine", TimeoutSec: 20,
			validate: func(args map[string]any) error {
				h := strings.ToLower(strArg(args, "host"))
				if h == "" {
					return errors.New("host is required")
				}
				if err := checkHostAllowed(h); err != nil {
					return err
				}
				return nil
			},
		},
	}
}
