// Package safeops coordinates the installed agent and the independent watchdog.
// Only fixed configuration files are eligible. No paths or commands from the UI.
package safeops

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	Window      = 30 * time.Second
	maxRestarts = 3
	MaxConfig   = 512 << 10
	JournalDir  = "/etc/homelab-safeops"
)

var (
	ErrManual = errors.New("原配置已写回，服务恢复需人工检查")
	ErrBusy   = errors.New("已有网络变更待处理")
	ErrDrift  = errors.New("配置已在其他位置变更，未覆盖")
	ErrStale  = errors.New("变更已过期或尚未完成校验")
)

type Service struct {
	Name   string
	Boot   bool
	Active bool
}
type entry struct {
	Service
	ID         string
	BootID     string
	Deadline   int64
	Old        []byte
	NewHash    [32]byte
	Mode       os.FileMode
	Ready      bool
	Restoring  bool
	Attempts   uint
	RetryBoot  string
	RetryAfter int64
}
type Pending struct {
	Restoring bool   `json:"restoring,omitempty"`
	Manual    bool   `json:"manual,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Remaining int    `json:"remaining"`
	Ready     bool   `json:"ready"`
}
type Store struct {
	Dir    string
	Config map[string]string
	Boot   string
	// Elapsed is monotonic since boot. NTP changes can't extend a window.
	Elapsed func() time.Duration
	Restore func(Service) error
	// Called after a successful recovery, outside the transaction lock.
	OnRestored func(string)
}

func Read(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit || len(b) == 0 {
		return nil, errors.New("invalid configuration size")
	}
	return b, nil
}
func (s *Store) path() string { return filepath.Join(s.Dir, "pending.json") }
func (s *Store) HasPending() bool {
	_, err := os.Stat(s.path())
	return !os.IsNotExist(err)
}
func (s *Store) locked(fn func() error) error {
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "transaction.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return ErrBusy
	}
	return fn()
}
func (s *Store) save(e *entry) error {
	buf, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return sysx.Replace(s.path(), buf, 0600, true)
}
func (s *Store) read() (*entry, error) {
	b, err := Read(s.path(), 2*MaxConfig)
	if err != nil {
		return nil, err
	}
	var e entry
	if json.Unmarshal(b, &e) != nil || s.Config[e.Name] == "" || len(e.ID) != 32 || len(e.Old) == 0 || len(e.Old) > MaxConfig || e.Mode.Perm() != e.Mode || e.Mode&0600 != 0600 {
		return nil, errors.New("invalid recovery record")
	}
	return &e, nil
}
func (s *Store) clear() error {
	if err := os.Remove(s.path()); err != nil {
		return err
	}
	d, err := os.Open(s.Dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func (s *Store) remaining(e *entry) time.Duration {
	now := s.Elapsed()
	if e.BootID != s.Boot || s.Boot == "" || now <= 0 || e.Restoring {
		return 0
	}
	left := time.Duration(e.Deadline) - now
	if left < 0 || left > Window {
		return 0
	}
	return left
}
func (s *Store) Pending() (Pending, error) {
	e, err := s.read()
	if err != nil {
		return Pending{}, err
	}
	left := s.remaining(e)
	return Pending{Restoring: e.Restoring, Manual: e.Attempts >= maxRestarts, ID: e.ID, Name: e.Name, Remaining: int((left + time.Second - 1) / time.Second), Ready: e.Ready && left > 0}, nil
}

// Apply stores the recovery image and the exact expected new digest before
// touching the live file. The process lock is released before service reload.
func (s *Store) Apply(svc Service, before, after []byte) (string, error) {
	path := s.Config[svc.Name]
	if path == "" || len(after) == 0 || len(after) > MaxConfig || s.Boot == "" {
		return "", ErrStale
	}
	var id string
	err := s.locked(func() error {
		if s.HasPending() {
			return ErrBusy
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0600 != 0600 {
			return ErrStale
		}
		current, err := Read(path, MaxConfig)
		if err != nil || !bytes.Equal(current, before) {
			return ErrDrift
		}
		now := s.Elapsed()
		if now <= 0 {
			return ErrStale
		}
		var b [16]byte
		if _, err = rand.Read(b[:]); err != nil {
			return err
		}
		e := entry{Service: svc, ID: hex.EncodeToString(b[:]), BootID: s.Boot, Deadline: int64(now + Window), Old: current, NewHash: sha256.Sum256(after), Mode: info.Mode().Perm()}
		if err = s.save(&e); err != nil {
			return err
		}
		current, err = Read(path, MaxConfig)
		if err != nil || !bytes.Equal(current, before) {
			_ = s.clear()
			return ErrDrift
		}
		if err = sysx.Replace(path, after, e.Mode, true); err != nil {
			_ = s.clear()
			return err
		}
		id = e.ID
		return nil
	})
	return id, err
}
func (s *Store) advance(id string, confirm bool) error {
	return s.locked(func() error {
		e, err := s.read()
		if err != nil {
			return err
		}
		if e.ID != id || s.remaining(e) <= 0 || e.Ready != confirm {
			return ErrStale
		}
		cur, err := Read(s.Config[e.Name], MaxConfig)
		if err != nil || sha256.Sum256(cur) != e.NewHash {
			return ErrDrift
		}
		if confirm {
			return s.clear()
		}
		e.Ready = true
		return s.save(e)
	})
}
func (s *Store) Ready(id string) error   { return s.advance(id, false) }
func (s *Store) Confirm(id string) error { return s.advance(id, true) }

// Recover retries a failed reload even if the old bytes were already written.
// A different boot, an expired deadline or a matching explicit undo can trigger it.
func (s *Store) Recover(undo string) error {
	if !s.HasPending() {
		if undo != "" {
			return ErrStale
		}
		return nil
	}
	if undo == "" {
		if p, err := s.Pending(); err == nil && p.Remaining > 0 {
			return nil
		}
	}
	var restoredID string
	err := s.locked(func() error {
		e, err := s.read()
		if err != nil {
			return err
		}
		if undo != "" && e.ID != undo {
			return ErrStale
		}
		if undo == "" && s.remaining(e) > 0 {
			return nil
		}
		path := s.Config[e.Name]
		cur, err := Read(path, MaxConfig)
		if err != nil {
			return err
		}
		if !bytes.Equal(cur, e.Old) && sha256.Sum256(cur) != e.NewHash {
			return ErrDrift
		}
		if !e.Restoring && s.remaining(e) > 0 {
			e.Restoring = true
			if err = s.save(e); err != nil {
				return err
			}
		}
		if !bytes.Equal(cur, e.Old) {
			if err = sysx.Replace(path, e.Old, e.Mode, true); err != nil {
				return err
			}
		}
		// Reserve the attempt durably before invoking init. A killed worker
		// or procd restart must not reset the limit or repeat a partial reload.
		if e.Attempts >= maxRestarts {
			return ErrManual
		}
		now := s.Elapsed()
		if e.Attempts > 0 && e.RetryBoot == s.Boot && int64(now) < e.RetryAfter {
			return ErrBusy
		}
		delay := [...]time.Duration{30 * time.Second, 2 * time.Minute, 0}[e.Attempts]
		e.Restoring = true
		e.Attempts++
		e.RetryBoot = s.Boot
		e.RetryAfter = int64(now + delay)
		if err = s.save(e); err != nil {
			return err
		}
		if err = s.Restore(e.Service); err != nil {
			return fmt.Errorf("restore %s: %w", e.Name, err)
		}
		if err = s.clear(); err == nil {
			restoredID = e.ID
		}
		return err
	})
	if err == nil && restoredID != "" && s.OnRestored != nil {
		s.OnRestored(restoredID)
	}
	return err
}
func Uptime() time.Duration {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	field, _, _ := strings.Cut(string(b), " ")
	d, _ := time.ParseDuration(field + "s")
	return d
}
func Installed(restore func(Service) error) *Store {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return &Store{Dir: JournalDir, Boot: strings.TrimSpace(string(b)), Elapsed: Uptime, Restore: restore, Config: map[string]string{
		"dhcp": "/etc/config/dhcp", "sqm": "/etc/config/sqm", "nikki": "/etc/nikki/mixin.yaml", "firewall": "/etc/config/firewall",
	}}
}
