package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

type spokeToolEntry struct {
	scope  string
	action string
	tier   string
	def    toolDef
}

var spokeTools = []spokeToolEntry{
	{
		scope: auth.ScopeRead, action: "nas.status", tier: "L0",
		def: toolDef{
			Name:        "nas_status",
			Description: "Query fnOS NAS CPU, temperature, RAM, swap, RAID arrays, and disk inventory via connected Spoke.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "nas.storage", tier: "L0",
		def: toolDef{
			Name:        "nas_storage",
			Description: "Inspect fnOS NAS storage pools, physical disks, or specific disk health/SMART via connected Spoke.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}, "disk": map[string]any{"type": "string", "maxLength": 32}, "smart": map[string]any{"type": "boolean"}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "nas.docker_ls", tier: "L0",
		def: toolDef{
			Name:        "nas_docker_ls",
			Description: "List fnOS Docker containers on a NAS profile (gracefully reports unavailable on non-Docker NAS).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "nas.docker_action", tier: "L1",
		def: toolDef{
			Name:        "nas_docker_action",
			Description: "Allowlisted start/stop/restart action on a fnOS Docker container (destructive actions forbidden).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}, "container": map[string]any{"type": "string", "maxLength": 128}, "action": map[string]any{"type": "string", "enum": []string{"start", "stop", "restart"}}}, "required": []string{"profile", "container", "action"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "nas.apps", tier: "L0",
		def: toolDef{
			Name:        "nas_apps",
			Description: "List installed fnOS App Center packages and update status on a NAS profile.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "nas.files", tier: "L0",
		def: toolDef{
			Name:        "nas_files",
			Description: "Read-only fnOS directory listing or filename search on a NAS profile.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}, "path": map[string]any{"type": "string", "maxLength": 256}, "query": map[string]any{"type": "string", "maxLength": 100}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "nas.downloads", tier: "L0",
		def: toolDef{
			Name:        "nas_downloads",
			Description: "Inspect fnOS Download Center tasks and stats (read-only).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "maxLength": 32}}, "required": []string{"profile"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.k3s_overview", tier: "L0",
		def: toolDef{
			Name:        "compute_k3s_overview",
			Description: "Inspect K3s cluster nodes, namespaces, unhealthy pods, and Homelab cloud-stack dev URLs.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.k3s_pods", tier: "L0",
		def: toolDef{
			Name:        "compute_k3s_pods",
			Description: "List K3s pods optionally filtered by namespace or unhealthy state.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"namespace": map[string]any{"type": "string", "maxLength": 64}, "unhealthyOnly": map[string]any{"type": "boolean"}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.k3s_pod_logs", tier: "L0",
		def: toolDef{
			Name:        "compute_k3s_pod_logs",
			Description: "Fetch trailing logs (max 200 lines) for a K3s pod via connected Spoke.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"namespace": map[string]any{"type": "string", "maxLength": 64}, "pod": map[string]any{"type": "string", "maxLength": 128}, "tailLines": map[string]any{"type": "integer", "minimum": 1, "maximum": 200}, "container": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"namespace", "pod"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.k3s_events", tier: "L0",
		def: toolDef{
			Name:        "compute_k3s_events",
			Description: "Inspect recent K3s cluster warning/normal events.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"namespace": map[string]any{"type": "string", "maxLength": 64}, "warningsOnly": map[string]any{"type": "boolean"}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.longhorn_status", tier: "L0",
		def: toolDef{
			Name:        "compute_longhorn_status",
			Description: "Inspect K3s Longhorn distributed storage volumes health, state, and attached nodes.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.velero_status", tier: "L0",
		def: toolDef{
			Name:        "compute_velero_status",
			Description: "Inspect Velero BackupStorageLocations and recent K3s cluster backup runs.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "compute.workloads", tier: "L0",
		def: toolDef{
			Name:        "compute_workloads",
			Description: "List K3s Deployments and StatefulSets with ready/desired replicas.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"namespace": map[string]any{"type": "string", "maxLength": 64}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "compute.k3s_rollout_restart", tier: "L1",
		def: toolDef{
			Name:        "compute_k3s_rollout_restart",
			Description: "Trigger a controlled rollout restart of a K3s Deployment or StatefulSet in non-system namespaces.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"namespace": map[string]any{"type": "string", "maxLength": 64}, "deployment": map[string]any{"type": "string", "maxLength": 128}, "kind": map[string]any{"type": "string", "enum": []string{"deployment", "statefulset"}}}, "required": []string{"namespace", "deployment"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "thermal.status", tier: "L0",
		def: toolDef{
			Name:        "thermal_status",
			Description: "Read hardware-direct thermal, fan, and battery telemetry via fleet-thermal (blocked hosts enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 32}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "thermal.diagnose", tier: "L0",
		def: toolDef{
			Name:        "thermal_diagnose",
			Description: "Run read-only thermal root-cause diagnosis via fleet-thermal (blocked hosts enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 32}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "thermal.set_policy", tier: "L1",
		def: toolDef{
			Name:        "thermal_set_policy",
			Description: "Set TTL-bounded thermal or battery policy override (Tier 0 Hard Guard and host isolation enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 32}, "thermal": map[string]any{"type": "string", "enum": []string{"server_balanced", "heavy_compute", "meeting_quiet"}}, "battery": map[string]any{"type": "string", "enum": []string{"hold_65", "pause_charge", "topup_100"}}, "limit": map[string]any{"type": "integer", "minimum": 50, "maximum": 100}, "ttl": map[string]any{"type": "integer", "minimum": 5, "maximum": 1440}, "reason": map[string]any{"type": "string", "maxLength": 120}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "thermal.fan_control", tier: "L1",
		def: toolDef{
			Name:        "thermal_fan_control",
			Description: "Read or boost macOS AppleSMC hardware fans (auto, boost 72%, max 95%, or toggle autoGuard) with mandatory TTL watchdog and min-RPM safety clamp.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 32}, "mode": map[string]any{"type": "string", "enum": []string{"status", "auto", "boost", "max"}}, "ttlMin": map[string]any{"type": "integer", "minimum": 5, "maximum": 120}, "autoGuard": map[string]any{"type": "boolean"}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "ops.tri_layer_status", tier: "L0",
		def: toolDef{
			Name:        "ops_tri_layer_status",
			Description: "Run parallel 3-layer Homelab check (Tailscale SSH + CrossDesk 52888 + Ego-lite + Windows lock).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"only": map[string]any{"type": "string", "maxLength": 128}}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "ops.ego_route", tier: "L0",
		def: toolDef{
			Name:        "ops_ego_route",
			Description: "Show static cross-host Ego-lite browser routing table.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "ops.ego_check", tier: "L0",
		def: toolDef{
			Name:        "ops_ego_check",
			Description: "Verify Ego-lite browser readiness on an authorized host.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"node": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"node"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "knowledge.status", tier: "L0",
		def: toolDef{
			Name:        "knowledge_stack_status",
			Description: "Read-only operational counts for QMD knowledge base (docs/vectors/coverage), memfw memory vault (memories/candidates/sessions/turns), Qdrant points, LanceDB health, and Vectorization Workflow progress (no private content).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "knowledge.vector_run", tier: "L1",
		def: toolDef{
			Name:        "knowledge_vector_run",
			Description: "Trigger incremental vectorization workflow on the registered knowledge host (pipeline: lancedb | memfw | tunnel_reconnect; optional scope for lancedb: all | memory | knowledge).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pipeline": map[string]any{"type": "string", "enum": []string{"lancedb", "memfw", "tunnel_reconnect"}},
					"scope":    map[string]any{"type": "string", "enum": []string{"all", "memory", "knowledge"}},
				},
				"required":             []string{"pipeline"},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "machine.services", tier: "L0",
		def: toolDef{
			Name:        "machine_services",
			Description: "Inspect live services, listening TCP ports, and top CPU/memory processes on an authorized machine (blocked hosts enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "addr": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "machine.service_logs", tier: "L0",
		def: toolDef{
			Name:        "machine_service_logs",
			Description: "Fetch recent native service logs across OpenWrt, Linux, macOS, and Windows hosts (blocked hosts enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "service": map[string]any{"type": "string", "maxLength": 128}, "lines": map[string]any{"type": "integer", "minimum": 1, "maximum": 200}}, "required": []string{"host", "service"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "machine.service_control", tier: "L1",
		def: toolDef{
			Name:        "machine_service_control",
			Description: "Start, stop, or restart a native service across OpenWrt, Linux, macOS, and Windows hosts (critical services and blocked hosts protected).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "service": map[string]any{"type": "string", "maxLength": 128}, "action": map[string]any{"type": "string", "enum": []string{"restart", "start", "stop"}}}, "required": []string{"host", "service", "action"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "machine.os_inspect", tier: "L0",
		def: toolDef{
			Name:        "machine_os_inspect",
			Description: "Run read-only OS-native inspection (updates, wsl, uci, pmset, info) on an authorized host (blocked hosts enforced).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "kind": map[string]any{"type": "string", "enum": []string{"updates", "wsl", "uci", "pmset", "info"}}}, "required": []string{"host", "kind"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "machine.power", tier: "L2",
		def: toolDef{
			Name:        "machine_power",
			Description: "Guarded native host reboot requiring confirm=true (L2 action; blocked hosts and macOS protected).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "action": map[string]any{"type": "string", "enum": []string{"reboot"}}, "confirm": map[string]any{"type": "boolean"}}, "required": []string{"host", "action", "confirm"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "machine.memory_inspect", tier: "L0",
		def: toolDef{
			Name:        "machine_memory_inspect",
			Description: "Inspect RAM breakdown, swap, pressure level, OOM count, top memory processes, and loaded Ollama models on an authorized host.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "machine.storage_inspect", tier: "L0",
		def: toolDef{
			Name:        "machine_storage_inspect",
			Description: "Inspect filesystem mounts and zero-risk regenerable cache inventory on an authorized host.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "machine.ollama_unload", tier: "L1",
		def: toolDef{
			Name:        "machine_ollama_unload",
			Description: "Unload an active Ollama model from RAM/VRAM via ollama stop (L1 action; never removes weights).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "model": map[string]any{"type": "string", "maxLength": 128}}, "required": []string{"host", "model"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "machine.cache_clean", tier: "L1",
		def: toolDef{
			Name:        "machine_cache_clean",
			Description: "Clean one allowlisted zero-risk regenerable cache target on an authorized host (L1 action; arbitrary paths rejected).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "target": map[string]any{"type": "string", "enum": []string{"ollama_kv", "go_build", "pnpm", "npm", "brew", "docker_dangling", "journalctl"}}}, "required": []string{"host", "target"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "machine.process_kill", tier: "L2",
		def: toolDef{
			Name:        "machine_process_kill",
			Description: "Send SIGTERM to a non-critical process by PID requiring confirm=true (L2 action; critical infra processes hard-blocked).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "pid": map[string]any{"type": "integer", "minimum": 2}, "confirm": map[string]any{"type": "boolean"}}, "required": []string{"host", "pid", "confirm"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "router.overview", tier: "L0",
		def: toolDef{
			Name:        "router_overview",
			Description: "Inspect an authorized OpenWrt router's hostname, model, uptime, load, interfaces, Wi-Fi radios, DHCP leases, init.d services, and recent logs via SSH.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "router.service_restart", tier: "L1",
		def: toolDef{
			Name:        "router_service_restart",
			Description: "Restart a validated /etc/init.d/<service> daemon on an authorized OpenWrt router via SSH (L1 action).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "service": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host", "service"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "terminal.exec", tier: "L1",
		def: toolDef{
			Name:        "terminal_exec",
			Description: "Execute a single-line command (<=512 chars, 20s timeout, 32KB output cap) on an authorized host via SSH or local Spoke (L1 action).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "cmd": map[string]any{"type": "string", "maxLength": 512}, "cwd": map[string]any{"type": "string", "maxLength": 256}}, "required": []string{"host", "cmd"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "desktop.launch", tier: "L1",
		def: toolDef{
			Name:        "desktop_launch",
			Description: "Copy an optional CrossDesk ID to clipboard and launch CrossDesk.app on the local macOS desktop Spoke (L1 action).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}, "crossdeskId": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "desktop.screenshot", tier: "L0",
		def: toolDef{
			Name:        "desktop_screenshot",
			Description: "Capture a resized JPEG desktop preview (max 960px, <=220KB) over SSH or local desktop Spoke.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string", "maxLength": 64}}, "required": []string{"host"}, "additionalProperties": false},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "pipeline.run", tier: "L1",
		def: toolDef{
			Name:        "homelab_pipeline_run",
			Description: "Run parallel multi-node compile & local CI/CD pipeline across N100-scheduled Homelab Linux compile nodes (leo-03/leo-01/leo-02/flash). Auto-detects Go/Node/Rust/Python/CMake or .homelab-pipeline.json, verifies locally before optional git push, and supports async launch for long builds.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dir":         map[string]any{"type": "string", "maxLength": 256, "description": "Repository directory on the spoke host (absolute or ~/... path)."},
					"repo":        map[string]any{"type": "string", "maxLength": 64, "description": "Optional repository name override."},
					"stages":      map[string]any{"type": "string", "maxLength": 128, "description": "Optional comma-separated subset of stage names to execute."},
					"maxParallel": map[string]any{"type": "integer", "minimum": 1, "maximum": 4, "description": "Maximum concurrent remote nodes/stages (default 3)."},
					"wake":        map[string]any{"type": "boolean", "description": "Wake elastic K3s compile nodes via WOL if all nodes are asleep (default true)."},
					"sleepAfter":  map[string]any{"type": "boolean", "description": "Put elastic K3s nodes back to S5 0W sleep after pipeline finishes."},
					"push":        map[string]any{"type": "boolean", "description": "Run git push automatically ONLY if every parallel stage passes on a clean tree."},
					"dryRun":      map[string]any{"type": "boolean", "description": "Preview detected parallel stages without executing."},
					"async":       map[string]any{"type": "boolean", "description": "Detach pipeline immediately and return runId for polling via homelab_pipeline_status."},
				},
				"required":             []string{"dir"},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "pipeline.status", tier: "L0",
		def: toolDef{
			Name:        "homelab_pipeline_status",
			Description: "Inspect recent or in-flight HomeLab parallel compile & local CI/CD pipeline runs and per-node stage results.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId": map[string]any{"type": "string", "maxLength": 64, "description": "Optional specific pipeline run ID (pipe_...)."},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 30, "description": "Maximum recent runs to return when runId is omitted (default 10)."},
				},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeOps, action: "pipeline.flash", tier: "L1",
		def: toolDef{
			Name:        "homelab_flash_dispatch",
			Description: "Check readiness or dispatch prompts across Leo's 4 Omarchy domestic Flash AI workers (a1706/qwen3.8-flash, a1398/k3.2-flash, a1278/dsh, nucbox/MiniMax-M3.1-Flash), individually or concurrently (node='all') for 4-model comparison.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"op":         map[string]any{"type": "string", "enum": []string{"status", "run"}, "description": "status (probe all 4 workers) or run (dispatch prompt)."},
					"node":       map[string]any{"type": "string", "maxLength": 64, "description": "Target node: all (default), a1706, a1398, a1278, nucbox, or comma-separated list."},
					"prompt":     map[string]any{"type": "string", "maxLength": 4000, "description": "Prompt text (required when op=run)."},
					"exec":       map[string]any{"type": "boolean", "description": "Allow remote command execution on target worker (default false = read-only plan mode)."},
					"timeoutSec": map[string]any{"type": "integer", "minimum": 10, "maximum": 150, "description": "Per-node timeout in seconds (default 90)."},
				},
				"required":             []string{"op"},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": true},
		},
	},
	{
		scope: auth.ScopeRead, action: "mobile.shadowrocket_status", tier: "L0",
		def: toolDef{
			Name:        "homelab_mobile_shadowrocket_status",
			Description: "Inspect Leo's iCloud Shadowrocket split-tunnel config, iPhone Wi-Fi uploader reachability, and run live 4-part verification (jsDelivr CN rulesets, private CN2 GIA DERP, AGY pure-TCP, static compatibility audit).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"verify":    map[string]any{"type": "boolean", "description": "Run live network and static health verification checks (default false)."},
					"phoneHost": map[string]any{"type": "string", "maxLength": 136, "description": "Optional iPhone Wi-Fi uploader host or host:port (default 8080)."},
				},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true},
		},
	},
	{
		scope: auth.ScopeOps, action: "mobile.shadowrocket_action", tier: "L1",
		def: toolDef{
			Name:        "homelab_mobile_shadowrocket_action",
			Description: "Manage iPhone Shadowrocket config: 1-click Wi-Fi push (with duplicate cleanup), clean duplicate uploads, or add/remove domestic DIRECT domains.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"op":        map[string]any{"type": "string", "enum": []string{"push_wifi", "clean_wifi_dups", "add_direct_domain", "remove_direct_domain"}},
					"phoneHost": map[string]any{"type": "string", "maxLength": 136, "description": "iPhone Wi-Fi uploader host or host:port (required for Wi-Fi ops)."},
					"domain":    map[string]any{"type": "string", "maxLength": 253, "description": "Domestic domain suffix to add/remove as DIRECT (e.g. douban.com)."},
					"pushWifi":  map[string]any{"type": "boolean", "description": "Immediately push updated config over Wi-Fi after domain mutation."},
				},
				"required":             []string{"op"},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": true},
		},
	},
	{
		scope: auth.ScopeRead, action: "silicon.status", tier: "L0",
		def: toolDef{
			Name:        "homelab_silicon_status",
			Description: "Inspect cross-node silicon acceleration status across M5 Max (oMLX hot cache/TurboQuant/ANE/VideoToolbox), M4a (Dual-ASR/Aligner/MemoryBudgetedPool), NucBox (Intel N100 QSV/VAAPI), Flash multimodal index, and Waves 1-5 formal verification proofs.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"verify": map[string]any{"type": "boolean", "description": "Trigger live Intel N100 QSV hardware self-test during status check (default false)."},
				},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
	{
		scope: auth.ScopeRead, action: "silicon.media_search", tier: "L0",
		def: toolDef{
			Name:        "homelab_media_search",
			Description: "Search indexed local Homelab audio/video transcripts and keyframes by a single sentence, returning exact file paths and [startSec, endSec] timestamps.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50},
				},
				"required":             []string{"query"},
				"additionalProperties": false,
			},
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		},
	},
}

func findSpokeTool(name string) (spokeToolEntry, bool) {
	for _, st := range spokeTools {
		if st.def.Name == name {
			return st, true
		}
	}
	return spokeToolEntry{}, false
}

func (s *Server) handleSpokeToolCall(ctx context.Context, reqID json.RawMessage, st spokeToolEntry, rawArgs json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	if !tokenCanUseScope(tok, st.scope) {
		s.emitAudit(AuditEvent{
			Category: "security", Level: "warn", Summary: "MCP 运维权限不足",
			TokenID: tok.ID, Source: "mcp", Tool: st.def.Name, Result: "rejected", ErrorKind: "scope_denied",
		})
		return toolTextResult(reqID, map[string]any{"error": fmt.Sprintf("insufficient scope: %s required", st.scope)}, true, modern)
	}
	var args map[string]any
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
	}
	raw, err := s.Backend.DispatchAction(ctx, st.action, args, actor)
	if err != nil {
		if st.tier == "L1" || st.tier == "L2" {
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP 控制面动作未执行",
				TokenID: tok.ID, Source: "mcp", Tool: st.def.Name, Result: "rejected", ErrorKind: "dispatch_error",
			})
		}
		return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
	}
	if st.tier == "L1" || st.tier == "L2" {
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP 执行控制面动作 %s", st.action),
			TokenID: tok.ID, Source: "mcp", Tool: st.def.Name, Result: "ok",
		})
	}
	var parsed any
	if json.Unmarshal(raw, &parsed) == nil {
		return toolTextResult(reqID, parsed, false, modern)
	}
	return toolTextResult(reqID, map[string]any{"raw": string(raw)}, false, modern)
}
