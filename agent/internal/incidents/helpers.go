package incidents

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
)

type SmartInsightAction struct {
	Label  string         `json:"label"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

type SmartInsightItem struct {
	ID       string              `json:"id"`
	Severity string              `json:"severity"` // "critical" | "warn" | "info"
	Category string              `json:"category"` // "thermal" | "node" | "storage" | "k3s" | "vps" | "ops" | "knowledge"
	NodeID   string              `json:"nodeId,omitempty"`
	Title    string              `json:"title"`
	Summary  string              `json:"summary"`
	Cause    string              `json:"cause,omitempty"`
	Action   *SmartInsightAction `json:"action,omitempty"`
}

func newSchedulerID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
