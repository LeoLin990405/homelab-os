package main

import (
	"context"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type historyRoutes struct{ a *Agent }

func (h historyRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/speed-history", h.handleSpeedHistory)
	// ==================== REAL CLIENT PING ====================
	mux.HandleFunc("/api/v1/ping", h.handlePing)
}

// Far above any single run; larger values can only be bad input.
const maxSpeedTestBytes = 1 << 40

func (h historyRoutes) handleSpeedHistory(w http.ResponseWriter, r *http.Request) {
	a := h.a
	switch r.Method {
	case http.MethodGet:
		a.ops.mu.Lock()
		list, err := loadSpeedHistoryStrict(a)
		a.ops.mu.Unlock()
		if err != nil {
			log.Printf("speed-history: load failed: %v", err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "读取测速历史失败")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "items": list})
	case http.MethodPost:
		var item SpeedHistoryItem
		if err := decodeJSONBody(w, r, &item, 16*1024); err != nil {
			writeDecodeJSONError(w, err, "bad json")
			return
		}
		if item.Type != "lan" && item.Type != "wan" && item.Type != "proxy" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid type")
			return
		}
		host := strings.ToLower(r.Host)
		if idx := strings.IndexByte(host, ':'); idx != -1 {
			host = host[:idx]
		}
		if strings.HasPrefix(host, "speed.") {
			writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "forbidden on speedtest host")
			return
		}
		if !item.DownSamples.Valid() || !item.UpSamples.Valid() || item.DownMbps < 0 || item.DownMbps > 100000 || item.LatencyMs < 0 || item.LatencyMs > 60000 ||
			item.DownBytes < 0 || item.DownBytes > maxSpeedTestBytes || item.UpBytes < 0 || item.UpBytes > maxSpeedTestBytes {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid metrics")
			return
		}
		if item.PointX < 0 || item.PointX > 12000 || item.PointY < 0 || item.PointY > 15000 {
			item.PointX = 0
			item.PointY = 0
		}
		if len(item.Note) > 200 {
			item.Note = item.Note[:200]
		}
		if len(item.Room) > 60 {
			item.Room = item.Room[:60]
		}
		if len(item.Device) > 60 {
			item.Device = item.Device[:60]
		}
		list, err := a.appendSpeedHistory(item)
		if err != nil {
			log.Printf("speed-history: append failed: %v", err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存测速历史失败")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "items": list})
	case http.MethodDelete:
		host := strings.ToLower(r.Host)
		if idx := strings.IndexByte(host, ':'); idx != -1 {
			host = host[:idx]
		}
		if strings.HasPrefix(host, "speed.") {
			writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "forbidden on speedtest host")
			return
		}
		id := r.URL.Query().Get("id")
		clearAll := r.URL.Query().Get("all") == "1"
		if id == "" && !clearAll {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "specify ?id= or ?all=1")
			return
		}
		a.ops.mu.Lock()
		list, loadErr := loadSpeedHistoryStrict(a)
		if loadErr != nil {
			a.ops.mu.Unlock()
			log.Printf("speed-history: load before delete failed: %v", loadErr)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "读取测速历史失败")
			return
		}
		if clearAll {
			list = []SpeedHistoryItem{}
		} else {
			filtered := make([]SpeedHistoryItem, 0, len(list))
			for _, it := range list {
				if it.ID != id {
					filtered = append(filtered, it)
				}
			}
			list = filtered
		}
		savedList, saveErr := saveSpeedHistory(a, list)
		a.ops.mu.Unlock()
		if saveErr != nil {
			log.Printf("speed-history: save after delete failed: %v", saveErr)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存测速历史失败")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "items": savedList})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}

func (h historyRoutes) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		IP    string `json:"ip"`
		Count int    `json:"count"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	parsedIP := net.ParseIP(strings.TrimSpace(body.IP))
	if parsedIP == nil || parsedIP.To4() == nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid ipv4")
		return
	}
	ipStr := parsedIP.To4().String()
	count := body.Count
	if count <= 0 {
		count = 10
	}
	if count > 20 {
		count = 20
	}
	var samples []float64
	var validSamples []float64
	for i := 0; i < count; i++ {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		out, _ := sysx.Command(ctx, "ping", "-c", "1", "-W", "1", ipStr).CombinedOutput()
		cancel()
		got := -1.0
		for _, line := range strings.Split(string(out), "\n") {
			idx := strings.Index(line, "time=")
			if idx == -1 {
				continue
			}
			rest := line[idx+5:]
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				continue
			}
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				got = round1(v)
				break
			}
		}
		samples = append(samples, got)
		if got >= 0 {
			validSamples = append(validSamples, got)
		}
		if i < count-1 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(120 * time.Millisecond):
			}
		}
	}
	var minMs, maxMs, avgMs float64
	if len(validSamples) > 0 {
		minMs, maxMs = validSamples[0], validSamples[0]
		sum := 0.0
		for _, v := range validSamples {
			if v < minMs {
				minMs = v
			}
			if v > maxMs {
				maxMs = v
			}
			sum += v
		}
		avgMs = round1(sum / float64(len(validSamples)))
	}
	lossPct := round1(float64(count-len(validSamples)) * 100.0 / float64(count))
	writeJSON(w, map[string]any{
		"ok":       true,
		"ip":       ipStr,
		"sent":     count,
		"received": len(validSamples),
		"lossPct":  lossPct,
		"minMs":    minMs,
		"avgMs":    avgMs,
		"maxMs":    maxMs,
		"samples":  samples,
	})
}
