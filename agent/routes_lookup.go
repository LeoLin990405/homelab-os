package main

import (
	"context"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
	"net"
	"net/http"

	"strings"
	"time"
)

type lookupRoutes struct{ a *Agent }

func (h lookupRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/dns/lookup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		domain := strings.TrimSpace(r.URL.Query().Get("domain"))
		if domain == "" || len(domain) > 253 || strings.HasPrefix(domain, "-") || strings.ContainsAny(domain, " \t\r\n;/&|`$<>()\\\"'") {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid domain")
			return
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		out, err := sysx.Command(ctx, "nslookup", domain, "127.0.0.1").CombinedOutput()
		elapsedMs := round1(float64(time.Since(start).Microseconds()) / 1000.0)
		var ips []string
		inAnswer := false
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "Name:") {
				inAnswer = true
				continue
			}
			if inAnswer && strings.HasPrefix(t, "Address") {
				parts := strings.SplitN(t, ":", 2)
				if len(parts) == 2 {
					ip := strings.Fields(strings.TrimSpace(parts[1]))
					if len(ip) > 0 && net.ParseIP(ip[0]) != nil {
						ips = append(ips, ip[0])
					}
				}
			}
		}
		isFakeIP := false
		for _, ip := range ips {
			if strings.HasPrefix(ip, "198.18.") || strings.HasPrefix(ip, "198.19.") {
				isFakeIP = true
			}
		}
		writeJSON(w, map[string]any{
			"ok":        err == nil && len(ips) > 0,
			"domain":    domain,
			"ips":       ips,
			"isFakeIp":  isFakeIP,
			"elapsedMs": elapsedMs,
			"raw":       strings.TrimSpace(string(out)),
		})
	})

	// ==================== NATIVE 3-IN-1 SPEED LAB ====================
}
