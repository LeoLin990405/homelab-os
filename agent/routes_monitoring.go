package main

import (
	"homelab-agent/internal/httpx"
	"log"
	"net/http"
	"strconv"
	"strings"
)

type monitoringRoutes struct{ a *Agent }

func (h monitoringRoutes) register(mux *http.ServeMux) {
	a := h.a
	mux.HandleFunc("/api/v1/ip-vendors", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		vendors, scanning, lastScan := a.sub.ipVendors.Snapshot()
		writeJSON(w, map[string]any{
			"ok":       true,
			"count":    len(vendors),
			"scanning": scanning,
			"lastScan": lastScan,
			"vendors":  vendors,
		})
	})

	mux.HandleFunc("/api/v1/ip-vendors/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		a.sub.ipVendors.TriggerScan()
		writeJSON(w, map[string]any{"ok": true, "accepted": true})
	})

	// ==================== PROXY AUTOPILOT ====================
	mux.HandleFunc("/api/v1/autopilot/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, a.sub.autopilot.Snapshot())
	})

	mux.HandleFunc("/api/v1/autopilot/mode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Mode string `json:"mode"`
		}
		if err := decodeJSONBody(w, r, &body, 4096); err != nil {
			writeDecodeJSONError(w, err, "bad json")
			return
		}
		mode := strings.TrimSpace(body.Mode)
		if err := a.sub.autopilot.SetMode(mode); err != nil {
			if strings.Contains(err.Error(), "persist") {
				log.Printf("autopilot: persist mode %q failed: %v", mode, err)
				writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存代理自动切换模式失败")
			} else {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效的代理自动切换模式")
			}
			return
		}
		a.recordAudit("operation", "notice", "变更代理自动切换模式为 "+mode, map[string]string{
			"mode": mode, "client": requestClientIP(r),
		})
		writeJSON(w, a.sub.autopilot.Snapshot())
	})

	mux.HandleFunc("/api/v1/autopilot/probe", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		a.sub.autopilot.TriggerProbeNow()
		writeJSON(w, map[string]any{"ok": true, "accepted": true})
	})

	mux.HandleFunc("/api/v1/autopilot/lane-lock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Lane   string `json:"lane"`
			Locked bool   `json:"locked"`
		}
		if err := decodeJSONBody(w, r, &body, 4096); err != nil {
			writeDecodeJSONError(w, err, "bad json")
			return
		}
		lane := strings.TrimSpace(body.Lane)
		if err := a.sub.autopilot.SetLaneLock(lane, body.Locked); err != nil {
			if strings.Contains(err.Error(), "persist") {
				log.Printf("autopilot: persist lane lock %q failed: %v", lane, err)
				writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存线路锁定状态失败")
			} else {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效的代理线路标识")
			}
			return
		}
		lockAction := "解锁"
		if body.Locked {
			lockAction = "锁定"
		}
		a.recordAudit("operation", "notice", lockAction+"代理自动切换线路 "+lane, map[string]string{
			"lane": lane, "locked": strconv.FormatBool(body.Locked), "client": requestClientIP(r),
		})
		writeJSON(w, a.sub.autopilot.Snapshot())
	})
}
