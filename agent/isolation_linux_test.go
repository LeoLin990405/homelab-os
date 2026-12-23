package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// This test exercises table lifecycles only in an empty, disposable network
// namespace. It must never reload the household firewall or proxy service.
func TestNamespaceCoexistence(t *testing.T) {
	if os.Getenv("HOMELAB_QA_NETNS") != "yes" {
		t.Skip("isolated Linux test")
	}
	id, err := os.Readlink("/proc/self/ns/net")
	if err != nil || id == "" {
		t.Fatal("network namespace identification unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-ec", `
 [ -n "$(readlink /proc/self/ns/net)" ] && [ "$(readlink /proc/self/ns/net)" != "$1" ] || exit 77
 [ -z "$(nft list tables)" ] || exit 78
 nft add table inet homelab_ctl
 nft add chain inet homelab_ctl sentinel
 nft add table inet fw4
 nft add table inet nikki
 nft flush table inet fw4
 nft delete table inet nikki
 nft add table inet nikki
 nft list chain inet homelab_ctl sentinel >/dev/null
 `, "namespace", id)
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET}
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("isolated namespace: %s %v", strings.TrimSpace(string(b)), e)
	}
}
