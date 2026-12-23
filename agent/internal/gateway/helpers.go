package gateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

var cstZone = time.FixedZone("CST", 8*3600)

// ClientMaps holds mutex-guarded references to the host agent's identity lookup maps.
type ClientMaps struct {
	Mu        *sync.Mutex
	Aliases   *map[string]string
	IPToName  *map[string]string
	IPToMAC   *map[string]string
	MACToIPv4 *map[string]string
	Clients   *[]model.ClientTelemetry
}

// MapSlice converts a slice of A into a slice of B using fn.
func MapSlice[A, B any](in []A, fn func(A) B) []B {
	if len(in) == 0 {
		return nil
	}
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = fn(v)
	}
	return out
}

// Ptr safely projects a non-nil pointer p via fn, returning nil when p is nil.
func Ptr[T, U any](p *T, fn func(*T) *U) *U {
	if p == nil {
		return nil
	}
	return fn(p)
}

// SlicePtr safely projects a non-nil pointer p to a slice via fn.
func SlicePtr[T, U any](p *T, fn func(*T) []U) []U {
	if p == nil {
		return nil
	}
	return fn(p)
}

// ErrOnly drops a leading result value and returns err.
func ErrOnly[T any](_ T, err error) error { return err }

// FindControl locates a device's control mode and emergency remaining seconds.
func FindControl[T any](items []T, match func(T) (string, int64, bool)) (string, int64) {
	for _, item := range items {
		if mode, sec, ok := match(item); ok {
			return mode, sec
		}
	}
	return "", 0
}

// InventorySection holds one parsed `uci -X show` section.
type InventorySection struct {
	ID, Kind string
	Options  map[string]string
}

// RadioSample holds the minimal Wi-Fi radio counters rolled into HealthHistory.
type RadioSample struct {
	Ts          int64
	Clients5g   int
	Clients24g  int
	AvgSnr5g    int
	AvgSnr24g   int
	WeakClients int
}

// ReadFixedFile reads a regular file (never following symlinks) bounded to limit bytes.
func ReadFixedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	return b, nil
}

// CmdOutputTimeout runs a process-group-managed command with timeout d.
func CmdOutputTimeout(d time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return sysx.Command(ctx, name, args...).Output()
}

// IsSubpath reports whether target equals base or lies strictly underneath base.
func IsSubpath(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

type cappedBuffer struct {
	buf      bytes.Buffer
	max      int
	overflow bool
	stop     func()
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.overflow = true
		if b.stop != nil {
			b.stop()
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}
