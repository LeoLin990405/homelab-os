package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

type nasHTTPProbeDef struct {
	Profile string
	Name    string
	URL     string
}

func parseNASProbeDefs(raw string) []nasHTTPProbeDef {
	var out []nasHTTPProbeDef
	for _, entry := range strings.Split(raw, ",") {
		parts := strings.SplitN(strings.TrimSpace(entry), "|", 3)
		if len(parts) != 3 {
			continue
		}
		p, name, u := strings.ToLower(strings.TrimSpace(parts[0])), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if p != "" && name != "" && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
			out = append(out, nasHTTPProbeDef{Profile: p, Name: name, URL: u})
		}
	}
	return out
}

func enrichNASDiskHealth(ctx context.Context, profile string, profiles []string, disks []model.SpokeNASDisk) {
	if len(disks) == 0 {
		return
	}
	limit := min(len(disks), 8)
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i := 0; i < limit; i++ {
		if strings.TrimSpace(disks[i].Name) == "" {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer recoverTask("nas.smart")
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			hCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			raw, err := runFnosJSON(hCtx, profile, profiles, "storage", "health", disks[idx].Name)
			if err != nil {
				return
			}
			var doc struct {
				DiskHealth []struct {
					Temperature     float64 `json:"temperature"`
					PowerOnTime     int     `json:"powerOnTime"`
					PowerCycleCount int     `json:"powerCycleCount"`
					SmartStatus     struct {
						Passed *bool `json:"passed"`
					} `json:"smartStatus"`
				} `json:"diskHealth"`
			}
			if json.Unmarshal(raw, &doc) != nil || len(doc.DiskHealth) == 0 {
				return
			}
			dh := doc.DiskHealth[0]
			if dh.Temperature > 0 {
				disks[idx].TempC = ptrF(round1(dh.Temperature))
			}
			if dh.PowerOnTime > 0 {
				v := dh.PowerOnTime
				disks[idx].PowerOnHours = &v
			}
			if dh.PowerCycleCount > 0 {
				v := dh.PowerCycleCount
				disks[idx].PowerCycles = &v
			}
			if dh.SmartStatus.Passed != nil {
				if *dh.SmartStatus.Passed {
					disks[idx].Health = "PASSED"
				} else {
					disks[idx].Health = "FAILED"
				}
			}
		}(i)
	}
	wg.Wait()
}

var nasProbeClient = &http.Client{Timeout: 3 * time.Second}

func collectNASServiceProbes(ctx context.Context, profile string, containers []model.SpokeNASContainer, defs []nasHTTPProbeDef) []model.SpokeServiceProbe {
	var out []model.SpokeServiceProbe
	for _, d := range defs {
		if !strings.EqualFold(d.Profile, profile) {
			continue
		}
		p := model.SpokeServiceProbe{Name: d.Name, Target: d.URL, Kind: "http"}
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL, nil)
		if err == nil {
			resp, err := nasProbeClient.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
				_ = resp.Body.Close()
				ms := round1(float64(time.Since(start).Milliseconds()))
				p.LatencyMs = &ms
				p.Online = resp.StatusCode >= 200 && resp.StatusCode < 400
				p.Status = fmt.Sprintf("HTTP %d", resp.StatusCode)
			} else {
				p.Status = "unreachable"
			}
		}
		out = append(out, p)
	}

	// Derive key AI memory stack status truthfully from live NAS containers.
	aiMatchers := []struct {
		match string
		label string
	}{
		{"memfw-qdrant", "Qdrant 向量库"},
		{"memfw-ollama", "Ollama 嵌入模型"},
		{"qmd-unified-mcp", "QMD 知识检索 MCP"},
		{"agent-memory-gateway", "Memory Gateway"},
	}
	for _, m := range aiMatchers {
		for _, c := range containers {
			if strings.Contains(strings.ToLower(c.Name), m.match) {
				out = append(out, model.SpokeServiceProbe{
					Name:   m.label,
					Target: c.Name,
					Kind:   "docker",
					Online: strings.EqualFold(c.State, "running"),
					Status: c.State,
				})
				break
			}
		}
	}
	return out
}
