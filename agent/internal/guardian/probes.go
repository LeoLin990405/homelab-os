package guardian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

const (
	fallbackGuardianDataDir = "/var/lib/homelab-agent"
	loopbackFallbackTarget  = "127.0.0.1:9090"
)

var (
	guardianInitScriptPath = "/etc/init.d/homelab-agent"
	guardianFallbackDir    = fallbackGuardianDataDir
	guardianCSTZone        = time.FixedZone("CST", 8*3600)
	guardianNowFn          = time.Now

	degradeNoticeMu sync.Mutex
	degradeLastKey  string
	degradeLastAt   time.Time
	degradeCooldown = 5 * time.Minute
)

type guardianAuditEvent struct {
	ID       string            `json:"id"`
	Ts       int64             `json:"ts"`
	Category string            `json:"category"`
	Level    string            `json:"level"`
	Summary  string            `json:"summary"`
	Fields   map[string]string `json:"fields,omitempty"`
}

type probeDeps struct {
	dialTCP    func(ctx context.Context, target string) error
	lookupHost func(ctx context.Context, dnsAddr, host string) ([]string, error)
}

func defaultProbeDeps() probeDeps {
	d := net.Dialer{Timeout: 900 * time.Millisecond}
	return probeDeps{
		dialTCP: func(ctx context.Context, target string) error {
			c, err := d.DialContext(ctx, "tcp", target)
			if err != nil {
				return err
			}
			_ = c.Close()
			return nil
		},
		lookupHost: func(ctx context.Context, dnsAddr, host string) ([]string, error) {
			r := net.Resolver{
				PreferGo: true,
				Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return d.DialContext(ctx, network, dnsAddr)
				},
			}
			return r.LookupHost(ctx, host)
		},
	}
}

func resolveGuardianDataDir() string {
	if dataDir := strings.TrimSpace(os.Getenv("HOMELAB_DATA_DIR")); dataDir != "" {
		return dataDir
	}
	if initDir := sysx.InitScriptDataDir(guardianInitScriptPath); initDir != "" {
		return initDir
	}
	if _, err := os.Stat(filepath.Join(guardianFallbackDir, "site.json")); err == nil {
		return guardianFallbackDir
	}
	return ""
}

func degradationReason(dataDir string, site *config.SiteConfig) string {
	if strings.TrimSpace(dataDir) == "" {
		return "site.json dataDir unresolved"
	}
	if site != nil && site.IsCorrupt() {
		return "site.json corrupt: " + site.CorruptReason
	}
	if _, err := os.Stat(filepath.Join(dataDir, "site.json")); errors.Is(err, os.ErrNotExist) {
		return "site.json missing"
	}
	return "site.json has no external/LAN probe targets"
}

func appendGuardianAuditNote(dataDir, reason string) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return
	}
	fi, err := os.Stat(dataDir)
	if err != nil || !fi.IsDir() {
		return
	}
	auditDir := filepath.Join(dataDir, "audit")
	if err := os.MkdirAll(auditDir, 0o700); err != nil {
		return
	}
	now := guardianNowFn()
	ev := guardianAuditEvent{
		ID:       fmt.Sprintf("gd-%d", now.UnixNano()),
		Ts:       now.UnixMilli(),
		Category: "guardian",
		Level:    "warn",
		Summary:  fmt.Sprintf("guardian degraded to loopback-only probe (%s)", loopbackFallbackTarget),
		Fields: map[string]string{
			"reason":  reason,
			"target":  loopbackFallbackTarget,
			"dataDir": dataDir,
		},
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return
	}
	line = append(line, '\n')
	day := now.In(guardianCSTZone).Format("2006-01-02")
	path := filepath.Join(auditDir, "audit-"+day+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if st, statErr := f.Stat(); statErr != nil || !st.Mode().IsRegular() {
		return
	}
	_, _ = f.Write(line)
}

func reportLoopbackDegradation(dataDir, reason string) {
	now := guardianNowFn()
	key := dataDir + "|" + reason
	degradeNoticeMu.Lock()
	if degradeLastKey == key && !degradeLastAt.IsZero() && now.Sub(degradeLastAt) < degradeCooldown {
		degradeNoticeMu.Unlock()
		return
	}
	degradeLastKey = key
	degradeLastAt = now
	degradeNoticeMu.Unlock()

	log.Printf("WARN: guardian site.json missing or has no external/LAN probe targets; degraded to loopback-only probe (%s; target=%s, dataDir=%s)", reason, loopbackFallbackTarget, dataDir)
	appendGuardianAuditNote(dataDir, reason)
}

func defaultTargets(dataDir string) config.ProbeTargets {
	site := config.Load(dataDir)
	resolvedDir := strings.TrimSpace(dataDir)
	if resolvedDir == "" {
		if rd := site.RouterDataDirPath(); rd != "" {
			resolvedDir = rd
			site = config.Load(rd)
		} else if pm := site.PrimaryStorageMount(); pm != "" {
			resolvedDir = filepath.Join(pm, "apps", "hl-home")
			site = config.Load(resolvedDir)
		}
	}
	pt := site.ProbeTargets
	if len(pt.TCPTargets()) == 0 && strings.TrimSpace(pt.ExternalHost) == "" {
		reason := degradationReason(resolvedDir, site)
		reportLoopbackDegradation(resolvedDir, reason)
		pt.ExtraTCP = []string{loopbackFallbackTarget}
	}
	return pt
}

func loadProbeTargets() config.ProbeTargets {
	return defaultTargets(resolveGuardianDataDir())
}

// CheckWithTargets probes the configured TCP targets and optional external hostname
// through the local DNS resolver.
func CheckWithTargets(ctx context.Context, pt config.ProbeTargets) bool {
	return checkWithDeps(ctx, pt, defaultProbeDeps())
}

func checkWithDeps(ctx context.Context, pt config.ProbeTargets, deps probeDeps) bool {
	targets := pt.TCPTargets()
	if len(targets) == 0 {
		targets = []string{loopbackFallbackTarget}
	}
	for _, target := range targets {
		if err := deps.dialTCP(ctx, target); err != nil {
			return false
		}
	}
	host := strings.TrimSpace(pt.ExternalHost)
	if host == "" {
		return true
	}
	dnsAddr := strings.TrimSpace(pt.LocalDNS)
	if dnsAddr == "" {
		dnsAddr = "127.0.0.1:53"
	}
	fqdn := strings.TrimSuffix(host, ".") + "."
	ips, err := deps.lookupHost(ctx, dnsAddr, fqdn)
	return err == nil && len(ips) > 0
}

// Check opens independent connections to verify gateway health without relying
// on the requesting browser's cached HTTP/2 session.
func Check() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2200*time.Millisecond)
	defer cancel()
	return CheckWithTargets(ctx, loadProbeTargets())
}
