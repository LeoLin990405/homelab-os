package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

type globalOpts struct {
	hub        string
	jsonOut    bool
	timeoutSec int
	help       bool
}

type appContext struct {
	client *Client
	out    io.Writer
	errOut io.Writer
	json   bool
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, ""))
}

func runCLI(args []string, stdout, stderr io.Writer, envFile string) int {
	g, rest, err := extractGlobalFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if len(rest) == 0 || rest[0] == "help" {
		printUsage(stdout)
		return 0
	}
	if g.help && len(rest) == 1 && !strings.HasPrefix(rest[0], "-") {
		printUsage(stdout)
		return 0
	}
	if g.help {
		printUsage(stdout)
		return 0
	}

	subcmd := strings.ToLower(strings.TrimSpace(rest[0]))
	subArgs := rest[1:]

	// Local zero-dependency fleet/tidal policy engine requires no Hub connection.
	if subcmd == "fleet" {
		app := &appContext{
			out:    stdout,
			errOut: stderr,
			json:   g.jsonOut,
		}
		if err := app.cmdFleet(subArgs); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}

	// Allow L2 guard and usage checks before requiring live Hub config only when helpful,
	// while keeping standard commands strictly config-validated.
	cfg, err := loadConfig(g.hub, g.timeoutSec, g.jsonOut, envFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	app := &appContext{
		client: NewClient(cfg),
		out:    stdout,
		errOut: stderr,
		json:   cfg.JSONOut,
	}

	if err := dispatchCommand(ctx, app, subcmd, subArgs); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func dispatchCommand(ctx context.Context, app *appContext, subcmd string, args []string) error {
	switch subcmd {
	case "status":
		return app.cmdStatus(ctx, args)
	case "ls":
		return app.cmdLs(ctx, args)
	case "ps":
		return app.cmdPS(ctx, args)
	case "logs":
		return app.cmdLogs(ctx, args)
	case "svc":
		return app.cmdSvc(ctx, args)
	case "os":
		return app.cmdOS(ctx, args)
	case "power":
		if isEnergyAliasArgs(args) {
			return app.cmdEnergy(ctx, args)
		}
		return app.cmdPower(ctx, args)
	case "energy":
		return app.cmdEnergy(ctx, args)
	case "mode":
		return app.cmdMode(ctx, args)
	case "fleet":
		return app.cmdFleet(args)
	case "vector":
		return app.cmdVector(ctx, args)
	case "egress":
		return app.cmdEgress(ctx, args)
	case "k3s":
		return app.cmdK3s(ctx, args)
	case "nas":
		return app.cmdNAS(ctx, args)
	case "thermal":
		return app.cmdThermal(ctx, args)
	case "ai":
		return app.cmdAI(ctx, args)
	case "run":
		return app.cmdRun(ctx, args)
	case "history":
		return app.cmdHistory(ctx, args)
	case "mem":
		return app.cmdMem(ctx, args)
	case "disk":
		return app.cmdDisk(ctx, args)
	case "unload":
		return app.cmdUnload(ctx, args)
	case "clean":
		return app.cmdClean(ctx, args)
	case "kill":
		return app.cmdKill(ctx, args)
	case "triage":
		return app.cmdTriage(ctx, args)
	case "router":
		return app.cmdRouter(ctx, args)
	case "exec":
		return app.cmdExec(ctx, args)
	case "compute":
		return app.cmdCompute(ctx, args)
	case "job":
		return app.cmdJob(ctx, args)
	case "topology", "topo":
		return app.cmdTopology(ctx, args)
	case "updates":
		return app.cmdUpdates(ctx, args)
	case "upgrade":
		return app.cmdUpgrade(ctx, args)
	default:
		return fmt.Errorf("unknown subcommand %q (run 'hl --help' for usage)", subcmd)
	}
}

func extractGlobalFlags(args []string) (globalOpts, []string, error) {
	opts := globalOpts{timeoutSec: defaultTimeoutSec}
	rest := make([]string, 0, len(args))
	stopFlags := false
	rawCmdMode := false
	rawCmdHostSeen := false
	jobSeen := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if stopFlags {
			rest = append(rest, arg)
			continue
		}
		if arg == "--" {
			stopFlags = true
			rest = append(rest, arg)
			continue
		}
		// For `hl exec <host> ...` and `hl job run <host> ...`, stop intercepting global flags
		// (including `-h`) once command tokens start after <host>.
		if rawCmdMode && rawCmdHostSeen {
			if (arg == "--cwd" || arg == "--label") && i+1 < len(args) {
				rest = append(rest, arg, args[i+1])
				i++
				continue
			}
			if strings.HasPrefix(arg, "--cwd=") || strings.HasPrefix(arg, "--label=") {
				rest = append(rest, arg)
				continue
			}
			stopFlags = true
			rest = append(rest, arg)
			continue
		}
		switch {
		case arg == "-h" || arg == "--help":
			opts.help = true
		case arg == "--json":
			opts.jsonOut = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseBoolFlag(strings.TrimPrefix(arg, "--json="), "--json")
			if err != nil {
				return opts, nil, err
			}
			opts.jsonOut = v
		case arg == "--hub":
			if i+1 >= len(args) {
				return opts, nil, errors.New("flag --hub requires a value")
			}
			i++
			opts.hub = args[i]
		case strings.HasPrefix(arg, "--hub="):
			opts.hub = strings.TrimPrefix(arg, "--hub=")
		case arg == "--timeout":
			if i+1 >= len(args) {
				return opts, nil, errors.New("flag --timeout requires a value")
			}
			i++
			sec, err := parsePositiveInt(args[i], "--timeout")
			if err != nil {
				return opts, nil, err
			}
			opts.timeoutSec = sec
		case strings.HasPrefix(arg, "--timeout="):
			sec, err := parsePositiveInt(strings.TrimPrefix(arg, "--timeout="), "--timeout")
			if err != nil {
				return opts, nil, err
			}
			opts.timeoutSec = sec
		default:
			if rawCmdMode && (arg == "--cwd" || arg == "--label") && i+1 < len(args) {
				rest = append(rest, arg, args[i+1])
				i++
				continue
			}
			if !strings.HasPrefix(arg, "-") {
				switch {
				case len(rest) == 0 && strings.EqualFold(arg, "exec"):
					rawCmdMode = true
				case len(rest) == 0 && strings.EqualFold(arg, "job"):
					jobSeen = true
				case jobSeen && !rawCmdMode && strings.EqualFold(arg, "run"):
					rawCmdMode = true
				case rawCmdMode && !rawCmdHostSeen:
					rawCmdHostSeen = true
				}
			}
			rest = append(rest, arg)
		}
	}
	return opts, rest, nil
}

// parseSubFlags parses subcommand flags appearing before or after positional arguments.
// specs maps canonical flag name (without leading dashes) -> true if it expects a value.
func parseSubFlags(args []string, specs map[string]bool, aliases map[string]string) (map[string]string, []string, error) {
	vals := make(map[string]string)
	pos := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			pos = append(pos, arg)
			continue
		}

		rawName := strings.TrimLeft(arg, "-")
		name, inlineVal, hasEq := strings.Cut(rawName, "=")
		if canon, ok := aliases[name]; ok {
			name = canon
		}
		takesVal, known := specs[name]
		if !known {
			return nil, nil, fmt.Errorf("unknown flag: %s", arg)
		}
		if !takesVal {
			if hasEq {
				b, err := parseBoolFlag(inlineVal, arg)
				if err != nil {
					return nil, nil, err
				}
				if b {
					vals[name] = "true"
				} else {
					vals[name] = "false"
				}
			} else {
				vals[name] = "true"
			}
			continue
		}
		if hasEq {
			vals[name] = inlineVal
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, fmt.Errorf("flag %s requires a value", arg)
		}
		i++
		vals[name] = args[i]
	}
	return vals, pos, nil
}

func parseBoolFlag(raw, flagName string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean for %s: %q", flagName, raw)
	}
}

func parsePositiveInt(raw, flagName string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid positive integer for %s: %q", flagName, raw)
	}
	return n, nil
}

func printUsage(w io.Writer) {
	const usage = `hl - HomelabOS Unified Control-Plane CLI

Usage:
  hl [global flags] <command> [args...]

Global Flags:
  --hub <url>        Hub base URL (default: HOMELAB_HUB_URL or HOMELAB_MCP_URL minus /mcp)
  --json             Machine-readable JSON output for scripts and AI agents
  --timeout <sec>    HTTP timeout in seconds (default: 30)
  -h, --help         Show this help message

Commands:
  status                                           Fleet health score, smart insights, online Spokes, and key alerts
  ls [--group <g>] [--tag <t>] [--online] [--alerts] [--sort load|mem|disk|temp|latency|services]
                                                   Sorted fleet node table
  ps <host>                                        Host OS, services, listening TCP ports, and top 8 processes
  logs <host> <service> [-n 80]                    Fetch service logs from Linux, macOS, OpenWrt, or Windows
  svc <host> <service> <restart|start|stop>        Control a non-protected service on a host
  os <host> <updates|wsl|uci|pmset|info>           OS-native host inspection
  power <host> wake                                Send Wake-on-LAN by resolving MAC from Hub
  power <host> reboot --confirm                    Guarded L2 host reboot (requires --confirm)
  egress [--refresh]                               3-lane egress purity audit, 8 AI probes, and guardrails
  k3s <overview|pods|logs|restart|velero|longhorn> K3s cluster inspection and workload rollout control
  nas <profile> <status|storage|docker|files>      fnOS NAS status, storage/SMART, Docker, and files
  thermal <status|diagnose|policy> [host] [flags]  Hardware-direct thermal telemetry, diagnosis, and policy
  ai <spokes|audit|catalog>                        Control-plane Spoke presence, audit log, and action catalog
  run <action> [key=value ...]                     Generic ActionBus runner with bool/int auto-coercion
  history [nodeId]                                 24h fleet telemetry history snapshot
  mem <host>                                       Host RAM/Swap breakdown, top memory processes, and Ollama models
  disk <host>                                      Host mounts and zero-risk regenerable cache inventory
  unload <host> <model>                            Unload an Ollama model from RAM/VRAM (L1, never deletes weights)
  clean <host> <target>                            Clean an allowlisted regenerable cache (L1)
  kill <host> <pid> --confirm                      Guarded L2 process terminate via SIGTERM (requires --confirm)
  triage [host] [--focus memory|storage|all]       AI root-cause triage and safe remediation plan
  router <host> [restart <service>]                OpenWrt native router overview or /etc/init.d/<svc> restart
  exec <host> [--cwd <dir>] <cmd...>               Run a single-line command via terminal.exec (L1)
  compute idle [--os linux|macos|windows] [--min-mem <GB>]
                                                   Rank compute hosts by idle capacity score and active workloads
  job <ls|run|cancel> [args...]                    List, launch, or cancel managed remote compute jobs
  topology [--router <id>] [--online]              Full-home multi-router topology tree (alias: topo)
  updates [--refresh]                              Fleet package update inventory across all OS families
  upgrade <host|--all-ready> [--confirm]           Trigger safe package upgrade jobs via Hub update center
  energy [--refresh]                               Real-time rack power, energy cost, and smart plugs (alias: power)
  mode [status|low-power|full] [--confirm]         Global Homelab power mode (full work vs low-power sleep) and NAS HDD standby
  fleet <profiles|burst-plan|sleep-filter|tidal-eval> [flags]
                                                   Local formally verified fleet tuning, elastic QSV burst, and tidal gate policies
  vector <status|run> [lancedb|memfw|tunnel_reconnect] [--scope all|memory|knowledge]
                                                   Knowledge/memory vectorization workflow status and manual trigger

Config:
  Reads HOMELAB_HUB_URL (or HOMELAB_MCP_URL) and HOMELAB_API_TOKEN from
  environment variables or ~/.config/homelab-os/mcp.env.
`
	fmt.Fprint(w, usage)
}
