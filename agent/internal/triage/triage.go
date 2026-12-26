package triage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
)

type Finding struct {
	Category string `json:"category"` // "memory" | "storage" | "service"
	Severity string `json:"severity"` // "ok" | "warn" | "critical"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

type Recommendation struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	Reason           string         `json:"reason"`
	Tier             string         `json:"tier"` // "L1" | "L2"
	Action           string         `json:"action"`
	Args             map[string]any `json:"args,omitempty"`
	EstimatedReclaim string         `json:"estimatedReclaim,omitempty"`
}

type InsightContext struct {
	Severity string `json:"severity"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
}

type Response struct {
	Host            string           `json:"host"`
	Engine          string           `json:"engine"` // "llm" | "rules"
	Model           string           `json:"model"`
	GeneratedAt     int64            `json:"generatedAt"`
	Severity        string           `json:"severity"` // "ok" | "warn" | "critical"
	Summary         string           `json:"summary"`
	Findings        []Finding        `json:"findings"`
	Recommendations []Recommendation `json:"recommendations"`
	Memory          map[string]any   `json:"memory,omitempty"`
	Storage         map[string]any   `json:"storage,omitempty"`
}

var allowedRemediationActions = []string{
	"machine.ollama_unload",
	"machine.cache_clean",
	"machine.process_kill",
}

func severityRank(s string) int {
	switch s {
	case "critical":
		return 2
	case "warn":
		return 1
	default:
		return 0
	}
}

func maxSeverity(a, b string) string {
	if severityRank(b) > severityRank(a) {
		return b
	}
	return a
}

func floatField(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	default:
		return 0
	}
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

// EvaluateRules computes a deterministic, safe triage report from live L0 memory/storage telemetry and insights.
func EvaluateRules(host, focus string, mem, stor map[string]any, insights []InsightContext, now time.Time) Response {
	res := Response{
		Host:            host,
		Engine:          "rules",
		Model:           "deterministic-v1",
		GeneratedAt:     now.UnixMilli(),
		Severity:        "ok",
		Findings:        []Finding{},
		Recommendations: []Recommendation{},
		Memory:          mem,
		Storage:         stor,
	}
	if focus == "" || focus == "all" || focus == "memory" {
		evalMemoryRules(host, mem, &res)
	}
	if focus == "" || focus == "all" || focus == "storage" {
		evalStorageRules(host, stor, &res)
	}
	for _, ins := range insights {
		sev := "ok"
		if ins.Severity == "critical" || ins.Severity == "warn" {
			sev = ins.Severity
		}
		cat := "service"
		if ins.Category == "storage" {
			cat = "storage"
		}
		res.Severity = maxSeverity(res.Severity, sev)
		res.Findings = append(res.Findings, Finding{
			Category: cat,
			Severity: sev,
			Title:    ins.Title,
			Detail:   ins.Summary,
		})
	}
	if len(res.Findings) == 0 {
		res.Findings = append(res.Findings, Finding{
			Category: "memory",
			Severity: "ok",
			Title:    "No memory or storage anomalies detected",
			Detail:   fmt.Sprintf("Host %s is operating within normal thresholds", host),
		})
	}
	res.Summary = buildRuleSummary(host, res.Severity, len(res.Findings), len(res.Recommendations))
	return res
}

func evalMemoryRules(host string, mem map[string]any, res *Response) {
	if len(mem) == 0 {
		return
	}
	pressure := strings.ToLower(strField(mem, "pressure"))
	tot := floatField(mem, "totalGb")
	used := floatField(mem, "usedGb")
	avail := floatField(mem, "availGb")
	swapUsed := floatField(mem, "swapUsedGb")
	oom := int(floatField(mem, "oomEvents"))

	if oom > 0 {
		res.Severity = maxSeverity(res.Severity, "critical")
		res.Findings = append(res.Findings, Finding{
			Category: "memory", Severity: "critical",
			Title:  fmt.Sprintf("%d kernel OOM event(s) in last 24h", oom),
			Detail: fmt.Sprintf("RAM %.1f/%.1f GB used (%.1f GB available)", used, tot, avail),
		})
	}
	if pressure == "high" || pressure == "elevated" {
		sev := "warn"
		if pressure == "high" {
			sev = "critical"
		}
		res.Severity = maxSeverity(res.Severity, sev)
		res.Findings = append(res.Findings, Finding{
			Category: "memory", Severity: sev,
			Title:  fmt.Sprintf("Memory pressure is %s", pressure),
			Detail: fmt.Sprintf("Used %.1f / %.1f GB (avail %.1f GB, swap %.1f GB)", used, tot, avail, swapUsed),
		})
	}
	if models, ok := mem["ollamaLoaded"].([]any); ok {
		for _, item := range models {
			mm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			mName := strField(mm, "name")
			mSize := strField(mm, "size")
			if mName == "" || cp.ValidateModelName(mName) != nil {
				continue
			}
			if pressure == "high" || pressure == "elevated" || swapUsed >= 1.5 {
				res.Recommendations = append(res.Recommendations, Recommendation{
					ID:               "unload-" + mName,
					Title:            fmt.Sprintf("Unload Ollama model %s", mName),
					Reason:           fmt.Sprintf("Model occupies %s in RAM/VRAM while memory pressure is %s", mSize, pressure),
					Tier:             "L1",
					Action:           "machine.ollama_unload",
					Args:             map[string]any{"host": host, "model": mName},
					EstimatedReclaim: mSize,
				})
			}
		}
	}
	if procs, ok := mem["topMemProcs"].([]any); ok && (pressure == "high" || pressure == "elevated") {
		for _, item := range procs {
			pm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pid := int(floatField(pm, "pid"))
			name := strField(pm, "name")
			rssMB := floatField(pm, "rssMb")
			if pid <= 1 || rssMB < 2048 || cp.IsCriticalProcessName(name) {
				continue
			}
			res.Recommendations = append(res.Recommendations, Recommendation{
				ID:               fmt.Sprintf("kill-%d", pid),
				Title:            fmt.Sprintf("Terminate high-memory process %s (PID %d)", name, pid),
				Reason:           fmt.Sprintf("Consuming %.0f MB RSS during %s memory pressure", rssMB, pressure),
				Tier:             "L2",
				Action:           "machine.process_kill",
				Args:             map[string]any{"host": host, "pid": pid, "confirm": true},
				EstimatedReclaim: fmt.Sprintf("%.0f MB", rssMB),
			})
			break
		}
	}
}

func evalStorageRules(host string, stor map[string]any, res *Response) {
	if len(stor) == 0 {
		return
	}
	if mounts, ok := stor["mounts"].([]any); ok {
		for _, item := range mounts {
			mm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			pct := floatField(mm, "usedPct")
			if pct < 80 {
				continue
			}
			sev := "warn"
			if pct >= 90 {
				sev = "critical"
			}
			res.Severity = maxSeverity(res.Severity, sev)
			res.Findings = append(res.Findings, Finding{
				Category: "storage", Severity: sev,
				Title:  fmt.Sprintf("Filesystem %s is %.1f%% full", strField(mm, "mount"), pct),
				Detail: fmt.Sprintf("Used %.1f / %.1f GB (%.1f GB free)", floatField(mm, "usedGb"), floatField(mm, "totalGb"), floatField(mm, "availGb")),
			})
		}
	}
	if caches, ok := stor["caches"].([]any); ok {
		for _, item := range caches {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tgt := strField(cm, "target")
			sz := floatField(cm, "sizeMb")
			safeAuto, _ := cm["safeAuto"].(bool)
			if !safeAuto || sz < 100 || cp.ValidateCacheCleanTarget(tgt) != nil {
				continue
			}
			res.Recommendations = append(res.Recommendations, Recommendation{
				ID:               "clean-" + tgt,
				Title:            fmt.Sprintf("Clean %s", strField(cm, "label")),
				Reason:           fmt.Sprintf("Regenerable cache uses %.0f MB (%s)", sz, strField(cm, "note")),
				Tier:             "L1",
				Action:           "machine.cache_clean",
				Args:             map[string]any{"host": host, "target": tgt},
				EstimatedReclaim: fmt.Sprintf("%.0f MB", sz),
			})
		}
	}
}

func buildRuleSummary(host, sev string, findingsCount, recCount int) string {
	switch sev {
	case "critical":
		return fmt.Sprintf("Host %s has critical resource pressure (%d findings, %d safe remediation actions)", host, findingsCount, recCount)
	case "warn":
		return fmt.Sprintf("Host %s shows elevated resource usage (%d findings, %d safe remediation actions)", host, findingsCount, recCount)
	default:
		if recCount > 0 {
			return fmt.Sprintf("Host %s is healthy with %d optional cache cleanup action(s)", host, recCount)
		}
		return fmt.Sprintf("Host %s memory and storage are healthy", host)
	}
}

// EnrichWithLLM optionally upgrades a rule-based triage result via an OpenAI-compatible or Ollama chat endpoint.
// Fails safely back to base on any network, timeout, auth, or JSON schema error.
func EnrichWithLLM(ctx context.Context, aiCfg *config.AIConfig, base Response, client *http.Client) Response {
	if aiCfg == nil || strings.TrimSpace(aiCfg.BaseURL) == "" || strings.TrimSpace(aiCfg.Model) == "" {
		return base
	}
	apiKey := strings.TrimSpace(aiCfg.APIKey)
	if apiKey == "" && strings.TrimSpace(aiCfg.APIKeyEnv) != "" {
		apiKey = strings.TrimSpace(os.Getenv(aiCfg.APIKeyEnv))
	}
	timeoutSec := aiCfg.TimeoutSec
	if timeoutSec <= 0 || timeoutSec > 25 {
		timeoutSec = 15
	}
	tctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	endpoint := strings.TrimRight(aiCfg.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	promptInput, err := json.Marshal(map[string]any{
		"host": base.Host, "memory": base.Memory, "storage": base.Storage,
		"baselineFindings": base.Findings, "baselineRecommendations": base.Recommendations,
	})
	if err != nil {
		return base
	}
	reqBody, err := json.Marshal(map[string]any{
		"model":       aiCfg.Model,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "system", "content": "You are HomelabOS resource triage assistant. Respond ONLY with valid JSON: {\"severity\":\"ok|warn|critical\",\"summary\":\"...\",\"findings\":[{\"category\":\"memory|storage|service\",\"severity\":\"ok|warn|critical\",\"title\":\"...\",\"detail\":\"...\"}],\"recommendations\":[{\"id\":\"...\",\"title\":\"...\",\"reason\":\"...\",\"tier\":\"L1|L2\",\"action\":\"machine.ollama_unload|machine.cache_clean|machine.process_kill\",\"args\":{},\"estimatedReclaim\":\"...\"}]}. Never suggest deleting models or user data."},
			{"role": "user", "content": string(promptInput)},
		},
	})
	if err != nil {
		return base
	}
	req, err := http.NewRequestWithContext(tctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return base
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	if client == nil {
		client = &http.Client{Timeout: time.Duration(timeoutSec+2) * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return base
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return base
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil {
		return base
	}
	parsed, err := parseLLMCompletion(raw, base.Host)
	if err != nil {
		return base
	}
	out := base
	out.Engine = "llm"
	out.Model = aiCfg.Model
	if parsed.Severity != "" {
		out.Severity = parsed.Severity
	}
	if parsed.Summary != "" {
		out.Summary = parsed.Summary
	}
	if len(parsed.Findings) > 0 {
		out.Findings = parsed.Findings
	}
	if len(parsed.Recommendations) > 0 {
		out.Recommendations = parsed.Recommendations
	}
	return out
}

func parseLLMCompletion(raw []byte, expectedHost string) (Response, error) {
	var env struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Choices) == 0 {
		return Response{}, errors.New("invalid llm envelope")
	}
	content := strings.TrimSpace(env.Choices[0].Message.Content)
	if start := strings.IndexByte(content, '{'); start >= 0 {
		content = content[start:]
	}
	if end := strings.LastIndexByte(content, '}'); end >= 0 {
		content = content[:end+1]
	}
	var doc Response
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return Response{}, err
	}
	if doc.Severity != "ok" && doc.Severity != "warn" && doc.Severity != "critical" {
		doc.Severity = ""
	}
	var safeRecs []Recommendation
	for _, rec := range doc.Recommendations {
		if !slices.Contains(allowedRemediationActions, rec.Action) || rec.Args == nil {
			continue
		}
		rec.Args["host"] = expectedHost
		if rec.Action == "machine.cache_clean" {
			if cp.ValidateCacheCleanTarget(strField(rec.Args, "target")) != nil {
				continue
			}
			rec.Tier = "L1"
		} else if rec.Action == "machine.ollama_unload" {
			if cp.ValidateModelName(strField(rec.Args, "model")) != nil {
				continue
			}
			rec.Tier = "L1"
		} else if rec.Action == "machine.process_kill" {
			if int(floatField(rec.Args, "pid")) <= 1 {
				continue
			}
			rec.Args["confirm"] = true
			rec.Tier = "L2"
		}
		safeRecs = append(safeRecs, rec)
	}
	doc.Recommendations = safeRecs
	return doc, nil
}
