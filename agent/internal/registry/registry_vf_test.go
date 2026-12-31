package registry

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVF_TwoStepUpsertCannotBypassOwnershipOrDuplicateConstraints(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	hc := testHostContext(
		map[string]string{"192.0.2.50": "02:00:00:00:01:11"},
		map[string]string{"02:00:00:00:01:11": "192.0.2.50"},
		"",
	)
	now := time.Unix(1700000000, 0)
	admin := Actor{IsAdmin: true, Label: "console"}
	agentA := Actor{IsAdmin: false, TokenID: "tok_aaa", Label: "AgentA"}

	// Step 1: Admin registers (Host H, Port 8123, Proto http, Path "").
	adminSvc, _, err := store.Upsert(UpsertInput{
		ExternalKey: "ha-core",
		MAC:         "02:00:00:00:01:11",
		IP:          "192.0.2.50",
		Port:        8123,
		Proto:       "http",
		Name:        "Home Assistant",
	}, admin, hc, now)
	if err != nil {
		t.Fatalf("admin upsert: %v", err)
	}

	// Step 2: AgentA creates its own service on Port 9999.
	agentSvc, _, err := store.Upsert(UpsertInput{
		ExternalKey: "trojan-svc",
		MAC:         "02:00:00:00:01:11",
		IP:          "192.0.2.50",
		Port:        9999,
		Proto:       "http",
		Name:        "Benign",
	}, agentA, hc, now)
	if err != nil {
		t.Fatalf("agent initial upsert: %v", err)
	}

	// Counterexample from Z3 v1: AgentA updates via ExternalKey (or ID) to collide with Admin's (Host, 8123, http, "").
	if _, _, err := store.Upsert(UpsertInput{
		ExternalKey: "trojan-svc",
		MAC:         "02:00:00:00:01:11",
		IP:          "192.0.2.50",
		Port:        8123,
		Proto:       "http",
		Name:        "Shadow HA",
	}, agentA, hc, now.Add(time.Second)); !errors.Is(err, ErrOwnershipConflict) {
		t.Fatalf("expected ErrOwnershipConflict on 2-step ExternalKey hijack, got %v", err)
	}

	if _, _, err := store.Upsert(UpsertInput{
		ID:    agentSvc.ID,
		MAC:   "02:00:00:00:01:11",
		IP:    "192.0.2.50",
		Port:  8123,
		Proto: "http",
		Name:  "Shadow HA By ID",
	}, agentA, hc, now.Add(2*time.Second)); !errors.Is(err, ErrOwnershipConflict) {
		t.Fatalf("expected ErrOwnershipConflict on 2-step ID hijack, got %v", err)
	}

	// ExternalKey collision by Admin updating agentSvc by ID to steal adminSvc.ExternalKey must also be rejected!
	if _, _, err := store.Upsert(UpsertInput{
		ID:          agentSvc.ID,
		ExternalKey: adminSvc.ExternalKey,
		MAC:         "02:00:00:00:01:11",
		IP:          "192.0.2.50",
		Port:        9999,
		Proto:       "http",
		Name:        "Dup Key",
	}, admin, hc, now.Add(3*time.Second)); !errors.Is(err, ErrServiceDuplicate) {
		t.Fatalf("expected ErrServiceDuplicate on duplicate ExternalKey update, got %v", err)
	}

	// Bind moving an unassigned service with same ExternalKey onto a host that already owns that ExternalKey must fail!
	unSvc, _, err := store.Upsert(UpsertInput{
		ExternalKey: "ha-core",
		IP:          "192.0.2.88",
		Port:        8888,
		Proto:       "http",
		Name:        "Unassigned HA",
	}, admin, hc, now.Add(4*time.Second))
	if err != nil {
		t.Fatalf("unassigned upsert: %v", err)
	}
	if _, err := store.Bind(unSvc.ID, HostKindDevice, "02:00:00:00:01:11", unSvc.Revision, admin, hc, now.Add(5*time.Second)); !errors.Is(err, ErrServiceDuplicate) {
		t.Fatalf("expected ErrServiceDuplicate when Bind collides ExternalKey on target host, got %v", err)
	}
}

func TestVF_RejectsZoneIDUnicodeWhitespaceHostKindMismatchAndCorruptStore(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	hc := testHostContext(nil, nil, "")
	hc.IsLANHostIP = nil // exercise default addr.IsPrivate() branch for IPv6 ULA
	admin := Actor{IsAdmin: true, Label: "console"}
	now := time.Unix(1700000000, 0)

	// IPv6 ULA with zone ID must be rejected (otherwise breaks OpenURL).
	hcULA := testHostContext(nil, nil, "")
	hcULA.IsLANHostIP = nil // exercise default addr.IsPrivate() branch for IPv6 ULA
	if _, _, err := store.Upsert(UpsertInput{
		IP:    "fd00::1%eth0",
		Port:  8080,
		Proto: "http",
		Name:  "ZoneLeak",
	}, admin, hcULA, now); !errors.Is(err, ErrInvalidIP) {
		t.Fatalf("expected ErrInvalidIP for IPv6 zone ID, got %v", err)
	}

	// Restore RFC 5737 LAN HostContext for remaining checks.
	hc = testHostContext(nil, nil, "")

	// Unicode whitespace in Path must be rejected.
	for _, badPath := range []string{"/app\u00a0admin", "/app\u3000panel"} {
		if _, _, err := store.Upsert(UpsertInput{
			HostKind: HostKindGateway,
			Port:     8080,
			Proto:    "http",
			Path:     badPath,
			Name:     "BadPath",
		}, admin, hc, now); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("expected ErrInvalidPath for %q, got %v", badPath, err)
		}
	}

	// Explicit HostKind="device" without MAC and without IP->MAC resolution must fail (not downgrade to unassigned).
	if _, _, err := store.Upsert(UpsertInput{
		HostKind: HostKindDevice,
		IP:       "192.0.2.20",
		Port:     8080,
		Proto:    "http",
		Name:     "NoMAC",
	}, admin, hc, now); !errors.Is(err, ErrInvalidHost) {
		t.Fatalf("expected ErrInvalidHost for HostKind=device without MAC, got %v", err)
	}

	// Explicit HostKind="unassigned" WITH a MAC must fail (conflicting host spec).
	if _, _, err := store.Upsert(UpsertInput{
		HostKind: HostKindUnassigned,
		MAC:      "02:00:00:00:01:11",
		IP:       "192.0.2.20",
		Port:     8080,
		Proto:    "http",
		Name:     "ConflictSpec",
	}, admin, hc, now); !errors.Is(err, ErrInvalidHost) {
		t.Fatalf("expected ErrInvalidHost for HostKind=unassigned with MAC, got %v", err)
	}

	// Corrupt host-services.json with invalid Host.Kind or authority-hijack Path "//evil.com" must fail closed.
	corruptJSON := `{"services":[{"id":"svc_1","host":{"kind":"bogus"},"ip":"192.0.2.20","port":80,"proto":"http","name":"X","path":"//evil.com"}]}`
	if err := os.WriteFile(filepath.Join(dir, "host-services.json"), []byte(corruptJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded := NewStore(dir)
	if _, corrupt, err := reloaded.List(ListFilter{}, admin, hc); !corrupt || !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("expected ErrStoreCorrupt for invalid host/path on load, got corrupt=%v err=%v", corrupt, err)
	}
}
