package main

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

type diskIOSample struct {
	readBytes  uint64
	writeBytes uint64
	at         time.Time
}

type diskIORateTracker struct {
	mu      sync.Mutex
	samples map[string]diskIOSample
}

var globalDiskIOTracker = &diskIORateTracker{
	samples: make(map[string]diskIOSample),
}

// record stores cumulative byte counters and computes instantaneous MB/s
// from the previous sample (pure in-memory delta, zero extra disk access).
func (t *diskIORateTracker) record(host, dev string, readBytes, writeBytes uint64) (readMBs, writeMBs float64, ok bool) {
	key := strings.ToLower(strings.TrimSpace(host)) + ":" + strings.ToLower(strings.TrimSpace(dev))
	now := time.Now()
	t.mu.Lock()
	prev, exists := t.samples[key]
	t.samples[key] = diskIOSample{readBytes: readBytes, writeBytes: writeBytes, at: now}
	t.mu.Unlock()
	if !exists {
		return 0, 0, false
	}
	dt := now.Sub(prev.at).Seconds()
	if dt < 1.0 || dt > 900.0 {
		return 0, 0, false
	}
	var dr, dw uint64
	if readBytes >= prev.readBytes {
		dr = readBytes - prev.readBytes
	}
	if writeBytes >= prev.writeBytes {
		dw = writeBytes - prev.writeBytes
	}
	mb := 1024.0 * 1024.0
	r := math.Round((float64(dr)/dt/mb)*1000) / 1000
	w := math.Round((float64(dw)/dt/mb)*1000) / 1000
	return r, w, true
}

var (
	reBytesRead  = regexp.MustCompile(`"Bytes \(Read\)"=(\d+)`)
	reBytesWrite = regexp.MustCompile(`"Bytes \(Write\)"=(\d+)`)
	darwinModelMu sync.Mutex
	darwinModelCache string
)

func detectLocalDarwinSSDModel(ctx context.Context) string {
	darwinModelMu.Lock()
	cached := darwinModelCache
	darwinModelMu.Unlock()
	if cached != "" {
		return cached
	}
	name := "Apple NVMe SSD"
	if out, err := runCmd(ctx, "diskutil", "info", "disk0"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "Device / Media Name:") {
				if _, val, ok := strings.Cut(line, ":"); ok {
					if trimmed := strings.TrimSpace(val); trimmed != "" {
						name = trimmed
					}
				}
				break
			}
		}
	}
	darwinModelMu.Lock()
	darwinModelCache = name
	darwinModelMu.Unlock()
	return name
}

func collectLocalDarwinDiskIO(ctx context.Context) (readBytes, writeBytes uint64, ok bool) {
	out, err := runCmd(ctx, "ioreg", "-rc", "IOBlockStorageDriver")
	if err != nil {
		return 0, 0, false
	}
	var totalR, totalW uint64
	found := false
	for _, m := range reBytesRead.FindAllStringSubmatch(string(out), -1) {
		if v, err := strconv.ParseUint(m[1], 10, 64); err == nil {
			totalR += v
			found = true
		}
	}
	for _, m := range reBytesWrite.FindAllStringSubmatch(string(out), -1) {
		if v, err := strconv.ParseUint(m[1], 10, 64); err == nil {
			totalW += v
			found = true
		}
	}
	return totalR, totalW, found
}

func collectLocalDarwinNVMeDisks(ctx context.Context, hostID string, totalGB, usedGB float64) []model.SpokeHostDisk {
	if totalGB <= 0 {
		return nil
	}
	disk := model.SpokeHostDisk{
		Name:       "disk0",
		Model:      detectLocalDarwinSSDModel(ctx),
		Kind:       "nvme",
		SizeGB:     ptrF(round1(totalGB)),
		UsedGB:     ptrF(round1(usedGB)),
		PowerState: "nvme",
	}
	if rB, wB, ok := collectLocalDarwinDiskIO(ctx); ok {
		if rMB, wMB, hasRate := globalDiskIOTracker.record(hostID, "disk0", rB, wB); hasRate {
			disk.ReadMBs = ptrF(rMB)
			disk.WriteMBs = ptrF(wMB)
		}
	}
	return []model.SpokeHostDisk{disk}
}
