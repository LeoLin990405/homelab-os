package auth

import (
	"errors"
	"path/filepath"
	"time"
)

// LocalTokenTTL is long enough for a deployment check and useless soon after.
const LocalTokenTTL = 5 * time.Minute

// LocalSessionToken signs a short session for maintenance scripts on the gateway itself.
// It needs read access to auth.json, which only root has. The token is empty when
// authentication was explicitly turned off.
func LocalSessionToken(authPath string, now time.Time) (string, error) {
	m := NewManager(filepath.Dir(authPath))
	m.path = authPath
	cfg := m.CurrentConfig(now)
	if cfg == nil || cfg.failClosed {
		return "", errors.New("auth.json is missing or unreadable, run homelab-agent --init-auth first")
	}
	if !cfg.enabled {
		return "", nil
	}
	return m.SignSessionToken(cfg, now, LocalTokenTTL)
}
