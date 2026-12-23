package guardian

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func saveProbeGlobals(t *testing.T) {
	t.Helper()
	origInit := guardianInitScriptPath
	origFallback := guardianFallbackDir
	origNow := guardianNowFn
	origCooldown := degradeCooldown

	degradeNoticeMu.Lock()
	degradeLastKey = ""
	degradeLastAt = time.Time{}
	degradeNoticeMu.Unlock()

	t.Cleanup(func() {
		guardianInitScriptPath = origInit
		guardianFallbackDir = origFallback
		guardianNowFn = origNow
		degradeCooldown = origCooldown
		degradeNoticeMu.Lock()
		degradeLastKey = ""
		degradeLastAt = time.Time{}
		degradeNoticeMu.Unlock()
	})
}

func TestResolveGuardianDataDir(t *testing.T) {
	tmp := t.TempDir()
	missingPath := filepath.Join(tmp, "missing")

	initWithData := filepath.Join(tmp, "init-with-data")
	if err := os.WriteFile(initWithData, []byte("procd_set_param command /usr/local/bin/homelab-agent -data /srv/lab/agent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	initNoData := filepath.Join(tmp, "init-no-data")
	if err := os.WriteFile(initNoData, []byte("procd_set_param command /usr/local/bin/homelab-agent -addr :9090\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	fallbackWithSite := filepath.Join(tmp, "fallback-present")
	if err := os.MkdirAll(fallbackWithSite, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fallbackWithSite, "site.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fallbackEmpty := filepath.Join(tmp, "fallback-empty")
	if err := os.MkdirAll(fallbackEmpty, 0o700); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		envDir      string
		initScript  string
		fallbackDir string
		want        string
	}{
		{
			name:        "HOMELAB_DATA_DIR takes highest priority",
			envDir:      "/srv/env/agent",
			initScript:  initWithData,
			fallbackDir: fallbackWithSite,
			want:        "/srv/env/agent",
		},
		{
			name:        "init script -data used when env unset",
			envDir:      "",
			initScript:  initWithData,
			fallbackDir: fallbackWithSite,
			want:        "/srv/lab/agent",
		},
		{
			name:        "fallback directory used when init script omits -data and site.json exists",
			envDir:      "",
			initScript:  initNoData,
			fallbackDir: fallbackWithSite,
			want:        fallbackWithSite,
		},
		{
			name:        "returns empty when env init and fallback site.json all absent",
			envDir:      "",
			initScript:  missingPath,
			fallbackDir: fallbackEmpty,
			want:        "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			saveProbeGlobals(t)
			t.Setenv("HOMELAB_DATA_DIR", tc.envDir)
			guardianInitScriptPath = tc.initScript
			guardianFallbackDir = tc.fallbackDir
			if got := resolveGuardianDataDir(); got != tc.want {
				t.Fatalf("resolveGuardianDataDir() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDefaultTargetsAndLoopbackDegradation(t *testing.T) {
	fixedNow := time.Date(2026, 12, 21, 15, 4, 5, 0, guardianCSTZone)

	t.Run("full site.json returns configured targets without warning or audit", func(t *testing.T) {
		saveProbeGlobals(t)
		guardianNowFn = func() time.Time { return fixedNow }

		dir := t.TempDir()
		raw := `{
			"probeTargets": {
				"localUrl": "https://192.0.2.1:443",
				"extraTcp": ["192.0.2.2:8080"],
				"externalHost": "health.example",
				"localDns": "127.0.0.1:5353"
			}
		}`
		if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}

		var logBuf bytes.Buffer
		origOut := log.Writer()
		log.SetOutput(&logBuf)
		defer log.SetOutput(origOut)

		pt := defaultTargets(dir)
		wantTCP := []string{"192.0.2.1:443", "192.0.2.2:8080"}
		if !reflect.DeepEqual(pt.TCPTargets(), wantTCP) || pt.ExternalHost != "health.example" || pt.LocalDNS != "127.0.0.1:5353" {
			t.Fatalf("unexpected targets: %+v (tcp=%v)", pt, pt.TCPTargets())
		}
		if strings.Contains(logBuf.String(), "degraded to loopback-only") {
			t.Fatalf("unexpected degradation warning: %s", logBuf.String())
		}
		if entries, _ := filepath.Glob(filepath.Join(dir, "audit", "*.jsonl")); len(entries) != 0 {
			t.Fatalf("expected no degradation audit files, got %v", entries)
		}
	})

	degradeCases := []struct {
		name           string
		setup          func(t *testing.T) string
		wantReasonPart string
		expectAudit    bool
	}{
		{
			name: "missing site.json emits loud WARN and writes structured audit",
			setup: func(t *testing.T) string {
				return t.TempDir()
			},
			wantReasonPart: "site.json missing",
			expectAudit:    true,
		},
		{
			name: "empty site.json without probe targets emits loud WARN and audit",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(`{"hostName":"Lab-Router"}`), 0o600); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			wantReasonPart: "no external/LAN probe targets",
			expectAudit:    true,
		},
		{
			name: "corrupt site.json emits loud WARN and audit",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(`{bad-json`), 0o600); err != nil {
					t.Fatal(err)
				}
				return dir
			},
			wantReasonPart: "site.json corrupt",
			expectAudit:    true,
		},
		{
			name: "empty dataDir emits loud WARN and skips audit write safely",
			setup: func(t *testing.T) string {
				return ""
			},
			wantReasonPart: "dataDir unresolved",
			expectAudit:    false,
		},
	}

	for _, tc := range degradeCases {
		t.Run(tc.name, func(t *testing.T) {
			saveProbeGlobals(t)
			guardianNowFn = func() time.Time { return fixedNow }
			dir := tc.setup(t)

			var logBuf bytes.Buffer
			origOut := log.Writer()
			log.SetOutput(&logBuf)
			defer log.SetOutput(origOut)

			pt := defaultTargets(dir)
			if !reflect.DeepEqual(pt.TCPTargets(), []string{loopbackFallbackTarget}) {
				t.Fatalf("TCPTargets() = %v, want [%s]", pt.TCPTargets(), loopbackFallbackTarget)
			}
			logged := logBuf.String()
			if !strings.Contains(logged, "WARN: guardian site.json missing or has no external/LAN probe targets; degraded to loopback-only probe") {
				t.Fatalf("missing loud WARN log, got: %q", logged)
			}
			if !strings.Contains(logged, tc.wantReasonPart) {
				t.Fatalf("WARN log %q missing reason %q", logged, tc.wantReasonPart)
			}

			if !tc.expectAudit {
				return
			}
			auditPath := filepath.Join(dir, "audit", "audit-2026-12-21.jsonl")
			raw, err := os.ReadFile(auditPath)
			if err != nil {
				t.Fatalf("expected structured audit file at %s: %v", auditPath, err)
			}
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) != 1 {
				t.Fatalf("expected 1 audit record, got %d: %q", len(lines), string(raw))
			}
			var ev guardianAuditEvent
			if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
				t.Fatalf("invalid audit JSON: %v", err)
			}
			if ev.Category != "guardian" || ev.Level != "warn" || ev.Ts != fixedNow.UnixMilli() {
				t.Fatalf("unexpected audit event header: %+v", ev)
			}
			if ev.Fields["target"] != loopbackFallbackTarget || !strings.Contains(ev.Fields["reason"], tc.wantReasonPart) {
				t.Fatalf("unexpected audit event fields: %+v", ev.Fields)
			}

			// Second immediate call within cooldown should not spam duplicate audit records.
			_ = defaultTargets(dir)
			rawAfter, err := os.ReadFile(auditPath)
			if err != nil {
				t.Fatalf("re-read audit: %v", err)
			}
			if len(strings.Split(strings.TrimSpace(string(rawAfter)), "\n")) != 1 {
				t.Fatalf("expected cooldown to suppress duplicate audit append, got: %q", string(rawAfter))
			}
		})
	}
}

func TestAppendGuardianAuditNoteResilience(t *testing.T) {
	saveProbeGlobals(t)
	tmp := t.TempDir()

	// Non-existent dataDir must not create directories on disk.
	nonExistent := filepath.Join(tmp, "unmounted-volume")
	appendGuardianAuditNote(nonExistent, "site.json missing")
	if _, err := os.Stat(nonExistent); !os.IsNotExist(err) {
		t.Fatalf("must not create missing dataDir %s", nonExistent)
	}

	// Regular file blocking audit subdir must fail silently without panic.
	blockedDir := filepath.Join(tmp, "blocked")
	if err := os.MkdirAll(blockedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blockedDir, "audit"), []byte("not-a-dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	appendGuardianAuditNote(blockedDir, "site.json missing")
}

func TestDefaultProbeDepsDNSAndDefaultLocalDNS(t *testing.T) {
	// Start a local UDP socket that immediately returns a minimal malformed/closed response
	// or stays closed so defaultProbeDeps().lookupHost executes its custom Dial path cleanly.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dnsAddr := pc.LocalAddr().String()
	_ = pc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	deps := defaultProbeDeps()
	if ips, err := deps.lookupHost(ctx, dnsAddr, "probe.example."); err == nil && len(ips) > 0 {
		t.Fatalf("expected closed UDP port lookup failure, got %v", ips)
	}

	// Empty LocalDNS defaults to 127.0.0.1:53 inside checkWithDeps.
	var seenDNS string
	ok := checkWithDeps(ctx, config.ProbeTargets{
		LocalURL:     "http://192.0.2.1:80",
		ExternalHost: "probe.example",
	}, probeDeps{
		dialTCP: func(context.Context, string) error { return nil },
		lookupHost: func(_ context.Context, dnsAddr, host string) ([]string, error) {
			seenDNS = dnsAddr
			if host != "probe.example." {
				t.Fatalf("unexpected fqdn %q", host)
			}
			return []string{"192.0.2.5"}, nil
		},
	})
	if !ok || seenDNS != "127.0.0.1:53" {
		t.Fatalf("checkWithDeps default LocalDNS failed: ok=%v dns=%q", ok, seenDNS)
	}
}
