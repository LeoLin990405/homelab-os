package dnsrewrite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"homelab-agent/internal/sysx"
)

// RouterExecutor applies DNS rewrites to the host router's running dnsmasq instance.
type RouterExecutor struct{}

// WriteHosts writes or removes the extra dnsmasq hosts file atomically.
func (RouterExecutor) WriteHosts(path string, data []byte) error {
	if len(data) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return sysx.Replace(path, data, 0o644, false)
}

// DnsmasqPIDs locates host-visible dnsmasq process IDs.
func DnsmasqPIDs() []int {
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	var pids []int
	for _, dir := range dirs {
		comm, err := os.ReadFile(dir + "/comm")
		if err != nil || strings.TrimSpace(string(comm)) != "dnsmasq" {
			continue
		}
		cmd, _ := os.ReadFile(dir + "/cmdline")
		if !bytes.Contains(cmd, []byte("/var/etc/dnsmasq.conf.")) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(dir)); err == nil && pid > 1 {
			pids = append(pids, pid)
		}
	}
	return pids
}

// Reload sends SIGHUP to every running dnsmasq instance.
func (RouterExecutor) Reload() error {
	pids := DnsmasqPIDs()
	if len(pids) == 0 {
		return errors.New("未找到运行中的 dnsmasq")
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, syscall.SIGHUP); err != nil {
			return err
		}
	}
	return nil
}

// Verify queries local dnsmasq to confirm every Check passes.
func (RouterExecutor) Verify(ctx context.Context, checks []Check) error {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, "127.0.0.1:53")
	}}
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if len(DnsmasqPIDs()) == 0 {
			return errors.New("dnsmasq 未运行")
		}
		last = nil
		for _, check := range checks {
			c, cancel := context.WithTimeout(ctx, time.Second)
			got, err := r.LookupNetIP(c, check.Network, check.Domain+".")
			cancel()
			if AnswerOK(check, got, err) {
				continue
			}
			if err != nil {
				last = fmt.Errorf("%s 解析无法确认: %w", check.Domain, err)
			} else if check.Want == "" {
				last = fmt.Errorf("%s 的旧解析仍在生效", check.Domain)
			} else {
				last = fmt.Errorf("%s 未生效", check.Domain)
			}
		}
		if last == nil {
			return nil
		}
	}
	return last
}

// Reserved reads domains already answered by dnsmasq address= directives.
func (RouterExecutor) Reserved() []string {
	files, _ := filepath.Glob("/var/etc/dnsmasq.conf.*")
	var names []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || len(b) > 1<<20 {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "address=/"); ok {
				parts := strings.Split(rest, "/")
				names = append(names, parts[:len(parts)-1]...)
			}
		}
	}
	return names
}

// DnsmasqFiltersAAAA reports whether dnsmasq config includes filter-AAAA.
func DnsmasqFiltersAAAA() (known, filtered bool) {
	files, _ := filepath.Glob("/var/etc/dnsmasq.conf.*")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && len(b) <= 1<<20 {
			known = true
			for _, line := range strings.Split(string(b), "\n") {
				filtered = filtered || strings.TrimSpace(line) == "filter-AAAA"
			}
		}
	}
	return
}
