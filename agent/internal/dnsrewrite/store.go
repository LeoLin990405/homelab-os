package dnsrewrite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// Executor abstracts every router side effect of applying DNS rewrites.
type Executor interface {
	WriteHosts(path string, data []byte) error // empty data removes the file
	Reload() error                             // SIGHUP to the running dnsmasq
	Verify(ctx context.Context, checks []Check) error
	Reserved() []string // names already answered by dnsmasq address= rules
}

// State is the on-disk overlay and rollback journal structure.
type State struct {
	Entries []DNSRewrite `json:"entries"`
	// Previous is present only while a change has not passed verification.
	Previous *[]DNSRewrite `json:"previous,omitempty"`
	Attempts int           `json:"attempts,omitempty"`
	RetryAt  int64         `json:"retryAt,omitempty"`
}

// Store manages transactional DNS rewrite state, verification, and rollback.
type Store struct {
	mu          sync.Mutex
	StatePath   string
	HostsPath   string
	StatePathFn func() string
	HostsPathFn func() string
	SiteFn      func() *config.SiteConfig
	Exec        Executor
	Writable    bool
	Recovers    bool
	// Retain the retry budget even when the overlay stops accepting writes.
	Retry *State
}

func (s *Store) stateFilePath() string {
	if s.StatePathFn != nil {
		return s.StatePathFn()
	}
	return s.StatePath
}

func (s *Store) hostsFilePath() string {
	if s.HostsPathFn != nil {
		return s.HostsPathFn()
	}
	return s.HostsPath
}

func (s *Store) siteConfig() *config.SiteConfig {
	if s.SiteFn != nil {
		if cfg := s.SiteFn(); cfg != nil {
			return cfg
		}
	}
	return config.Default()
}

// VerifyPath returns the sidecar path used to persist Rebuild Gone-check state.
func (s *Store) VerifyPath() string { return s.stateFilePath() + ".verify" }

func (s *Store) load() (State, error) {
	var st State
	if s.Retry != nil {
		return *s.Retry, nil
	}
	sp := s.stateFilePath()
	b, err := os.ReadFile(sp + ".pending")
	journal := !os.IsNotExist(err)
	if !journal {
		b, err = os.ReadFile(sp)
	}
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if len(b) > 64<<10 || json.Unmarshal(b, &st) != nil || len(st.Entries) > MaxEntries ||
		journal && st.Previous == nil || st.Previous != nil && len(*st.Previous) > MaxEntries || st.Attempts < 0 ||
		validatePersistedEntries(st.Entries) != nil || (st.Previous != nil && validatePersistedEntries(*st.Previous) != nil) {
		return State{}, errors.New("本地解析记录损坏")
	}
	return st, nil
}

// SaveState atomically persists either the confirmed state or the pending rollback journal.
func (s *Store) SaveState(st State) error {
	if st.Entries == nil {
		st.Entries = []DNSRewrite{}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	sp := s.stateFilePath()
	if st.Previous != nil {
		return sysx.Replace(sp+".pending", b, 0o600, true)
	}
	return sysx.Replace(sp, b, 0o600, true)
}

func (s *Store) commit(entries []DNSRewrite, pending State) error {
	if err := s.SaveState(State{Entries: entries}); err != nil {
		return err
	}
	sp := s.stateFilePath()
	dir, err := os.Open(filepath.Dir(sp))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return err
	}
	if err = os.Remove(sp + ".pending"); err != nil && !os.IsNotExist(err) {
		return errors.Join(err, s.keepPending(pending))
	}
	if err = dir.Sync(); err != nil {
		return errors.Join(err, s.keepPending(pending))
	}
	s.Retry = nil
	return nil
}

func (s *Store) keepPending(pending State) error {
	if err := s.SaveState(pending); err != nil {
		cp := pending
		s.Retry = &cp
		return err
	}
	s.Retry = &pending
	return nil
}

// SaveVerifyFrom persists a durable Gone-check basis for Rebuild retries.
func (s *Store) SaveVerifyFrom(from []DNSRewrite) error {
	b, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return sysx.Replace(s.VerifyPath(), b, 0o600, true)
}

// LoadVerifyFrom reads a durable Gone-check basis if one exists.
func (s *Store) LoadVerifyFrom() ([]DNSRewrite, error) {
	b, err := os.ReadFile(s.VerifyPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var from []DNSRewrite
	if err := json.Unmarshal(b, &from); err != nil {
		return nil, err
	}
	if from == nil || len(from) > MaxEntries || validatePersistedEntries(from) != nil {
		return nil, errors.New("校验依据无效")
	}
	return from, nil
}

func (s *Store) clearVerifyFrom() error {
	vp := s.VerifyPath()
	err := os.Remove(vp)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(vp))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// View returns the confirmed list and whether a rollback or verify is pending.
func (s *Store) View() (entries []DNSRewrite, pending bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if st.Previous != nil {
		return *st.Previous, true, err
	}
	if st.Entries == nil {
		st.Entries = []DNSRewrite{}
	}
	if err != nil {
		return st.Entries, false, err
	}
	basis, verr := s.LoadVerifyFrom()
	if verr != nil {
		return st.Entries, true, verr
	}
	return st.Entries, basis != nil, nil
}

func (s *Store) publish(entries []DNSRewrite) error {
	if err := s.Exec.WriteHosts(s.hostsFilePath(), RenderHosts(entries)); err != nil {
		return err
	}
	return s.Exec.Reload()
}

func (s *Store) apply(ctx context.Context, serving, target []DNSRewrite) error {
	if err := s.publish(target); err != nil {
		return err
	}
	return s.Exec.Verify(ctx, Checks(serving, target))
}

func (s *Store) restoreLocked(ctx context.Context, st State) error {
	prev := *st.Previous
	if st.Attempts >= 3 {
		return errors.New("解析恢复失败，需人工检查")
	}
	if st.RetryAt > time.Now().UnixMilli() {
		return ErrPending
	}
	if err := s.Exec.WriteHosts(s.hostsFilePath(), RenderHosts(prev)); err != nil {
		return err
	}
	delay := [...]time.Duration{30 * time.Second, 2 * time.Minute, 0}[st.Attempts]
	st.Attempts++
	st.RetryAt = time.Now().Add(delay).UnixMilli()
	s.Retry = &st
	budgetErr := s.SaveState(st)
	if err := s.Exec.Reload(); err != nil {
		return errors.Join(err, budgetErr)
	}
	if err := s.Exec.Verify(ctx, Checks(st.Entries, prev)); err != nil {
		return errors.Join(err, budgetErr)
	}
	return s.commit(prev, st)
}

func (s *Store) computeNextEntries(prev []DNSRewrite, in DNSRewrite, remove bool, now time.Time) ([]DNSRewrite, error) {
	next := make([]DNSRewrite, 0, len(prev)+1)
	if remove {
		d, err := NormalizeDomain(in.Domain)
		if err != nil {
			return nil, err
		}
		for _, cur := range prev {
			if cur.Domain != d {
				next = append(next, cur)
			}
		}
		if len(next) == len(prev) {
			return nil, errors.New("记录不存在")
		}
	} else {
		entry, err := Normalize(in, s.siteConfig(), s.Exec.Reserved())
		if err != nil {
			return nil, err
		}
		entry.UpdatedAt = now.UnixMilli()
		for _, cur := range prev {
			if cur.Domain != entry.Domain {
				next = append(next, cur)
			}
		}
		next = append(next, entry)
		if len(next) > MaxEntries {
			return nil, fmt.Errorf("最多 %d 条", MaxEntries)
		}
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Domain < next[j].Domain })
	return next, nil
}

// Change applies one transactional upsert (remove=false) or removal.
func (s *Store) Change(ctx context.Context, in DNSRewrite, remove bool, now time.Time) ([]DNSRewrite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.Writable || s.Exec == nil {
		return nil, ErrClosed
	}
	st, err := s.load()
	if err != nil {
		return nil, err
	}
	if st.Previous != nil {
		return nil, ErrPending
	}
	if basis, err := s.LoadVerifyFrom(); err != nil {
		return nil, err
	} else if basis != nil {
		return nil, ErrPending
	}
	prev := st.Entries
	next, err := s.computeNextEntries(prev, in, remove, now)
	if err != nil {
		return nil, err
	}
	if prev == nil {
		prev = []DNSRewrite{}
	}
	pending := State{Entries: next, Previous: &prev}
	if err = s.SaveState(pending); err != nil {
		if _, statErr := os.Stat(s.stateFilePath() + ".pending"); statErr == nil {
			return nil, fmt.Errorf("%w: %v", ErrPending, err)
		}
		return nil, err
	}
	fwd, cancel := context.WithTimeout(ctx, VerifyTimeout)
	err = s.apply(fwd, prev, next)
	cancel()
	if err == nil {
		if err = s.commit(next, pending); err == nil {
			return next, nil
		}
		err = fmt.Errorf("提交失败: %w", err)
	}
	_ = s.keepPending(pending)
	back, cancel := context.WithTimeout(context.WithoutCancel(ctx), VerifyTimeout)
	defer cancel()
	if rerr := s.restoreLocked(back, pending); rerr != nil {
		return nil, fmt.Errorf("%w: %v (%v)", ErrPending, rerr, err)
	}
	return nil, fmt.Errorf("%w: %v", ErrRolledBack, err)
}

// Rebuild restores the hosts file after a reboot or an interrupted change.
func (s *Store) Rebuild(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !(s.Recovers || s.Writable) || s.Exec == nil {
		return nil
	}
	st, err := s.load()
	if err != nil {
		return err
	}
	if st.Previous != nil {
		return s.restoreLocked(ctx, st)
	}
	want := RenderHosts(st.Entries)
	have, err := os.ReadFile(s.hostsFilePath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	basis, err := s.LoadVerifyFrom()
	if err != nil {
		return err
	}
	serving := ParseHosts(have)
	if len(basis) > 0 {
		serving = basis
	}
	if delta := Checks(serving, st.Entries); HasGone(delta) {
		if len(basis) == 0 {
			if err := s.SaveVerifyFrom(serving); err != nil {
				return err
			}
		}
		basis = serving
	} else if len(basis) == 0 {
		basis = nil
	}
	checks := RebuildChecks(basis, st.Entries)
	if bytes.Equal(have, want) {
		if err := s.Exec.Reload(); err != nil {
			return err
		}
		if err := s.Exec.Verify(ctx, checks); err != nil {
			return err
		}
		return s.clearVerifyFrom()
	}
	if err := s.publish(st.Entries); err != nil {
		return err
	}
	if err := s.Exec.Verify(ctx, checks); err != nil {
		return err
	}
	return s.clearVerifyFrom()
}
