package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	ScopeRead          = "read"
	ScopeRegistryWrite = "registry:write"
	ScopeOps           = "ops"
	ScopeSpoke         = "spoke"
	TokenPrefix        = "hlos_tok_"
	HostScopeGateway   = "gateway"
	MaxAPITokens       = 32
	MaxTokenFileBytes  = 256 << 10
	MaxTokenNameLen    = 48
	MaxTokenTTLDays    = 365
)

var (
	ErrTokenStoreCorrupt = errors.New("接口令牌配置损坏，已拒绝修改")
	ErrTokenLimitReached = errors.New("接口令牌数量已达上限")
	ErrTokenNotFound     = errors.New("接口令牌不存在")
	ErrInvalidTokenName  = errors.New("令牌名称需为 1 到 48 个字符")
	ErrInvalidTokenScope = errors.New("无效的令牌权限范围")
	ErrInvalidHostScope  = errors.New("无效的宿主机范围限制")
	ErrInvalidTokenTTL   = errors.New("令牌有效期需为 0 到 365 天")
)

type APITokenRecord struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Prefix       string   `json:"prefix"`
	HashHex      string   `json:"hashHex"`
	Scopes       []string `json:"scopes"`
	AllowedHosts []string `json:"allowedHosts,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	ExpiresAt    int64    `json:"expiresAt,omitempty"`
}

type TokenStoreConfig struct {
	AuthEpoch  string           `json:"authEpoch,omitempty"`
	MCPEnabled bool             `json:"mcpEnabled"`
	Tokens     []APITokenRecord `json:"tokens"`
}

type MaskedAPIToken struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Prefix       string   `json:"prefix"`
	Scopes       []string `json:"scopes"`
	AllowedHosts []string `json:"allowedHosts,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	ExpiresAt    int64    `json:"expiresAt,omitempty"`
	LastUsedAt   int64    `json:"lastUsedAt,omitempty"`
	Expired      bool     `json:"expired,omitempty"`
}

type TokenInfo struct {
	ID           string
	Name         string
	Scopes       []string
	AllowedHosts []string
}

func (t *TokenInfo) HasScope(scope string) bool {
	if t == nil {
		return false
	}
	return slices.Contains(t.Scopes, scope)
}

func (t *TokenInfo) AllowsHost(kind, mac string) bool {
	if t == nil {
		return false
	}
	if len(t.AllowedHosts) == 0 {
		return true
	}
	switch kind {
	case HostScopeGateway:
		return slices.Contains(t.AllowedHosts, HostScopeGateway)
	case "device":
		norm := NormalizeMAC(mac)
		return norm != "" && slices.Contains(t.AllowedHosts, norm)
	default:
		// Unassigned IPs are rejected when a token is pinned to specific hosts.
		return false
	}
}

func normalizeTokenScopes(raw []string) ([]string, error) {
	seen := make(map[string]bool, 3)
	var out []string
	for _, s := range raw {
		v := strings.TrimSpace(strings.ToLower(s))
		if v != ScopeRead && v != ScopeRegistryWrite && v != ScopeOps && v != ScopeSpoke {
			return nil, ErrInvalidTokenScope
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalidTokenScope
	}
	sort.Strings(out)
	return out, nil
}

func normalizeAllowedHosts(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 32 {
		return nil, ErrInvalidHostScope
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		var norm string
		if strings.EqualFold(s, HostScopeGateway) {
			norm = HostScopeGateway
		} else if mac := NormalizeMAC(s); mac != "" {
			norm = mac
		} else {
			return nil, ErrInvalidHostScope
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	sort.Strings(out)
	return out, nil
}

func validateTokenStoreConfig(cfg *TokenStoreConfig) error {
	if len(cfg.Tokens) > MaxAPITokens {
		return ErrTokenStoreCorrupt
	}
	seenIDs := make(map[string]bool, len(cfg.Tokens))
	for i := range cfg.Tokens {
		rec := &cfg.Tokens[i]
		if rec.ID == "" || seenIDs[rec.ID] || strings.TrimSpace(rec.Name) == "" {
			return ErrTokenStoreCorrupt
		}
		seenIDs[rec.ID] = true
		hashBytes, err := hex.DecodeString(strings.TrimSpace(rec.HashHex))
		if err != nil || len(hashBytes) != sha256.Size {
			return ErrTokenStoreCorrupt
		}
		scopes, err := normalizeTokenScopes(rec.Scopes)
		if err != nil {
			return ErrTokenStoreCorrupt
		}
		hosts, err := normalizeAllowedHosts(rec.AllowedHosts)
		if err != nil {
			return ErrTokenStoreCorrupt
		}
		rec.Scopes = scopes
		rec.AllowedHosts = hosts
	}
	return nil
}

func (m *Manager) loadTokensLocked(now time.Time, force bool) (TokenStoreConfig, bool) {
	if m == nil || m.tokenPath == "" {
		return TokenStoreConfig{}, false
	}
	if !force && !m.tokenChecked.IsZero() && now.Sub(m.tokenChecked) < ReloadCheckInterval {
		return m.tokenCfg, m.tokenCorrupt
	}
	m.tokenChecked = now
	fi, err := os.Stat(m.tokenPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.tokenHasFile = false
			m.tokenCorrupt = false
			m.tokenModTime = time.Time{}
			m.tokenSize = 0
			m.tokenCfg = TokenStoreConfig{}
			return m.tokenCfg, false
		}
		m.tokenCorrupt = true
		return TokenStoreConfig{}, true
	}
	if !force && m.tokenHasFile && fi.ModTime().Equal(m.tokenModTime) && fi.Size() == m.tokenSize {
		return m.tokenCfg, m.tokenCorrupt
	}
	if fi.Size() > MaxTokenFileBytes {
		m.tokenCorrupt = true
		return TokenStoreConfig{}, true
	}
	raw, err := os.ReadFile(m.tokenPath)
	if err != nil || int64(len(raw)) > MaxTokenFileBytes {
		m.tokenCorrupt = true
		return TokenStoreConfig{}, true
	}
	var parsed TokenStoreConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		m.tokenCorrupt = true
		return TokenStoreConfig{}, true
	}
	if err := validateTokenStoreConfig(&parsed); err != nil {
		m.tokenCorrupt = true
		return TokenStoreConfig{}, true
	}
	m.tokenHasFile = true
	m.tokenCorrupt = false
	m.tokenModTime = fi.ModTime()
	m.tokenSize = fi.Size()
	m.tokenCfg = parsed
	return parsed, false
}

func (m *Manager) saveTokensLocked(cfg TokenStoreConfig) error {
	if m == nil || m.tokenPath == "" {
		return ErrUnavailable
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if int64(len(out)) > MaxTokenFileBytes {
		return ErrTokenLimitReached
	}
	if err := os.MkdirAll(filepath.Dir(m.tokenPath), 0o755); err != nil {
		return err
	}
	if err := sysx.Replace(m.tokenPath, out, 0o600, true); err != nil {
		return err
	}
	if fi, statErr := os.Stat(m.tokenPath); statErr == nil {
		m.tokenModTime = fi.ModTime()
		m.tokenSize = fi.Size()
	}
	m.tokenHasFile = true
	m.tokenCorrupt = false
	m.tokenChecked = time.Now()
	m.tokenCfg = cfg
	return nil
}

func epochMatches(stored, active string) bool {
	if active == "" {
		return false
	}
	if stored == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(active)) == 1
}

func (m *Manager) VerifyBearerToken(cfg *ParsedConfig, rawToken string, now time.Time) (*TokenInfo, bool) {
	if m == nil || cfg == nil || !cfg.enabled || cfg.failClosed {
		return nil, false
	}
	activeEpoch := cfg.AuthEpoch()
	if activeEpoch == "" {
		return nil, false
	}
	tok := strings.TrimSpace(rawToken)
	if !strings.HasPrefix(tok, TokenPrefix) || len(tok) < 24 || len(tok) > 128 {
		return nil, false
	}
	sum := sha256.Sum256([]byte(tok))
	gotHash := sum[:]

	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, false)
	if corrupt || !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		return nil, false
	}

	var matched *APITokenRecord
	for i := range storeCfg.Tokens {
		rec := &storeCfg.Tokens[i]
		wantHash, err := hex.DecodeString(rec.HashHex)
		if err != nil || len(wantHash) != sha256.Size {
			continue
		}
		if subtle.ConstantTimeCompare(gotHash, wantHash) == 1 {
			matched = rec
		}
	}
	if matched == nil {
		return nil, false
	}
	if matched.ExpiresAt > 0 && now.Unix() > matched.ExpiresAt {
		return nil, false
	}
	m.tokenLastUsed[matched.ID] = now.Unix()
	return &TokenInfo{
		ID:           matched.ID,
		Name:         matched.Name,
		Scopes:       append([]string(nil), matched.Scopes...),
		AllowedHosts: append([]string(nil), matched.AllowedHosts...),
	}, true
}

func (m *Manager) MCPEnabled(now time.Time) bool {
	if m == nil {
		return false
	}
	cfg := m.CurrentConfig(now)
	if cfg == nil || !cfg.enabled || cfg.failClosed {
		return false
	}
	activeEpoch := cfg.AuthEpoch()
	if activeEpoch == "" {
		return false
	}
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, false)
	if corrupt || !storeCfg.MCPEnabled {
		return false
	}
	if storeCfg.AuthEpoch != "" && !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		return false
	}
	return true
}

type TokenStoreSnapshot struct {
	AuthEnabled bool             `json:"authEnabled"`
	AuthLocked  bool             `json:"authLocked"`
	MCPEnabled  bool             `json:"mcpEnabled"`
	Corrupt     bool             `json:"corrupt"`
	EpochReset  bool             `json:"epochReset,omitempty"`
	Tokens      []MaskedAPIToken `json:"tokens"`
}

func (m *Manager) TokenSnapshot(now time.Time) TokenStoreSnapshot {
	if m == nil {
		return TokenStoreSnapshot{Tokens: []MaskedAPIToken{}}
	}
	cfg := m.CurrentConfig(now)
	snap := TokenStoreSnapshot{
		AuthEnabled: cfg != nil && cfg.enabled && !cfg.failClosed,
		AuthLocked:  cfg != nil && cfg.failClosed,
		Tokens:      []MaskedAPIToken{},
	}
	activeEpoch := cfg.AuthEpoch()
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, true)
	snap.Corrupt = corrupt
	if corrupt || !snap.AuthEnabled {
		return snap
	}
	if storeCfg.AuthEpoch != "" && !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		snap.EpochReset = true
		return snap
	}
	snap.MCPEnabled = storeCfg.MCPEnabled
	nowUnix := now.Unix()
	for _, rec := range storeCfg.Tokens {
		snap.Tokens = append(snap.Tokens, MaskedAPIToken{
			ID:           rec.ID,
			Name:         rec.Name,
			Prefix:       rec.Prefix,
			Scopes:       append([]string(nil), rec.Scopes...),
			AllowedHosts: append([]string(nil), rec.AllowedHosts...),
			CreatedAt:    rec.CreatedAt,
			ExpiresAt:    rec.ExpiresAt,
			LastUsedAt:   m.tokenLastUsed[rec.ID],
			Expired:      rec.ExpiresAt > 0 && nowUnix > rec.ExpiresAt,
		})
	}
	return snap
}

func (m *Manager) CreateToken(cfg *ParsedConfig, name string, scopes, allowedHosts []string, ttlDays int, now time.Time) (MaskedAPIToken, string, error) {
	if m == nil || cfg == nil || !cfg.enabled || cfg.failClosed {
		return MaskedAPIToken{}, "", ErrDisabled
	}
	activeEpoch := cfg.AuthEpoch()
	if activeEpoch == "" {
		return MaskedAPIToken{}, "", ErrDisabled
	}
	cleanName := strings.TrimSpace(name)
	if len([]rune(cleanName)) == 0 || len([]rune(cleanName)) > MaxTokenNameLen || strings.ContainsAny(cleanName, "\r\n\t") {
		return MaskedAPIToken{}, "", ErrInvalidTokenName
	}
	cleanScopes, err := normalizeTokenScopes(scopes)
	if err != nil {
		return MaskedAPIToken{}, "", err
	}
	cleanHosts, err := normalizeAllowedHosts(allowedHosts)
	if err != nil {
		return MaskedAPIToken{}, "", err
	}
	if ttlDays < 0 || ttlDays > MaxTokenTTLDays {
		return MaskedAPIToken{}, "", ErrInvalidTokenTTL
	}

	rawSecret := make([]byte, 32)
	if _, err := rand.Read(rawSecret); err != nil {
		return MaskedAPIToken{}, "", err
	}
	rawID := make([]byte, 6)
	if _, err := rand.Read(rawID); err != nil {
		return MaskedAPIToken{}, "", err
	}
	plaintext := TokenPrefix + base64.RawURLEncoding.EncodeToString(rawSecret)
	sum := sha256.Sum256([]byte(plaintext))
	rec := APITokenRecord{
		ID:           "tok_" + hex.EncodeToString(rawID),
		Name:         cleanName,
		Prefix:       plaintext[:15] + "...",
		HashHex:      hex.EncodeToString(sum[:]),
		Scopes:       cleanScopes,
		AllowedHosts: cleanHosts,
		CreatedAt:    now.Unix(),
	}
	if ttlDays > 0 {
		rec.ExpiresAt = now.Add(time.Duration(ttlDays) * 24 * time.Hour).Unix()
	}

	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, true)
	if corrupt {
		return MaskedAPIToken{}, "", ErrTokenStoreCorrupt
	}
	if storeCfg.AuthEpoch != "" && !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		storeCfg = TokenStoreConfig{AuthEpoch: activeEpoch}
	}
	if len(storeCfg.Tokens) >= MaxAPITokens {
		return MaskedAPIToken{}, "", ErrTokenLimitReached
	}
	storeCfg.AuthEpoch = activeEpoch
	storeCfg.Tokens = append(storeCfg.Tokens, rec)
	if err := m.saveTokensLocked(storeCfg); err != nil {
		return MaskedAPIToken{}, "", err
	}
	masked := MaskedAPIToken{
		ID:           rec.ID,
		Name:         rec.Name,
		Prefix:       rec.Prefix,
		Scopes:       append([]string(nil), rec.Scopes...),
		AllowedHosts: append([]string(nil), rec.AllowedHosts...),
		CreatedAt:    rec.CreatedAt,
		ExpiresAt:    rec.ExpiresAt,
	}
	return masked, plaintext, nil
}

func (m *Manager) RevokeToken(cfg *ParsedConfig, id string, now time.Time) (string, error) {
	if m == nil || cfg == nil || !cfg.enabled || cfg.failClosed {
		return "", ErrDisabled
	}
	activeEpoch := cfg.AuthEpoch()
	if activeEpoch == "" {
		return "", ErrDisabled
	}
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return "", ErrTokenNotFound
	}
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, true)
	if corrupt {
		return "", ErrTokenStoreCorrupt
	}
	if storeCfg.AuthEpoch != "" && !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		return "", ErrTokenNotFound
	}
	idx := -1
	var name string
	for i, rec := range storeCfg.Tokens {
		if rec.ID == targetID {
			idx = i
			name = rec.Name
			break
		}
	}
	if idx < 0 {
		return "", ErrTokenNotFound
	}
	next := make([]APITokenRecord, 0, len(storeCfg.Tokens)-1)
	next = append(next, storeCfg.Tokens[:idx]...)
	next = append(next, storeCfg.Tokens[idx+1:]...)
	storeCfg.Tokens = next
	if err := m.saveTokensLocked(storeCfg); err != nil {
		return "", err
	}
	delete(m.tokenLastUsed, targetID)
	return name, nil
}

func (m *Manager) SetMCPEnabled(cfg *ParsedConfig, enabled bool, now time.Time) error {
	if m == nil || cfg == nil || !cfg.enabled || cfg.failClosed {
		return ErrDisabled
	}
	activeEpoch := cfg.AuthEpoch()
	if activeEpoch == "" {
		return ErrDisabled
	}
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	storeCfg, corrupt := m.loadTokensLocked(now, true)
	if corrupt {
		return ErrTokenStoreCorrupt
	}
	if storeCfg.AuthEpoch != "" && !epochMatches(storeCfg.AuthEpoch, activeEpoch) {
		storeCfg = TokenStoreConfig{AuthEpoch: activeEpoch}
	}
	storeCfg.AuthEpoch = activeEpoch
	storeCfg.MCPEnabled = enabled
	return m.saveTokensLocked(storeCfg)
}

func (m *Manager) checkTokenRateLimit(ip string, now time.Time) (bool, int) {
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	b, ok := m.tokenRateBuckets[ip]
	if !ok {
		return false, 0
	}
	if now.Before(b.lockedUntil) {
		rem := int(b.lockedUntil.Sub(now).Seconds()) + 1
		if rem < 1 {
			rem = 1
		}
		return true, rem
	}
	return false, 0
}

func (m *Manager) recordTokenFailure(ip string, now time.Time) {
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	if len(m.tokenRateBuckets) > 256 {
		for k, v := range m.tokenRateBuckets {
			if now.After(v.lockedUntil) && (len(v.fails) == 0 || now.Sub(v.fails[len(v.fails)-1]) > RateLimitWindow) {
				delete(m.tokenRateBuckets, k)
			}
		}
	}
	b := m.tokenRateBuckets[ip]
	if b == nil {
		b = &rateBucket{}
		m.tokenRateBuckets[ip] = b
	}
	cutoff := now.Add(-RateLimitWindow)
	kept := b.fails[:0]
	for _, ts := range b.fails {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	b.fails = kept
	if len(b.fails) >= RateLimitMaxFails {
		b.lockedUntil = now.Add(RateLimitCooldown)
		b.fails = nil
	}
}

func (m *Manager) clearTokenFailures(ip string) {
	m.tokenMu.Lock()
	delete(m.tokenRateBuckets, ip)
	m.tokenMu.Unlock()
}
