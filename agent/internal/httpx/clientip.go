package httpx

import (
	"net"
	"net/http"
	"strings"
)

// DirectPeerIP extracts and validates the direct TCP peer IP from r.RemoteAddr.
func DirectPeerIP(r *http.Request) (string, net.IP) {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String(), ip
	}
	return "", nil
}

// ClientIPHop returns the canonical validated client IP and whether the request
// arrived directly from loopback without a valid X-Forwarded-For hop.
func ClientIPHop(r *http.Request) (string, bool) {
	peerStr, peerIP := DirectPeerIP(r)
	if peerIP != nil && peerIP.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// Use rightmost valid IP (closest hop appended by trusted local reverse proxy, never client-spoofed leftmost).
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if ip := net.ParseIP(cand); ip != nil {
					return ip.String(), false
				}
			}
		}
		return peerStr, true
	}
	return peerStr, false
}

// ClientIP is the single canonical validated client IP extractor.
func ClientIP(r *http.Request) string {
	ip, _ := ClientIPHop(r)
	return ip
}
