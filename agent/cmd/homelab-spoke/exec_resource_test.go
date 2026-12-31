package main

import (
	"context"
	"strings"
	"testing"

	"homelab-agent/internal/model"
)

func TestExecResourceMemoryInspectAllOS(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		switch sshTarget {
		case "mac-1":
			return []byte("MEMBYTES=34359738368\nSWAP=total = 4096.00M  used = 2560.00M  free = 1536.00M\nVM:Mach Virtual Memory Statistics: (page size of 16384 bytes)\nVM:Pages active: 900000.\nVM:Pages wired down: 300000.\nVM:Pages occupied by compressor: 400000.\nVM:File-backed pages: 200000.\n---PROCS---\n4201 4194304 12.5 ollama\n100 524288 1.5 WindowServer\n---OLLAMA---\nNAME              ID            SIZE      PROCESSOR    UNTIL\nqwen2.5:14b       abc123        9.2 GB    100% GPU     4 minutes from now\n"), nil
		case "k3s-1":
			return []byte("MemTotal=33554432\nMemAvailable=2097152\nBuffers=262144\nCached=1048576\nSReclaimable=131072\nSwapTotal=4194304\nSwapFree=1048576\nOOM=1\n---PROCS---\n9999 3145728 9.4 java /usr/bin/java -Xmx4g\n---OLLAMA---\n"), nil
		case "router-1-direct":
			return []byte("MemTotal=4194304\nMemAvailable=3145728\nBuffers=65536\nCached=131072\nSwapTotal=0\nSwapFree=0\nOOM=0\n---PROCS---\n500 65536 0 sing-box sing-box\n---OLLAMA---\n"), nil
		case "win-1":
			return []byte(`{"totalGb":32,"availGb":12,"usedGb":20,"swapTotalGb":4,"swapUsedGb":0.5,"topMemProcs":[{"pid":888,"name":"chrome","rssMb":2400,"memPct":7.5,"cmd":"chrome"}],"ollamaRaw":"NAME ID SIZE PROCESSOR UNTIL\nllama3:8b def456 4.7 GB 100% GPU Forever"}`), nil
		}
		return []byte(""), nil
	}

	cfg := spokeConfig{SpokeID: "other-spoke"}

	macRes, err := cfg.execMachineMemoryInspect(context.Background(), map[string]any{"host": "mac-1"})
	if err != nil {
		t.Fatalf("mac memory inspect failed: %v", err)
	}
	mac := macRes.(memoryInspectResult)
	if mac.TotalGB != 32 || mac.SwapUsedGB != 2.5 || len(mac.OllamaLoaded) != 1 || mac.OllamaLoaded[0].Name != "qwen2.5:14b" || mac.Pressure != "elevated" {
		t.Fatalf("unexpected mac memory result: %+v", mac)
	}

	linRes, err := cfg.execMachineMemoryInspect(context.Background(), map[string]any{"host": "k3s-1"})
	if err != nil {
		t.Fatalf("linux memory inspect failed: %v", err)
	}
	lin := linRes.(memoryInspectResult)
	if lin.OOMEvents != 1 || lin.Pressure != "high" || len(lin.TopMemProcs) != 1 || lin.TopMemProcs[0].PID != 9999 {
		t.Fatalf("unexpected linux memory result: %+v", lin)
	}

	rtRes, err := cfg.execMachineMemoryInspect(context.Background(), map[string]any{"host": "router-1"})
	if err != nil {
		t.Fatalf("openwrt memory inspect failed: %v", err)
	}
	if rtRes.(memoryInspectResult).Pressure != "normal" {
		t.Fatalf("expected normal openwrt pressure, got %+v", rtRes)
	}

	winRes, err := cfg.execMachineMemoryInspect(context.Background(), map[string]any{"host": "win-1"})
	if err != nil {
		t.Fatalf("windows memory inspect failed: %v", err)
	}
	win := winRes.(memoryInspectResult)
	if win.TotalGB != 32 || len(win.TopMemProcs) != 1 || len(win.OllamaLoaded) != 1 {
		t.Fatalf("unexpected windows memory result: %+v", win)
	}
}

func TestExecResourceStorageCacheAndOllamaGuards(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	var lastStdin string
	activeOllama := true
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		lastStdin = stdin
		if strings.Contains(stdin, "ollama ps") {
			if activeOllama {
				return []byte("NAME          ID      SIZE    PROCESSOR  UNTIL\nqwen2.5:14b   abc123  9.2 GB  100% GPU   5m\n"), nil
			}
			return []byte("NAME ID SIZE PROCESSOR UNTIL\n"), nil
		}
		if strings.Contains(stdin, "df -kP") {
			return []byte("MOUNT|/|/dev/sda1|104857600|88080384|16777216\nCACHE|go_build|Go Build Cache|/root/.cache/go-build|512.0|true|Regenerable\nJOURNAL=450M\nDOCKER|Images|1.2GB (50%)\n"), nil
		}
		return []byte("ok"), nil
	}

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// Storage inspect parses mounts + safe caches
	storRes, err := cfg.execMachineStorageInspect(context.Background(), map[string]any{"host": "k3s-1"})
	if err != nil {
		t.Fatalf("storage inspect failed: %v", err)
	}
	stor := storRes.(storageInspectResult)
	if len(stor.Mounts) != 1 || len(stor.Caches) != 3 {
		t.Fatalf("unexpected storage inspect: %+v", stor)
	}

	// Arbitrary cache target rejected
	if _, err := cfg.execMachineCacheClean(context.Background(), map[string]any{"host": "k3s-1", "target": "/etc"}); err == nil {
		t.Fatal("expected arbitrary cache path to be rejected")
	}

	// ollama_kv clean refused while model is actively loaded
	if _, err := cfg.execMachineCacheClean(context.Background(), map[string]any{"host": "k3s-1", "target": "ollama_kv"}); err == nil {
		t.Fatal("expected ollama_kv clean to be refused when model is loaded")
	}

	// ollama_unload uses ollama stop (never ollama rm)
	if _, err := cfg.execMachineOllamaUnload(context.Background(), map[string]any{"host": "k3s-1", "model": "qwen2.5:14b"}); err != nil {
		t.Fatalf("ollama unload failed: %v", err)
	}
	if !strings.Contains(lastStdin, "ollama stop 'qwen2.5:14b'") || strings.Contains(lastStdin, "ollama rm") {
		t.Fatalf("unexpected ollama unload command: %s", lastStdin)
	}

	// After unloading, ollama_kv clean succeeds and only targets ~/.ollama/cache
	activeOllama = false
	if _, err := cfg.execMachineCacheClean(context.Background(), map[string]any{"host": "k3s-1", "target": "ollama_kv"}); err != nil {
		t.Fatalf("ollama_kv clean should succeed when no model loaded: %v", err)
	}
	if !strings.Contains(lastStdin, ".ollama/cache") || strings.Contains(lastStdin, ".ollama/models") {
		t.Fatalf("unexpected ollama_kv clean script: %s", lastStdin)
	}
}

func TestExecResourceProcessKillGuards(t *testing.T) {
	spokePolicy.resetForTest(testFixturePolicy())
	t.Cleanup(func() { spokePolicy.resetForTest(model.SpokePolicy{}) })
	origSSH := nativeSSHRunner
	defer func() { nativeSSHRunner = origSSH }()

	cfg := spokeConfig{SpokeID: "other-spoke"}

	// Reject missing confirm, pid<=1, blocked host
	for _, args := range []map[string]any{
		{"host": "k3s-1", "pid": 1234},
		{"host": "k3s-1", "pid": 1234, "confirm": false},
		{"host": "k3s-1", "pid": 1, "confirm": true},
		{"host": "isolated-host", "pid": 1234, "confirm": true},
	} {
		if _, err := cfg.execMachineProcessKill(context.Background(), args); err == nil {
			t.Fatalf("expected process_kill(%v) rejected", args)
		}
	}

	// Hard-block critical processes before sending kill
	for _, proc := range []string{"sshd", "tailscaled", "WindowServer", "homelab-spoke", "k3s", "csrss.exe", "systemd-journald"} {
		killed := false
		nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
			if strings.Contains(stdin, "kill -TERM") || strings.Contains(remoteCmd, "Stop-Process") {
				killed = true
			}
			return []byte(proc + "\n"), nil
		}
		if _, err := cfg.execMachineProcessKill(context.Background(), map[string]any{"host": "k3s-1", "pid": 4242, "confirm": true}); err == nil {
			t.Fatalf("expected critical process %q to be blocked", proc)
		}
		if killed {
			t.Fatalf("kill should never execute for critical process %q", proc)
		}
	}

	// Non-critical process receives SIGTERM
	var sentKill bool
	nativeSSHRunner = func(_ context.Context, sshTarget, remoteCmd, stdin string) ([]byte, error) {
		if strings.Contains(stdin, "ps -p 5555") {
			return []byte("python3\n"), nil
		}
		if strings.Contains(stdin, "kill -TERM 5555") {
			sentKill = true
		}
		return []byte(""), nil
	}
	res, err := cfg.execMachineProcessKill(context.Background(), map[string]any{"host": "k3s-1", "pid": 5555, "confirm": true})
	if err != nil || !sentKill || res.(map[string]any)["signal"] != "SIGTERM" {
		t.Fatalf("expected clean SIGTERM for python3: err=%v sent=%v res=%+v", err, sentKill, res)
	}
}

func TestParseMacOSMemoryActivityMonitorAndTopMem(t *testing.T) {
	raw := strings.Join([]string{
		"MEMBYTES=137438953472", // 128 GB
		"SWAP=total = 2048.00M  used = 512.00M  free = 1536.00M",
		"VM:Mach Virtual Memory Statistics: (page size of 16384 bytes)",
		"VM:Pages active: 2800000.",
		"VM:Anonymous pages: 2432371.",
		"VM:Pages purgeable: 26886.",
		"VM:Pages wired down: 3594401.",
		"VM:Pages occupied by compressor: 633131.",
		"VM:File-backed pages: 1664196.",
		"---TOPMEM---",
		"Processes: 900 total, 3 running",
		"PID    MEM   COMMAND",
		"4627   51G   python3.12",
		"38158  5819M+ python3.14",
		"1839   5309M- com.apple.Virtua",
		"97247  2383M llama-omni-serve",
		"43878  587M  Microsoft PowerP",
		"---PSARGS---",
		"4627 omlx-server",
		"38158 /Users/test/.cache/uv/python /Users/test/.blurt/skill/scripts/transcribe.py serve --preload",
		"1839 /System/Library/Frameworks/Virtualization.framework/Versions/A/XPCServices/com.apple.Virtualization.VirtualMachine.xpc/Contents/MacOS/com.apple.Virtualization.VirtualMachine",
		"97247 /opt/models/llama-omni-server -m MiniCPM-o-5_5-Q4_K_M.gguf --port 19095",
		"43878 /Applications/Microsoft PowerPoint.app/Contents/MacOS/Microsoft PowerPoint",
		"---PROCS---",
		"999 1024 0.1 fallback",
		"---OLLAMA---",
	}, "\n")

	res := parseMacOSMemoryRaw("m5", raw)
	if res.TotalGB != 128 {
		t.Fatalf("expected 128 GB total, got %.2f", res.TotalGB)
	}
	// Disjoint Activity Monitor sum: Used + Cache must NOT overflow TotalGB
	if res.UsedGB+res.CacheGB > res.TotalGB+0.5 {
		t.Fatalf("double-counted memory: used=%.2f cache=%.2f total=%.2f", res.UsedGB, res.CacheGB, res.TotalGB)
	}
	if res.WiredGB < 54 || res.WiredGB > 56 || res.CacheGB < 25 || res.CacheGB > 27 {
		t.Fatalf("unexpected wired/cache breakdown: %+v", res)
	}
	if len(res.TopMemProcs) != 5 {
		t.Fatalf("expected 5 top mem procs, got %d: %+v", len(res.TopMemProcs), res.TopMemProcs)
	}
	if res.TopMemProcs[0].Name != "omlx-server" || res.TopMemProcs[0].RSSMB != 52224 {
		t.Fatalf("expected 51G omlx-server first, got %+v", res.TopMemProcs[0])
	}
	if !strings.Contains(res.TopMemProcs[1].Cmd, "transcribe.py") || res.TopMemProcs[1].RSSMB != 5819 {
		t.Fatalf("expected full blurt transcribe cmd for pid 38158, got %+v", res.TopMemProcs[1])
	}
	if res.TopMemProcs[2].Name != "com.apple.Virtualization.VirtualMachine" {
		t.Fatalf("expected untruncated VirtualMachine name, got %+v", res.TopMemProcs[2])
	}
	if res.TopMemProcs[4].Name != "Microsoft PowerPoint" {
		t.Fatalf("expected untruncated app name with spaces, got %+v", res.TopMemProcs[4])
	}
}
