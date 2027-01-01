package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/store"
)

func TestHL14ScannerErrorDoesNotMarkLegacyMigrationDone(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Oversized line (> 1 MiB scanner buffer) followed by valid event line
	hugeLine := `{"ts":1800000000,"kind":"join","detail":"` + strings.Repeat("x", 1024*1024+128) + `"}` + "\n"
	validLine := `{"ts":1800000001,"kind":"join","mac":"AA:BB:CC:DD:EE:FF","ip":"192.0.2.2","detail":"ok"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "client-events.ndjson"), []byte(hugeLine+validLine), 0o600); err != nil {
		t.Fatal(err)
	}

	MigrateLegacyNow(context.Background(), Host{DB: db, DataDir: dir})

	var done bool
	if ok, _ := db.GetKV(context.Background(), "migration:legacy_v2_done", &done); ok && done {
		t.Fatalf("HL-14 violated: migration marked legacy_v2_done=true despite bufio.Scanner token-too-long error")
	}
}
