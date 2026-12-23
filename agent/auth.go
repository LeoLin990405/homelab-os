package main

import "homelab-agent/internal/auth"

type AuthManager struct {
	*auth.Manager
	onAuthMissing func(string)
}

var runInitAuthCLI = auth.RunInitCLI

func newAuthManager(d string) *AuthManager {
	m := &AuthManager{Manager: auth.NewManager(d)}
	m.SetOnAuthMissing(func(p string) {
		if m.onAuthMissing != nil {
			m.onAuthMissing(p)
		}
	})
	return m
}
func (m *AuthManager) mgr() *auth.Manager {
	if m == nil {
		return nil
	}
	return m.Manager
}
func (m *AuthManager) currentConfig(t tm) *auth.ParsedConfig { return m.mgr().CurrentConfig(t) }

type authBridge struct{ a *Agent }

func (b authBridge) deps() auth.Deps {
	return auth.Deps{
		SiteConfig:  b.a.siteConfig,
		RecordAudit: func(c, l, s string, f ms) { b.a.recordAudit(c, l, s, f) },
	}
}
func (b authBridge) middleware(n hh) hh { return b.a.sub.auth.mgr().Middleware(n, b.deps()) }
func (b authBridge) register(m mx)      { b.a.sub.auth.mgr().RegisterRoutes(m, b.deps()) }
