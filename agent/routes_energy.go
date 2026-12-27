package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/energy"
	"homelab-agent/internal/httpx"
)

var globalEnergyStore = energy.NewStore()

func ensureEnergySamplerStarted(a *Agent) {
	if a == nil || a.life.ctx == nil {
		return
	}
	if !globalEnergyStore.MarkSamplerStarted() {
		return
	}
	a.life.workers.Add(1)
	go func() {
		defer recoverTask("energy.sampler")
		defer a.life.workers.Done()
		tk := time.NewTicker(energy.SampleInterval)
		defer tk.Stop()
		for {
			select {
			case <-a.life.ctx.Done():
				return
			case <-tk.C:
				wsURL, _, _, _ := energy.EffectiveConfig(a.siteConfig())
				if wsURL == "" {
					continue
				}
				sCtx, cancel := context.WithTimeout(a.life.ctx, energy.WSDialTimeout+energy.BurstMaxWait)
				_ = globalEnergyStore.Fetch(sCtx, a.siteConfig(), a.life.cfg.DataDir, true)
				cancel()
			}
		}
	}()
}

func buildEnergyPayload(ctx context.Context, a *Agent, refresh bool) energy.FleetResponse {
	wsURL, _, _, _ := energy.EffectiveConfig(a.siteConfig())
	if wsURL != "" {
		ensureEnergySamplerStarted(a)
	}
	return globalEnergyStore.Fetch(ctx, a.siteConfig(), a.life.cfg.DataDir, refresh)
}

func (h servicesRoutes) handleV2Energy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	refresh := q.Get("refresh") == "1" || strings.EqualFold(q.Get("refresh"), "true")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildEnergyPayload(r.Context(), h.a, refresh))
}

func persistSiteEnergyConfig(dataDir string, tariff *float64, aliases map[string]string) (float64, map[string]string, error) {
	discoveryStoreMu.Lock()
	defer discoveryStoreMu.Unlock()
	sitePath := filepath.Join(strings.TrimSpace(dataDir), "site.json")
	doc := make(map[string]any)
	if raw, err := os.ReadFile(sitePath); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return 0, nil, err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return 0, nil, err
	}
	energyMap, _ := doc["energy"].(map[string]any)
	if energyMap == nil {
		energyMap = make(map[string]any)
	}
	effTariff := energy.DefaultTariff
	if v, ok := energyMap["tariffRmbPerKwh"].(float64); ok && v > 0 {
		effTariff = v
	}
	if tariff != nil {
		effTariff = round2(*tariff)
		energyMap["tariffRmbPerKwh"] = effTariff
	}
	effAliases := make(map[string]string)
	if existing, ok := energyMap["plugAliases"].(map[string]any); ok {
		for k, v := range existing {
			if s, ok := v.(string); ok && strings.TrimSpace(k) != "" && strings.TrimSpace(s) != "" {
				effAliases[strings.TrimSpace(k)] = strings.TrimSpace(s)
			}
		}
	}
	for k, v := range aliases {
		nk, nv := strings.TrimSpace(k), strings.TrimSpace(v)
		if nk == "" {
			continue
		}
		if nv == "" {
			delete(effAliases, nk)
		} else {
			effAliases[nk] = nv
		}
	}
	energyMap["plugAliases"] = effAliases
	doc["energy"] = energyMap
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, nil, err
	}
	if err := atomicWriteFile(sitePath, encoded, 0o600); err != nil {
		return 0, nil, err
	}
	return effTariff, effAliases, nil
}

func (h servicesRoutes) handleV2EnergyConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		TariffRmbPerKwh *float64          `json:"tariffRmbPerKwh"`
		PlugAliases     map[string]string `json:"plugAliases"`
	}
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid energy config JSON")
		return
	}
	if req.TariffRmbPerKwh != nil {
		v := *req.TariffRmbPerKwh
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.01 || v > 20.0 {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "tariffRmbPerKwh must be between 0.01 and 20")
			return
		}
	}
	for k, v := range req.PlugAliases {
		nk, nv := strings.TrimSpace(k), strings.TrimSpace(v)
		if nk == "" || len(nk) > 64 {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "plug id must be 1-64 characters")
			return
		}
		if utf8.RuneCountInString(nv) > 48 {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "plug alias must be <= 48 characters")
			return
		}
	}
	site := h.a.siteConfig()
	if site.IsCorrupt() {
		writeAPIError(w, http.StatusConflict, httpx.CodeConflict, "site.json is corrupt; refusing write")
		return
	}
	effTariff, effAliases, err := persistSiteEnergyConfig(h.a.life.cfg.DataDir, req.TariffRmbPerKwh, req.PlugAliases)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "failed to persist energy config")
		return
	}
	reloaded := config.Load(h.a.life.cfg.DataDir)
	if !reloaded.IsCorrupt() {
		h.a.reloadSiteConfig(reloaded)
	}
	globalEnergyStore.InvalidateCache()
	h.a.recordAudit("energy", "info", "energy tariff or plug aliases updated", map[string]string{
		"actor":  actor.Label,
		"tariff": fmt.Sprintf("%.2f", effTariff),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":              true,
		"tariffRmbPerKwh": effTariff,
		"plugAliases":     effAliases,
	})
}
