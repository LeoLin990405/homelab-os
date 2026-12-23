package sysx

import (
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// RecoverTask catches panics when invoked directly via defer in the goroutine
// that owns the work. Avoid logging input values.
func RecoverTask(name string) {
	if recover() != nil {
		log.Printf("worker %s stopped unexpectedly\n%.3072s", name, debug.Stack())
	}
}

// BackupCorruptFile renames a corrupt file aside to "<path>.corrupt-<unix>"
// and logs the reason. Returns the backup path, or "" if renaming failed.
func BackupCorruptFile(path, reason string) string {
	backup := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
	if rerr := os.Rename(path, backup); rerr != nil {
		log.Printf("%s corrupt (%s) and backup rename failed (%s): %v", filepath.Base(path), reason, backup, rerr)
		return ""
	}
	log.Printf("%s corrupt (%s), backed up to %s", filepath.Base(path), reason, backup)
	return backup
}

// Round1 rounds v to one decimal place.
func Round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// Round2 rounds v to two decimal places.
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// NormalizeMAC trims whitespace, validates a 6-byte MAC address, and returns
// its canonical lowercase colon-separated representation ("" if invalid).
func NormalizeMAC(mac string) string {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil || len(hw) != 6 {
		return ""
	}
	return strings.ToLower(hw.String())
}
