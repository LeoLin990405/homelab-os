package registry

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testHostContext(ipToMac map[string]string, macToIP map[string]string, conflictIP string) HostContext {
	_, lanNet, _ := net.ParseCIDR("192.0.2.0/24")
	return HostContext{
		GatewayIP:   "192.0.2.1",
		GatewayName: "HomeLab Gateway",
		IsLANHostIP: func(ip net.IP) bool {
			v4 := ip.To4()
			return v4 != nil && lanNet.Contains(v4) && v4.String() != "192.0.2.1" && v4.String() != "192.0.2.0" && v4.String() != "192.0.2.255"
		},
		LookupMACByIP: func(ip string) (string, bool) {
			if ip == conflictIP {
				return "", true
			}
			return ipToMac[ip], false
		},
		LookupIPByMAC: func(mac string) string {
			return macToIP[mac]
		},
		LookupNameByMAC: func(mac string) string {
			if mac == "02:00:00:00:01:11" {
				return "Dev Workstation"
			}
			return ""
		},
	}
}

func TestServiceRegistryIdentityOwnershipAndDrift(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ipToMac := map[string]string{"192.0.2.50": "02:00:00:00:01:11"}
	macToIP := map[string]string{"02:00:00:00:01:11": "192.0.2.50"}
	hc := testHostContext(ipToMac, macToIP, "192.0.2.99")
	now := time.Unix(1700000000, 0)

	admin := Actor{IsAdmin: true, Label: "console"}
	agentA := Actor{IsAdmin: false, TokenID: "tok_aaa", Label: "Mac Agent", AllowedHosts: []string{"02:00:00:00:01:11"}}
	agentB := Actor{IsAdmin: false, TokenID: "tok_bbb", Label: "Other Agent"}

	// 1. Agent A registers a service by IP; backend binds to MAC and generates openUrl.
	svc, outcome, err := store.Upsert(UpsertInput{
		ExternalKey: "grafana-main",
		IP:          "192.0.2.50",
		Port:        3000,
		Proto:       "http",
		Name:        "Grafana",
		Path:        "/login",
	}, agentA, hc, now)
	if err != nil || outcome != OutcomeCreated {
		t.Fatalf("upsert failed: outcome=%q err=%v", outcome, err)
	}
	if svc.Host.Kind != HostKindDevice || svc.Host.MAC != "02:00:00:00:01:11" {
		t.Fatalf("expected device MAC binding, got %+v", svc.Host)
	}
	if svc.Source != SourceAgent || svc.OwnerTokenID != "tok_aaa" || svc.OpenURL != "http://192.0.2.50:3000/login" {
		t.Fatalf("unexpected service metadata: %+v", svc)
	}

	// 2. Identical repeat upsert is a no-op (OutcomeUnchanged, no revision bump).
	svc2, outcome2, err := store.Upsert(UpsertInput{
		ExternalKey: "grafana-main",
		IP:          "192.0.2.50",
		Port:        3000,
		Proto:       "http",
		Name:        "Grafana",
		Path:        "/login",
	}, agentA, hc, now.Add(time.Minute))
	if err != nil || outcome2 != OutcomeUnchanged || svc2.Revision != svc.Revision {
		t.Fatalf("expected idempotent no-op, got outcome=%q rev=%d err=%v", outcome2, svc2.Revision, err)
	}

	// 3. Agent B cannot overwrite Agent A's record.
	if _, _, err := store.Upsert(UpsertInput{
		IP:    "192.0.2.50",
		Port:  3000,
		Proto: "http",
		Name:  "Hijacked",
		Path:  "/login",
	}, agentB, hc, now); !errors.Is(err, ErrOwnershipConflict) {
		t.Fatalf("expected ErrOwnershipConflict, got %v", err)
	}

	// 4. Agent A cannot register on unauthorized host (gateway or another MAC).
	if _, _, err := store.Upsert(UpsertInput{
		HostKind: HostKindGateway,
		Port:     8080,
		Proto:    "http",
		Name:     "Router Panel",
	}, agentA, hc, now); !errors.Is(err, ErrHostForbidden) {
		t.Fatalf("expected ErrHostForbidden for gateway, got %v", err)
	}

	// 5. Public IP / SSRF rejected.
	if _, _, err := store.Upsert(UpsertInput{
		IP:    "198.51.100.10",
		Port:  443,
		Proto: "https",
		Name:  "External",
	}, admin, hc, now); !errors.Is(err, ErrInvalidIP) {
		t.Fatalf("expected ErrInvalidIP for public IP, got %v", err)
	}

	// 6. IP ownership conflict pauses auto-binding.
	if _, _, err := store.Upsert(UpsertInput{
		IP:    "192.0.2.99",
		Port:  8080,
		Proto: "http",
		Name:  "Conflicting Host",
	}, admin, hc, now); !errors.Is(err, ErrHostConflict) {
		t.Fatalf("expected ErrHostConflict, got %v", err)
	}

	// 7. Manual service on gateway cannot be overwritten by unrestricted Agent B.
	gwSvc, _, err := store.Upsert(UpsertInput{
		HostKind: HostKindGateway,
		Port:     8123,
		Proto:    "http",
		Name:     "Home Assistant",
	}, admin, hc, now)
	if err != nil || gwSvc.Host.Kind != HostKindGateway || gwSvc.Source != SourceManual {
		t.Fatalf("gateway upsert failed: %+v err=%v", gwSvc, err)
	}
	if _, _, err := store.Upsert(UpsertInput{
		ID:    gwSvc.ID,
		IP:    "192.0.2.1",
		Port:  8123,
		Proto: "http",
		Name:  "Overwritten",
	}, agentB, hc, now); !errors.Is(err, ErrOwnershipConflict) {
		t.Fatalf("expected ErrOwnershipConflict against manual record, got %v", err)
	}

	// 8. Unassigned IP stays unassigned on future GET even if IP later appears in table.
	unSvc, _, err := store.Upsert(UpsertInput{
		IP:    "192.0.2.77",
		Port:  9000,
		Proto: "tcp",
		Name:  "Backup Target",
	}, admin, hc, now)
	if err != nil || unSvc.Host.Kind != HostKindUnassigned {
		t.Fatalf("expected unassigned host, got %+v err=%v", unSvc, err)
	}
	ipToMac["192.0.2.77"] = "02:00:00:00:01:22"
	list, _, err := store.List(ListFilter{}, admin, hc)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.ID == unSvc.ID && item.Host.Kind != HostKindUnassigned {
			t.Fatalf("GET must not auto-claim unassigned service: %+v", item)
		}
	}

	// 9. DHCP drift follows bound MAC dynamically on GET.
	macToIP["02:00:00:00:01:11"] = "192.0.2.66"
	list, _, err = store.List(ListFilter{MAC: "02:00:00:00:01:11"}, agentA, hc)
	if err != nil || len(list) != 1 || !list[0].IPDrifted || list[0].ResolvedIP != "192.0.2.66" || list[0].OpenURL != "http://192.0.2.66:3000/login" {
		t.Fatalf("unexpected drift resolution: %+v err=%v", list, err)
	}

	// 10. Agent cannot delete; admin delete checks expectedRevision.
	if _, err := store.Delete(svc.ID, svc.Revision, agentA); !errors.Is(err, ErrAdminOnly) {
		t.Fatalf("expected ErrAdminOnly on agent delete, got %v", err)
	}
	if _, err := store.Delete(svc.ID, 999, admin); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict, got %v", err)
	}
	if _, err := store.Delete(svc.ID, svc.Revision, admin); err != nil {
		t.Fatalf("admin delete failed: %v", err)
	}

	// 11. Corrupt file fails closed.
	if err := os.WriteFile(filepath.Join(dir, "host-services.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Upsert(UpsertInput{HostKind: HostKindGateway, Port: 80, Proto: "http", Name: "X"}, admin, hc, now); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("expected ErrStoreCorrupt, got %v", err)
	}
}

func TestPerHostCapacityEnforcedOnBindAndMigrate(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	hc := testHostContext(
		map[string]string{"192.0.2.50": "02:00:00:00:01:11"},
		map[string]string{"02:00:00:00:01:11": "192.0.2.50"},
		"",
	)
	admin := Actor{IsAdmin: true, Label: "console"}
	now := time.Unix(1700000000, 0)

	// Fill target host to MaxServicesPerHost (32).
	for i := 0; i < MaxServicesPerHost; i++ {
		if _, _, err := store.Upsert(UpsertInput{
			MAC:   "02:00:00:00:01:11",
			IP:    "192.0.2.50",
			Port:  8000 + i,
			Proto: "http",
			Name:  fmt.Sprintf("Svc-%d", i),
		}, admin, hc, now); err != nil {
			t.Fatalf("fill %d failed: %v", i, err)
		}
	}
	// Create an unassigned service and a gateway service.
	unassigned, _, err := store.Upsert(UpsertInput{
		IP:    "192.0.2.88",
		Port:  9000,
		Proto: "tcp",
		Name:  "Pending",
	}, admin, hc, now)
	if err != nil {
		t.Fatal(err)
	}
	gwSvc, _, err := store.Upsert(UpsertInput{
		HostKind: HostKindGateway,
		Port:     9001,
		Proto:    "tcp",
		Name:     "GW Svc",
	}, admin, hc, now)
	if err != nil {
		t.Fatal(err)
	}

	// Bind into full host must fail with ErrHostLimitReached.
	if _, err := store.Bind(unassigned.ID, HostKindDevice, "02:00:00:00:01:11", unassigned.Revision, admin, hc, now); !errors.Is(err, ErrHostLimitReached) {
		t.Fatalf("expected ErrHostLimitReached on Bind, got %v", err)
	}
	// Migrating existing gateway service into full host via Upsert must also fail with ErrHostLimitReached.
	if _, _, err := store.Upsert(UpsertInput{
		ID:               gwSvc.ID,
		ExpectedRevision: gwSvc.Revision,
		MAC:              "02:00:00:00:01:11",
		IP:               "192.0.2.50",
		Port:             9001,
		Proto:            "tcp",
		Name:             "GW Svc",
	}, admin, hc, now); !errors.Is(err, ErrHostLimitReached) {
		t.Fatalf("expected ErrHostLimitReached on migrate Upsert, got %v", err)
	}
}

func TestMaxCapacityMaxLengthFieldsReloadSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ipToMAC := make(map[string]string, 8)
	macToIP := make(map[string]string, 8)
	for h := 0; h < 8; h++ {
		mac := fmt.Sprintf("02:00:00:00:09:%02X", h+1)
		ip := fmt.Sprintf("192.0.2.%d", 40+h)
		ipToMAC[ip] = mac
		macToIP[mac] = ip
	}
	hc := testHostContext(ipToMAC, macToIP, "")
	admin := Actor{IsAdmin: true, Label: "console"}
	now := time.Unix(1700000000, 0)

	// Build worst-case max-length fields heavily populated with JSON-escaped characters (< & >).
	maxName := strings.Repeat("<", MaxNameLen-6)
	maxNote := strings.Repeat("<", MaxNoteLen-4)
	maxPath := "/" + strings.Repeat("&", MaxPathLen-5)

	ids := make([]string, 0, MaxServicesTotal)
	for h := 0; h < 8; h++ {
		mac := fmt.Sprintf("02:00:00:00:09:%02X", h+1)
		ip := fmt.Sprintf("192.0.2.%d", 40+h)
		for p := 0; p < MaxServicesPerHost; p++ {
			extKey := fmt.Sprintf("app:%02d-%02d:%s", h, p, strings.Repeat("k", MaxExternalKeyLen-10))
			svc, outcome, err := store.Upsert(UpsertInput{
				ExternalKey: extKey,
				MAC:         mac,
				IP:          ip,
				Port:        10000 + h*100 + p,
				Proto:       "https",
				Path:        fmt.Sprintf("%s/%02d", maxPath, p),
				Name:        fmt.Sprintf("%s-%02d-%02d", maxName, h, p),
				Note:        fmt.Sprintf("%s-%02d", maxNote, p),
			}, admin, hc, now)
			if err != nil || outcome != OutcomeCreated {
				t.Fatalf("create h=%d p=%d failed: outcome=%s err=%v", h, p, outcome, err)
			}
			ids = append(ids, svc.ID)
		}
	}

	// Update all 256 records to exercise revision bump and full rewrite.
	for i, id := range ids {
		h := i / MaxServicesPerHost
		p := i % MaxServicesPerHost
		mac := fmt.Sprintf("02:00:00:00:09:%02X", h+1)
		ip := fmt.Sprintf("192.0.2.%d", 40+h)
		if _, outcome, err := store.Upsert(UpsertInput{
			ID:               id,
			ExpectedRevision: 1,
			MAC:              mac,
			IP:               ip,
			Port:             10000 + h*100 + p,
			Proto:            "https",
			Path:             fmt.Sprintf("%s/%02d", maxPath, p),
			Name:             fmt.Sprintf("%s-%02d-%02d", maxName, h, p),
			Note:             fmt.Sprintf("%s+%02d", maxNote, p),
		}, admin, hc, now.Add(time.Minute)); err != nil || outcome != OutcomeUpdated {
			t.Fatalf("update %d failed: outcome=%s err=%v", i, outcome, err)
		}
	}

	fi, err := os.Stat(filepath.Join(dir, "host-services.json"))
	if err != nil {
		t.Fatalf("stat host-services.json: %v", err)
	}
	if fi.Size() > MaxFileBytes {
		t.Fatalf("saved file size %d exceeds MaxFileBytes %d", fi.Size(), MaxFileBytes)
	}

	// Simulate restart with a brand-new Store instance and confirm clean reload.
	restarted := NewStore(dir)
	loaded, corrupt, err := restarted.List(ListFilter{}, admin, hc)
	if err != nil || corrupt || len(loaded) != MaxServicesTotal {
		t.Fatalf("restart reload failed: len=%d corrupt=%v err=%v", len(loaded), corrupt, err)
	}
}
