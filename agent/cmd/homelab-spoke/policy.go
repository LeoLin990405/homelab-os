package main

import (
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

type spokePolicyStore struct {
	mu          sync.RWMutex
	envFallback model.SpokePolicy
	hubSynced   bool
	current     model.SpokePolicy
}

var spokePolicy = &spokePolicyStore{}

func splitCSVLower(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if v := strings.ToLower(strings.TrimSpace(p)); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (s *spokePolicyStore) initFromEnv(envPath string) {
	readVal := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				return v
			}
			if envPath != "" {
				if v := readEnvFileValue(envPath, k); v != "" {
					return v
				}
			}
		}
		return ""
	}
	fb := model.SpokePolicy{
		BlockedHosts:     splitCSVLower(readVal("HOMELAB_BLOCKED_HOSTS")),
		AllowedEgoNodes:  splitCSVLower(readVal("HOMELAB_ALLOWED_EGO_NODES")),
		NASProfiles:      splitCSVLower(readVal("HOMELAB_NAS_PROFILES", "HOMELAB_FNOS_PROFILES")),
		SweepHosts:       splitCSVLower(readVal("HOMELAB_SWEEP_HOSTS")),
		SecondaryRouters: splitCSVLower(readVal("HOMELAB_SECONDARY_ROUTERS")),
		KnowledgeHost:    strings.TrimSpace(readVal("HOMELAB_KNOWLEDGE_HOST", "HOMELAB_KNOWLEDGE_SSH_HOST")),
		ThermalDefault:   strings.ToLower(strings.TrimSpace(readVal("HOMELAB_THERMAL_DEFAULT"))),
	}
	s.mu.Lock()
	s.envFallback = fb
	if !s.hubSynced {
		s.current = fb
	}
	s.mu.Unlock()
}

func (s *spokePolicyStore) updateFromHub(p model.SpokePolicy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := model.SpokePolicy{
		BlockedHosts:     normalizeLowerSlice(p.BlockedHosts),
		AllowedEgoNodes:  normalizeLowerSlice(p.AllowedEgoNodes),
		NASProfiles:      normalizeLowerSlice(p.NASProfiles),
		SSHNASHosts:      normalizeLowerSlice(p.SSHNASHosts),
		SweepHosts:       normalizeLowerSlice(p.SweepHosts),
		SecondaryRouters: normalizeLowerSlice(p.SecondaryRouters),
		KnowledgeHost:       strings.TrimSpace(p.KnowledgeHost),
		ThermalDefault:      strings.ToLower(strings.TrimSpace(p.ThermalDefault)),
		PowerMode:           strings.ToLower(strings.TrimSpace(p.PowerMode)),
		LowPowerIntervalSec: p.LowPowerIntervalSec,
	}
	if len(merged.BlockedHosts) == 0 {
		merged.BlockedHosts = append([]string(nil), s.envFallback.BlockedHosts...)
	}
	if len(merged.AllowedEgoNodes) == 0 {
		merged.AllowedEgoNodes = append([]string(nil), s.envFallback.AllowedEgoNodes...)
	}
	if len(merged.NASProfiles) == 0 {
		merged.NASProfiles = append([]string(nil), s.envFallback.NASProfiles...)
	}
	if len(merged.SweepHosts) == 0 {
		merged.SweepHosts = append([]string(nil), s.envFallback.SweepHosts...)
	}
	if len(merged.SecondaryRouters) == 0 {
		merged.SecondaryRouters = append([]string(nil), s.envFallback.SecondaryRouters...)
	}
	if merged.KnowledgeHost == "" {
		merged.KnowledgeHost = s.envFallback.KnowledgeHost
	}
	if merged.ThermalDefault == "" {
		merged.ThermalDefault = s.envFallback.ThermalDefault
	}
	if len(p.HostTargets) > 0 {
		merged.HostTargets = make(map[string]model.SpokeHostTarget, len(p.HostTargets))
		for k, v := range p.HostTargets {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" {
				continue
			}
			alias := strings.TrimSpace(v.SSHTarget)
			if alias == "" {
				alias = lk
			}
			merged.HostTargets[lk] = model.SpokeHostTarget{
				SSHTarget: alias,
				OS:        strings.ToLower(strings.TrimSpace(v.OS)),
			}
		}
	}
	s.hubSynced = true
	s.current = merged
}

func (s *spokePolicyStore) resetForTest(p model.SpokePolicy) {
	s.mu.Lock()
	s.envFallback = model.SpokePolicy{}
	s.hubSynced = false
	s.current = model.SpokePolicy{}
	s.mu.Unlock()
	s.updateFromHub(p)
}

func normalizeLowerSlice(in []string) []string {
	var out []string
	for _, item := range in {
		if v := strings.ToLower(strings.TrimSpace(item)); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (s *spokePolicyStore) isBlocked(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	s.mu.RLock()
	blocked := slices.Contains(s.current.BlockedHosts, h)
	s.mu.RUnlock()
	return blocked
}

func (s *spokePolicyStore) isEgoAllowed(node string) bool {
	n := strings.ToLower(strings.TrimSpace(node))
	if n == "" || s.isBlocked(n) {
		return false
	}
	s.mu.RLock()
	allowed := s.current.AllowedEgoNodes
	ok := len(allowed) == 0 || slices.Contains(allowed, n)
	s.mu.RUnlock()
	return ok
}

func (s *spokePolicyStore) hostTarget(host string) (sshTarget, osName string) {
	h := strings.ToLower(strings.TrimSpace(host))
	s.mu.RLock()
	t, ok := s.current.HostTargets[h]
	s.mu.RUnlock()
	if ok {
		alias := strings.TrimSpace(t.SSHTarget)
		if alias == "" {
			alias = h
		}
		return alias, strings.ToLower(strings.TrimSpace(t.OS))
	}
	return h, ""
}

func (s *spokePolicyStore) nasProfiles() []string {
	s.mu.RLock()
	out := append([]string(nil), s.current.NASProfiles...)
	s.mu.RUnlock()
	return out
}

func (s *spokePolicyStore) sshNASHosts() []string {
	s.mu.RLock()
	out := append([]string(nil), s.current.SSHNASHosts...)
	s.mu.RUnlock()
	return out
}

func (s *spokePolicyStore) sweepHosts() []string {
	s.mu.RLock()
	out := append([]string(nil), s.current.SweepHosts...)
	s.mu.RUnlock()
	return out
}

func (s *spokePolicyStore) secondaryRouters() []string {
	s.mu.RLock()
	out := append([]string(nil), s.current.SecondaryRouters...)
	s.mu.RUnlock()
	return out
}

func (s *spokePolicyStore) knowledgeHost() string {
	s.mu.RLock()
	h := s.current.KnowledgeHost
	s.mu.RUnlock()
	return h
}

func (s *spokePolicyStore) thermalDefault(fallback string) string {
	s.mu.RLock()
	h := s.current.ThermalDefault
	s.mu.RUnlock()
	if h != "" {
		return h
	}
	return strings.ToLower(strings.TrimSpace(fallback))
}

func (s *spokePolicyStore) isLowPowerMode() bool {
	s.mu.RLock()
	mode := s.current.PowerMode
	s.mu.RUnlock()
	return mode == "low-power"
}

func (s *spokePolicyStore) effectiveSyncInterval(base time.Duration) time.Duration {
	if base <= 0 {
		base = 60 * time.Second
	}
	s.mu.RLock()
	mode := s.current.PowerMode
	sec := s.current.LowPowerIntervalSec
	s.mu.RUnlock()
	if mode != "low-power" {
		return base
	}
	if sec < 120 {
		sec = 300
	}
	lowDur := time.Duration(sec) * time.Second
	if lowDur > base {
		return lowDur
	}
	return base
}

func (s *spokePolicyStore) effectiveSweepTTL(base time.Duration) time.Duration {
	if base <= 0 {
		base = 3 * time.Minute
	}
	if !s.isLowPowerMode() {
		return base
	}
	const lowPowerSweepTTL = 10 * time.Minute
	if lowPowerSweepTTL > base {
		return lowPowerSweepTTL
	}
	return base
}
