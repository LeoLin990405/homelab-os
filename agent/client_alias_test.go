package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/store"
)

const aliasTestMAC = "02:00:00:00:01:AF"

func aliasTestAgent(t *testing.T) (*Agent, *http.ServeMux) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &Agent{
		life: agentLifecycle{
			cfg: Config{DataDir: dir},
		},
		sub: agentSubsystems{
			db: db,
		},
		clients: agentClientIdentity{
			aliases: map[string]string{},
		},
		cache: agentTelemetryCaches{
			cachedClients: []ClientTelemetry{{MAC: aliasTestMAC, Hostname: "phone"}},
			cachedPorts:   []PortTelemetry{{}},
		},
	}
	t.Cleanup((dbBridge{a}).closeSQLiteStore)
	m := http.NewServeMux()
	(devicesRoutes{a}).register(m)
	(statusRoutes{a}).register(m)
	return a, m
}

func aliasRequest(m *http.ServeMux, mac, name string) <-chan int {
	done := make(chan int, 1)
	go func() {
		r := httptest.NewRequest("POST", "/api/v1/clients/alias", strings.NewReader(fmt.Sprintf(`{"mac":%q,"alias":%q}`, mac, name)))
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		done <- w.Code
	}()
	return done
}

func expectAliasStatus(t *testing.T, done <-chan int, want int) {
	t.Helper()
	select {
	case code := <-done:
		if code != want {
			t.Fatalf("alias HTTP %d, want %d", code, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("alias request blocked with SQLite enabled")
	}
}

func checkAliasState(t *testing.T, a *Agent, want map[string]string) {
	t.Helper()
	if !a.clients.mu.TryLock() {
		t.Fatal("client identity lock still held")
	}
	live := maps.Clone(a.clients.aliases)
	a.clients.mu.Unlock()
	restarted := &Agent{life: agentLifecycle{cfg: a.life.cfg}}
	restarted.loadAliases()
	if !maps.Equal(live, want) || !maps.Equal(restarted.clients.aliases, want) {
		t.Fatalf("memory %v, disk %v, want %v", live, restarted.clients.aliases, want)
	}
	db, err := sql.Open("sqlite", filepath.Join(a.life.cfg.DataDir, store.ConfigDBFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), `SELECT mac, alias FROM devices WHERE kind = 'lan'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	aliases := map[string]string{}
	for rows.Next() {
		var mac, alias string
		if err := rows.Scan(&mac, &alias); err != nil {
			t.Fatal(err)
		}
		if alias != "" {
			aliases[mac] = alias
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(aliases, want) {
		t.Fatalf("SQLite %v, want %v", aliases, want)
	}
}

func TestClientAliasSQLiteTelemetry(t *testing.T) {
	a, m := aliasTestAgent(t)
	for _, name := range []string{"初始名称", "新名称", ""} {
		expectAliasStatus(t, aliasRequest(m, strings.ToLower(aliasTestMAC), " "+name+" "), 200)
		want := map[string]string{}
		if name != "" {
			want[aliasTestMAC] = name
		}
		checkAliasState(t, a, want)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/telemetry", nil))
		var s TelemetrySnapshot
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || len(s.Clients) != 1 || s.Clients[0].Alias != name || s.Clients[0].Hostname != "phone" {
			t.Fatalf("stale telemetry after rename to %q: %+v", name, s.Clients)
		}
	}
}

func TestClientAliasConcurrentWriters(t *testing.T) {
	a, m := aliasTestAgent(t)
	want := map[string]string{}
	var requests []<-chan int
	for i := range 8 {
		mac := fmt.Sprintf("02:00:00:00:01:%02X", i)
		want[mac] = fmt.Sprintf("phone-%d", i)
		requests = append(requests, aliasRequest(m, mac, want[mac]))
	}
	for _, done := range requests {
		expectAliasStatus(t, done, 200)
	}
	checkAliasState(t, a, want)
}

func TestClientAliasWriteFailure(t *testing.T) {
	a, m := aliasTestAgent(t)
	if err := os.Mkdir(a.aliasFile(), 0700); err != nil {
		t.Fatal(err)
	}
	expectAliasStatus(t, aliasRequest(m, aliasTestMAC, "unsaved"), 500)
	checkAliasState(t, a, map[string]string{})
}
