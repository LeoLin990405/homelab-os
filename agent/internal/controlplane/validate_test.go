package controlplane

import "testing"

func TestFormalVerificationSafeopsGuards(t *testing.T) {
	// CE-9: Critical process variants (OpenSSH child labels, parenthesized comms, fanctl, proxy core)
	for _, proc := range []string{
		"sshd: leo@pts/0",
		"sshd [priv]",
		"(sshd)",
		`C:\Windows\System32\csrss.exe`,
		`C:\Windows\sshd`,
		"/usr/local/bin/homelab-fanctl",
		"sing-box",
		"mihomo",
		"kernel_task",
		"com.leo.homelab-spoke",
	} {
		if !IsCriticalProcessName(proc) {
			t.Fatalf("expected critical process %q to be blocked", proc)
		}
	}
	if IsCriticalProcessName("python3") {
		t.Fatal("python3 should not be hard-blocked as critical OS process")
	}

	// CE-10: Homelab OS control plane & fan daemon services cannot be stopped remotely
	for _, svc := range []string{
		"homelab-spoke",
		"com.leo.homelab-spoke",
		"com.leo.homelab-fanctl",
		"hl-home",
		"homelab-agent.service",
		"sing-box",
		"firewall",
	} {
		if err := CheckServiceControlAllowed(svc, "stop"); err == nil {
			t.Fatalf("expected stopping critical service %q to be blocked", svc)
		}
		// Restarting homelab-spoke/sing-box remains allowed for recovery
		if err := CheckServiceControlAllowed(svc, "restart"); err != nil {
			t.Fatalf("expected restarting %q to remain allowed, got %v", svc, err)
		}
	}

	// CE-8: Model name validator rejects flag injection & path traversal
	for _, bad := range []string{"../../etc/passwd", "-rf", "--flag", "a/../b", ""} {
		if err := ValidateModelName(bad); err == nil {
			t.Fatalf("expected invalid model name %q to be rejected", bad)
		}
	}
	if err := ValidateModelName("qwen3.5:4b"); err != nil {
		t.Fatalf("expected valid model qwen3.5:4b accepted, got %v", err)
	}
}
