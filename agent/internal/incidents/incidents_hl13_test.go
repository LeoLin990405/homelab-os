package incidents

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHL13ReportReturnsErrorAndRollsBackOnPersistFailure(t *testing.T) {
	dir := t.TempDir()
	// Block atomic replace of incidents.json with a directory of the same name
	if err := os.Mkdir(filepath.Join(dir, "incidents.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	bus := &IncidentBus{}
	_, _, err := bus.Report(dir, IncidentReportInput{
		Severity: "critical", Category: "net", NodeID: "n100", Title: "WAN down",
	}, time.Unix(1_800_000_000, 0))
	if err == nil {
		t.Fatalf("HL-13 violated: Report returned nil despite incidents.json persistence failure")
	}
	if len(bus.incidents) != 0 {
		t.Fatalf("HL-13 violated: failed Report retained %d unpersisted incident(s) in memory", len(bus.incidents))
	}
}
