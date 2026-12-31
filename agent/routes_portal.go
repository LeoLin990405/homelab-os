package main

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

const maxPortalRewriteBytes = 4 << 20

// PortalAppItem represents one allowlisted internal web console that can be
// switched natively inside the HomelabOS System Portal.
type PortalAppItem struct {
	ID              string   `json:"id"`
	HostID          string   `json:"hostId,omitempty"`
	Name            string   `json:"name"`
	Role            string   `json:"role,omitempty"`
	Group           string   `json:"group"`
	Icon            string   `json:"icon"`
	Online          bool     `json:"online"`
	PowerMode       string   `json:"powerMode,omitempty"`
	Host            string   `json:"host,omitempty"`
	ProxyPath       string   `json:"proxyPath"`
	DirectURL       string   `json:"directUrl"`
	RecommendedMode string   `json:"recommendedMode"` // "proxy" | "direct"
	Tags            []string `json:"tags,omitempty"`
}

var (
	rePortalID          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	reCSPFrameAncestors = regexp.MustCompile(`(?i)(?:^|;\s*)frame-ancestors[^;]*`)
	reHTMLHeadOpen      = regexp.MustCompile(`(?i)<head\b[^>]*>`)
	reAttrRootPath      = regexp.MustCompile(`(?i)\b(href|src|action)=("|')/([^/'" >][^'"]*|)(?:("|'))`)
	reCSSRootURL        = regexp.MustCompile(`(?i)url\(\s*("|'|)/([^/)'"][^)'"]*)\s*("|'|)\)`)
	reSetCookiePath     = regexp.MustCompile(`(?i)(;\s*path=)[^;]*`)
	reSetCookieDomain   = regexp.MustCompile(`(?i);\s*domain=[^;]*`)
)

var portalProxyTransport = &http.Transport{
	DialContext: (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext,
	TLSHandshakeTimeout:   5 * time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
	MaxIdleConns:          64,
	IdleConnTimeout:       60 * time.Second,
	// Only allowlisted internal Homelab targets (e.g. local LuCI / iLO self-signed TLS)
	// are ever reached through this transport.
	TLSClientConfig: &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // internal LAN/iLO self-signed endpoints from allowlisted site.json only
	},
}

func isValidPortalURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return nil, false
	}
	return u, true
}

func isPortalBlocked(site *config.SiteConfig, id, host string) bool {
	if site == nil || site.ControlPlane == nil {
		return false
	}
	idLow := strings.ToLower(strings.TrimSpace(id))
	hostLow := strings.ToLower(strings.TrimSpace(host))
	for _, b := range site.ControlPlane.BlockedHosts {
		bl := strings.ToLower(strings.TrimSpace(b))
		if bl == "" {
			continue
		}
		if bl == idLow || bl == hostLow {
			return true
		}
	}
	return false
}

func inferPortalIcon(group, osKind string, tags []string, rawURL string) string {
	hay := strings.ToLower(group + " " + osKind + " " + strings.Join(tags, " ") + " " + rawURL)
	switch {
	case strings.Contains(hay, "nas") || strings.Contains(hay, ":5666") || strings.Contains(hay, ":5055"):
		return "nas"
	case strings.Contains(hay, "openwrt") || strings.Contains(hay, "router") || strings.Contains(hay, "ap") || strings.Contains(hay, "路由"):
		return "router"
	case strings.Contains(hay, "gatus") || strings.Contains(hay, "grafana") || strings.Contains(hay, "monitor") || strings.Contains(hay, "lancedb") || strings.Contains(hay, "ilo"):
		return "monitor"
	case strings.Contains(hay, "k3s") || strings.Contains(hay, "docker") || strings.Contains(hay, "longhorn") || strings.Contains(hay, "gitea"):
		return "k3s"
	default:
		return "app"
	}
}

func inferEmbedMode(rawURL, osKind string, tags []string) string {
	// Only trusted HTTPS origins (e.g. Tailscale Serve https://*.ts.net) can be embedded directly
	// inside an HTTPS HomelabOS shell without Mixed Content blocking.
	low := strings.ToLower(rawURL)
	if strings.HasPrefix(low, "https://") && strings.Contains(low, ".ts.net") {
		return "direct"
	}
	_ = osKind
	_ = tags
	return "proxy"
}

func detectLocalGatewayLuCI(site *config.SiteConfig) (string, bool) {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:80", 120*time.Millisecond)
	if err != nil {
		return "", false
	}
	_ = conn.Close()
	if site != nil && strings.TrimSpace(site.GatewayIP) != "" {
		return "http://" + strings.TrimSpace(site.GatewayIP) + "/", true
	}
	return "http://127.0.0.1/", true
}

func normalizedPortalURL(raw string) string {
	u, ok := isValidPortalURL(raw)
	if !ok {
		return strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
	}
	host := strings.ToLower(u.Host)
	if (u.Scheme == "http" && strings.HasSuffix(host, ":80")) || (u.Scheme == "https" && strings.HasSuffix(host, ":443")) {
		host = host[:strings.LastIndexByte(host, ':')]
	}
	return strings.ToLower(u.Scheme) + "://" + host + strings.TrimRight(u.Path, "/")
}

func resolveLocalGatewayID(site *config.SiteConfig) string {
	if site != nil {
		for _, n := range site.FleetNodes {
			if isLocalGatewayNode(site, n) && strings.TrimSpace(n.ID) != "" {
				return strings.ToLower(strings.TrimSpace(n.ID))
			}
		}
		if seg := trailingHostSegment(site.HostName); seg != "" {
			return seg
		}
	}
	return "gateway"
}

func (h servicesRoutes) resolvePortalApps() []PortalAppItem {
	a := h.a
	site := a.siteConfig()
	if site == nil {
		site = config.Default()
	}

	onlineByID := map[string]bool{}
	a.cache.mu.RLock()
	for _, fn := range a.cache.fleetNodes {
		onlineByID[fn.ID] = fn.Online
	}
	a.cache.mu.RUnlock()

	gwID := resolveLocalGatewayID(site)
	gwIP := strings.TrimSpace(site.GatewayIP)
	fleetByID := make(map[string]config.FleetNodeConfig, len(site.FleetNodes))
	fleetByHost := make(map[string]config.FleetNodeConfig, len(site.FleetNodes))
	for _, n := range site.FleetNodes {
		nid := strings.ToLower(strings.TrimSpace(n.ID))
		if nid == "" {
			continue
		}
		fleetByID[nid] = n
		if nh := strings.ToLower(strings.TrimSpace(n.Host)); nh != "" {
			if _, exists := fleetByHost[nh]; !exists {
				fleetByHost[nh] = n
			}
		}
	}

	seen := map[string]bool{}
	seenURL := map[string]bool{}
	items := make([]PortalAppItem, 0, len(site.FleetNodes)+len(site.PortalApps)+2)

	// 1. Local gateway LuCI (auto-detected on OpenWrt loopback :80)
	if directLuci, ok := detectLocalGatewayLuCI(site); ok {
		gwLabel := strings.TrimSpace(site.RouterLabel)
		if gwLabel == "" {
			gwLabel = "主网关 LuCI"
		} else {
			gwLabel = gwLabel + " LuCI"
		}
		items = append(items, PortalAppItem{
			ID:              "gateway-luci",
			HostID:          gwID,
			Name:            gwLabel,
			Role:            "OpenWrt LuCI",
			Group:           "router",
			Icon:            "router",
			Online:          true,
			PowerMode:       "always-on",
			Host:            "127.0.0.1",
			ProxyPath:       "/embed/gateway-luci/",
			DirectURL:       directLuci,
			RecommendedMode: "proxy",
			Tags:            []string{"router", "openwrt", "luci"},
		})
		seen["gateway-luci"] = true
		seenURL[normalizedPortalURL(directLuci)] = true
	}

	// 2. Explicit site.json portalApps (takes precedence for custom K3s/AdGuard/NAS web portals)
	for _, pa := range site.PortalApps {
		id := strings.TrimSpace(pa.ID)
		if id == "" || !rePortalID.MatchString(id) || seen[id] {
			continue
		}
		u, ok := isValidPortalURL(pa.URL)
		if !ok || isPortalBlocked(site, id, u.Hostname()) {
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(pa.EmbedMode))
		if mode != "direct" && mode != "proxy" {
			mode = inferEmbedMode(pa.URL, "", nil)
		}
		grp := strings.TrimSpace(pa.Group)
		if grp == "" {
			grp = "services"
		}
		icon := strings.TrimSpace(pa.Icon)
		if icon == "" {
			icon = inferPortalIcon(grp, "", nil, pa.URL)
		}
		hostID := ""
		idLow := strings.ToLower(id)
		hostLow := strings.ToLower(u.Hostname())
		if fn, ok := fleetByID[idLow]; ok {
			hostID = strings.ToLower(strings.TrimSpace(fn.ID))
		} else if hostLow == "127.0.0.1" || hostLow == "localhost" || (gwIP != "" && strings.EqualFold(hostLow, gwIP)) {
			hostID = gwID
		} else if fn, ok := fleetByHost[hostLow]; ok && strings.EqualFold(strings.TrimSpace(fn.Group), grp) {
			hostID = strings.ToLower(strings.TrimSpace(fn.ID))
		}
		items = append(items, PortalAppItem{
			ID:              id,
			HostID:          hostID,
			Name:            strings.TrimSpace(pa.Name),
			Role:            strings.TrimSpace(pa.Role),
			Group:           grp,
			Icon:            icon,
			Online:          true,
			PowerMode:       "always-on",
			Host:            u.Hostname(),
			ProxyPath:       "/embed/" + id + "/",
			DirectURL:       strings.TrimSpace(pa.URL),
			RecommendedMode: mode,
		})
		seen[id] = true
		seenURL[normalizedPortalURL(pa.URL)] = true
	}

	// 3. Auto-discover from fleetNodes that expose a webUrl (or http(s) url)
	items = appendFleetNodePortalApps(items, site, onlineByID, seen, seenURL)
	return items
}

func appendFleetNodePortalApps(
	items []PortalAppItem,
	site *config.SiteConfig,
	onlineByID map[string]bool,
	seen map[string]bool,
	seenURL map[string]bool,
) []PortalAppItem {
	for _, n := range site.FleetNodes {
		id := strings.TrimSpace(n.ID)
		if id == "" || !rePortalID.MatchString(id) || seen[id] {
			continue
		}
		rawURL := strings.TrimSpace(n.WebURL)
		if rawURL == "" {
			rawURL = strings.TrimSpace(n.URL)
		}
		u, ok := isValidPortalURL(rawURL)
		if !ok || isPortalBlocked(site, id, u.Hostname()) || isPortalBlocked(site, id, n.Host) {
			continue
		}
		if seenURL[normalizedPortalURL(rawURL)] || strings.HasSuffix(strings.ToLower(u.Path), "/health") {
			continue
		}
		grp := strings.TrimSpace(n.Group)
		if grp == "" {
			grp = "other"
		}
		pm := strings.TrimSpace(n.PowerMode)
		if pm == "" {
			pm = "always-on"
		}
		online := true
		if v, exists := onlineByID[id]; exists {
			online = v
		}
		items = append(items, PortalAppItem{
			ID:              id,
			HostID:          strings.ToLower(id),
			Name:            strings.TrimSpace(n.Name),
			Role:            strings.TrimSpace(n.Role),
			Group:           grp,
			Icon:            inferPortalIcon(grp, n.OS, n.Tags, rawURL),
			Online:          online,
			PowerMode:       pm,
			Host:            u.Hostname(),
			ProxyPath:       "/embed/" + id + "/",
			DirectURL:       rawURL,
			RecommendedMode: inferEmbedMode(rawURL, n.OS, n.Tags),
			Tags:            n.Tags,
		})
		seen[id] = true
		seenURL[normalizedPortalURL(rawURL)] = true
	}
	return items
}

func (h servicesRoutes) lookupPortalTarget(id string) (*url.URL, bool) {
	if !rePortalID.MatchString(id) {
		return nil, false
	}
	for _, item := range h.resolvePortalApps() {
		if item.ID == id {
			// For local gateway-luci, always dial loopback so it works regardless of LAN IP change.
			raw := item.DirectURL
			if id == "gateway-luci" {
				raw = "http://127.0.0.1:80/"
			}
			return isValidPortalURL(raw)
		}
	}
	return nil, false
}

func stripFrameAncestorsCSP(csp string) string {
	cleaned := reCSPFrameAncestors.ReplaceAllString(csp, "")
	cleaned = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cleaned), ";"))
	return cleaned
}

func rewritePortalLocation(loc string, target *url.URL, prefix string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return loc
	}
	if strings.HasPrefix(loc, prefix) {
		return loc
	}
	if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") {
		return strings.TrimRight(prefix, "/") + loc
	}
	if u, err := url.Parse(loc); err == nil && strings.EqualFold(u.Host, target.Host) {
		path := u.EscapedPath()
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		out := strings.TrimRight(prefix, "/") + path
		if u.RawQuery != "" {
			out += "?" + u.RawQuery
		}
		if u.Fragment != "" {
			out += "#" + u.Fragment
		}
		return out
	}
	return loc
}

func rewritePortalSetCookie(raw string, prefix string) string {
	c := reSetCookieDomain.ReplaceAllString(raw, "")
	if reSetCookiePath.MatchString(c) {
		c = reSetCookiePath.ReplaceAllString(c, "${1}"+prefix)
	} else {
		c += "; Path=" + prefix
	}
	// Persist internal router/AdGuard/console session cookies up to Chromium's 400-day cap
	// so signing in once keeps the portal workspace logged in across browser restarts.
	low := strings.ToLower(c)
	isAuthCookie := strings.HasPrefix(low, "sysauth") || strings.HasPrefix(low, "agh_session=") || strings.HasPrefix(low, "cookie=")
	isClearing := strings.Contains(low, "=;") || strings.HasSuffix(low, "=") || strings.Contains(low, "max-age=0")
	if isAuthCookie && !isClearing {
		if !strings.Contains(low, "max-age=") && !strings.Contains(low, "expires=") {
			c += "; Max-Age=34560000; SameSite=Lax"
		}
	}
	return c
}

func buildPortalSPAShim(prefix string) string {
	cleanPrefix := strings.TrimRight(prefix, "/")
	// Inline lightweight same-origin shim for embedded Homelab web UIs:
	// rewrites root-anchored fetch/XHR/EventSource/WebSocket calls under /embed/<id>.
	return `<script>(function(){var P="` + cleanPrefix + `";` +
		`function rw(u){if(typeof u!=="string")return u;` +
		`if(u.indexOf(P+"/")===0||u===P)return u;` +
		`if(u.charAt(0)==="/"&&u.charAt(1)!=="/")return P+u;` +
		`try{var x=new URL(u,location.origin);if((x.protocol==="ws:"||x.protocol==="wss:"||x.origin===location.origin)&&x.host===location.host&&x.pathname.indexOf(P+"/")!==0&&x.pathname!==P){return x.protocol+"//"+x.host+P+x.pathname+x.search+x.hash;}}catch(e){}return u;}` +
		`var of=window.fetch;if(of){window.fetch=function(i,n){if(typeof i==="string"){i=rw(i);}else if(i&&typeof i==="object"&&typeof i.url==="string"){var nu=rw(i.url);if(nu!==i.url)i=new Request(nu,i);}return of.call(this,i,n);};}` +
		`var ox=XMLHttpRequest.prototype.open;XMLHttpRequest.prototype.open=function(m,u){var a=Array.prototype.slice.call(arguments);a[1]=rw(u);return ox.apply(this,a);};` +
		`var ow=window.WebSocket;if(ow){window.WebSocket=function(u,p){return p!==undefined?new ow(rw(u),p):new ow(rw(u));};window.WebSocket.prototype=ow.prototype;window.WebSocket.CONNECTING=ow.CONNECTING;window.WebSocket.OPEN=ow.OPEN;window.WebSocket.CLOSING=ow.CLOSING;window.WebSocket.CLOSED=ow.CLOSED;}` +
		`var oe=window.EventSource;if(oe){window.EventSource=function(u,c){return new oe(rw(u),c);};window.EventSource.prototype=oe.prototype;}` +
		`})();</script>`
}

func rewritePortalHTML(body []byte, prefix string) []byte {
	s := string(body)
	cleanPrefix := strings.TrimRight(prefix, "/")

	// Rewrite root-anchored HTML attributes (href="/...", src="/...", action="/...")
	s = reAttrRootPath.ReplaceAllStringFunc(s, func(match string) string {
		m := reAttrRootPath.FindStringSubmatch(match)
		if len(m) < 5 {
			return match
		}
		attr, q1, rest, q2 := m[1], m[2], m[3], m[4]
		if q1 != q2 {
			return match
		}
		if strings.HasPrefix("/"+rest, prefix) {
			return match
		}
		return attr + "=" + q1 + cleanPrefix + "/" + rest + q2
	})

	// Rewrite common LuCI / OpenWrt root-anchored JS/template paths inside inline scripts
	for _, rootSeg := range []string{"/cgi-bin/", "/luci-static/"} {
		for _, q := range []string{`"`, `'`} {
			needle := q + rootSeg
			repl := q + cleanPrefix + rootSeg
			s = strings.ReplaceAll(s, needle, repl)
			s = strings.ReplaceAll(s, q+cleanPrefix+cleanPrefix+rootSeg, repl)
		}
	}

	// Inject <base href="/embed/<id>/"> and same-origin fetch/XHR/WS shim right after <head>
	inject := ""
	if !strings.Contains(strings.ToLower(s), "<base ") {
		inject += `<base href="` + prefix + `">`
	}
	inject += buildPortalSPAShim(prefix)
	if loc := reHTMLHeadOpen.FindStringIndex(s); loc != nil {
		s = s[:loc[1]] + inject + s[loc[1]:]
	} else {
		s = inject + s
	}
	return []byte(s)
}

func rewritePortalAsset(body []byte, prefix string) []byte {
	s := string(body)
	cleanPrefix := strings.TrimRight(prefix, "/")
	s = reCSSRootURL.ReplaceAllStringFunc(s, func(match string) string {
		m := reCSSRootURL.FindStringSubmatch(match)
		if len(m) < 4 {
			return match
		}
		q1, rest, q2 := m[1], m[2], m[3]
		if strings.HasPrefix("/"+rest, prefix) {
			return match
		}
		return "url(" + q1 + cleanPrefix + "/" + rest + q2 + ")"
	})
	for _, rootSeg := range []string{"/cgi-bin/", "/luci-static/"} {
		for _, q := range []string{`"`, `'`} {
			needle := q + rootSeg
			repl := q + cleanPrefix + rootSeg
			s = strings.ReplaceAll(s, needle, repl)
			s = strings.ReplaceAll(s, q+cleanPrefix+cleanPrefix+rootSeg, repl)
		}
	}
	return []byte(s)
}

func isWebSocketRequest(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket")
}

func (h servicesRoutes) handleV2PortalApps(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	apps := h.resolvePortalApps()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"apps":  apps,
		"total": len(apps),
	})
}

func (h servicesRoutes) handleEmbedProxy(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/embed/")
	if trimmed == "" {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "missing portal app id")
		return
	}
	var id, rest string
	if slash := strings.IndexByte(trimmed, '/'); slash >= 0 {
		id = trimmed[:slash]
		rest = trimmed[slash:]
	} else {
		// Redirect /embed/<id> -> /embed/<id>/ so relative paths inside embedded apps resolve cleanly.
		id = trimmed
		if _, ok := h.lookupPortalTarget(id); !ok {
			writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "unknown portal target")
			return
		}
		dest := "/embed/" + id + "/"
		if r.URL.RawQuery != "" {
			dest += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, dest, http.StatusTemporaryRedirect)
		return
	}

	target, ok := h.lookupPortalTarget(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "unknown or blocked portal target")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && h.a != nil {
		h.a.recordAudit("portal", "info", "portal "+r.Method+" "+id, map[string]string{
			"portalId": id,
			"method":   r.Method,
			"path":     rest,
		})
	}

	prefix := "/embed/" + id + "/"
	ws := isWebSocketRequest(r)

	proxy := &httputil.ReverseProxy{
		Transport: portalProxyTransport,
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host

			basePath := strings.TrimRight(target.Path, "/")
			if rest == "" || rest == "/" {
				if basePath != "" {
					req.URL.Path = basePath + "/"
				} else {
					req.URL.Path = "/"
				}
			} else {
				if basePath != "" && !strings.HasPrefix(rest, basePath+"/") && rest != basePath {
					req.URL.Path = basePath + rest
				} else {
					req.URL.Path = rest
				}
			}
			req.URL.RawPath = ""
			if !ws {
				// Ask upstream for uncompressed body so HTML/CSS/JS path rewriting is clean & zero-overhead.
				req.Header.Set("Accept-Encoding", "identity")
			}
			// Keep Origin aligned with target so upstream CSRF/WebSocket origin checks accept same-origin proxied sessions.
			if req.Header.Get("Origin") != "" {
				req.Header.Set("Origin", target.Scheme+"://"+target.Host)
			}
			if ref := req.Header.Get("Referer"); ref != "" {
				if ru, err := url.Parse(ref); err == nil && strings.HasPrefix(ru.Path, prefix) {
					sub := strings.TrimPrefix(ru.Path, strings.TrimRight(prefix, "/"))
					req.Header.Set("Referer", target.Scheme+"://"+target.Host+sub)
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// Allow framing inside HomelabOS same-origin workspace for our own allowlisted internal systems.
			resp.Header.Del("X-Frame-Options")
			resp.Header.Del("Frame-Options")
			if csp := resp.Header.Get("Content-Security-Policy"); csp != "" {
				if cleaned := stripFrameAncestorsCSP(csp); cleaned != "" {
					resp.Header.Set("Content-Security-Policy", cleaned)
				} else {
					resp.Header.Del("Content-Security-Policy")
				}
			}

			if loc := resp.Header.Get("Location"); loc != "" {
				resp.Header.Set("Location", rewritePortalLocation(loc, target, prefix))
			}

			if cookies := resp.Header.Values("Set-Cookie"); len(cookies) > 0 {
				resp.Header.Del("Set-Cookie")
				for _, ck := range cookies {
					resp.Header.Add("Set-Cookie", rewritePortalSetCookie(ck, prefix))
				}
			}

			if ws || resp.Body == nil || resp.Header.Get("Content-Encoding") != "" {
				return nil
			}
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			isHTML := strings.Contains(ct, "text/html")
			isAsset := strings.Contains(ct, "text/css") || strings.Contains(ct, "javascript")
			if !isHTML && !isAsset {
				return nil
			}
			if resp.ContentLength > maxPortalRewriteBytes {
				return nil
			}
			raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPortalRewriteBytes+1))
			_ = resp.Body.Close()
			if err != nil {
				return err
			}
			if int64(len(raw)) > maxPortalRewriteBytes {
				resp.Body = io.NopCloser(bytes.NewReader(raw))
				return nil
			}
			var out []byte
			if isHTML {
				out = rewritePortalHTML(raw, prefix)
			} else {
				out = rewritePortalAsset(raw, prefix)
			}
			resp.Body = io.NopCloser(bytes.NewReader(out))
			resp.ContentLength = int64(len(out))
			resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
			resp.Header.Del("Transfer-Encoding")
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			writeAPIError(rw, http.StatusBadGateway, httpx.CodeBadGateway, "目标系统暂不可达："+err.Error())
		},
	}

	proxy.ServeHTTP(w, r)
}
