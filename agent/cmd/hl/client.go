package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/model"
)

const (
	defaultTimeoutSec = 30
	maxResponseBytes  = 4 << 20
)

// Config holds runtime settings for the hl CLI.
type Config struct {
	HubURL  string
	Token   string
	JSONOut bool
	Timeout time.Duration
}

// SmartInsightAction mirrors the Hub live insight suggested action.
type SmartInsightAction struct {
	Label  string         `json:"label"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

// SmartInsightItem mirrors one item from /api/v2/insights/live.
type SmartInsightItem struct {
	ID       string              `json:"id"`
	Severity string              `json:"severity"`
	Category string              `json:"category"`
	NodeID   string              `json:"nodeId,omitempty"`
	Title    string              `json:"title"`
	Summary  string              `json:"summary"`
	Cause    string              `json:"cause,omitempty"`
	Action   *SmartInsightAction `json:"action,omitempty"`
}

// LiveInsightsResponse mirrors GET /api/v2/insights/live.
type LiveInsightsResponse struct {
	GeneratedAt int64              `json:"generatedAt"`
	HealthScore int                `json:"healthScore"`
	StatusLabel string             `json:"statusLabel"`
	Summary     string             `json:"summary"`
	Items       []SmartInsightItem `json:"items"`
}

// MachinesResponse mirrors GET /api/v2/machines.
type MachinesResponse struct {
	Fleet  mcp.FleetStatusResult `json:"fleet"`
	Spoke  *model.SpokeSnapshot  `json:"spoke,omitempty"`
	Spokes []cp.SpokeInfo        `json:"spokes,omitempty"`
}

// MachinesQuery holds optional filters for GET /api/v2/machines.
type MachinesQuery struct {
	Group      string
	Tag        string
	OnlineOnly bool
	AlertsOnly bool
}

// ActionsResponse mirrors GET /api/v2/actions.
type ActionsResponse struct {
	Spokes  []cp.SpokeInfo    `json:"spokes"`
	Catalog []cp.ActionSpec   `json:"catalog"`
	Recent  []cp.ActionRecord `json:"recent"`
}

// FleetHistorySample mirrors one sample from /api/v2/fleet/history.
type FleetHistorySample struct {
	At        int64    `json:"at"`
	Online    bool     `json:"online"`
	TempC     *float64 `json:"tempC,omitempty"`
	Load1     *float64 `json:"load1,omitempty"`
	MemPct    *float64 `json:"memPct,omitempty"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

// FleetHistoryResponse mirrors GET /api/v2/fleet/history.
type FleetHistoryResponse struct {
	WindowHours int                             `json:"windowHours"`
	StepSec     int                             `json:"stepSec"`
	Nodes       map[string][]FleetHistorySample `json:"nodes"`
}

func defaultEnvFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "homelab-os", "mcp.env")
}

func readEnvFileValue(path, key string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	prefix := key + "="
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if strings.HasPrefix(s, "export ") {
			s = strings.TrimSpace(strings.TrimPrefix(s, "export "))
		}
		if strings.HasPrefix(s, prefix) {
			val := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			return strings.Trim(val, `"'`)
		}
	}
	return ""
}

func stripMCPSuffix(raw string) string {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	s = strings.TrimSuffix(s, "/mcp")
	return strings.TrimRight(s, "/")
}

func loadConfig(hubFlag string, timeoutSec int, jsonOut bool, envFile string) (Config, error) {
	if strings.TrimSpace(envFile) == "" {
		envFile = defaultEnvFilePath()
	}

	hub := strings.TrimSpace(hubFlag)
	if hub == "" {
		hub = strings.TrimSpace(os.Getenv("HOMELAB_HUB_URL"))
	}
	if hub == "" {
		hub = readEnvFileValue(envFile, "HOMELAB_HUB_URL")
	}
	if hub == "" {
		mcpURL := strings.TrimSpace(os.Getenv("HOMELAB_MCP_URL"))
		if mcpURL == "" {
			mcpURL = readEnvFileValue(envFile, "HOMELAB_MCP_URL")
		}
		hub = stripMCPSuffix(mcpURL)
	}
	hub = strings.TrimRight(hub, "/")

	tok := strings.TrimSpace(os.Getenv("HOMELAB_API_TOKEN"))
	if tok == "" {
		tok = readEnvFileValue(envFile, "HOMELAB_API_TOKEN")
	}

	if hub == "" {
		return Config{}, errors.New("missing Hub URL: set --hub, HOMELAB_HUB_URL, or HOMELAB_MCP_URL (env or ~/.config/homelab-os/mcp.env)")
	}
	if tok == "" {
		return Config{}, errors.New("missing API token: set HOMELAB_API_TOKEN (env or ~/.config/homelab-os/mcp.env)")
	}

	if timeoutSec <= 0 {
		timeoutSec = defaultTimeoutSec
	}
	return Config{
		HubURL:  hub,
		Token:   tok,
		JSONOut: jsonOut,
		Timeout: time.Duration(timeoutSec) * time.Second,
	}, nil
}

// Client talks exclusively to the HomelabOS Hub REST APIs.
type Client struct {
	cfg  Config
	http *http.Client
}

// NewClient constructs an authenticated Hub REST client.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any) (json.RawMessage, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.cfg.HubURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hub request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read hub response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("hub HTTP %d: %s", resp.StatusCode, extractAPIError(raw))
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("decode hub response: %w", err)
		}
	}
	return json.RawMessage(raw), nil
}

func extractAPIError(raw []byte) string {
	var doc struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &doc); err == nil {
		if strings.TrimSpace(doc.Message) != "" {
			return strings.TrimSpace(doc.Message)
		}
		if strings.TrimSpace(doc.Error) != "" {
			return strings.TrimSpace(doc.Error)
		}
	}
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 240 {
		msg = msg[:240]
	}
	if msg == "" {
		return "unknown error"
	}
	return msg
}

func (c *Client) GetInsightsLive(ctx context.Context) (LiveInsightsResponse, json.RawMessage, error) {
	var res LiveInsightsResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/insights/live", nil, &res)
	return res, raw, err
}

func (c *Client) GetMachines(ctx context.Context, q MachinesQuery) (MachinesResponse, json.RawMessage, error) {
	params := url.Values{}
	if strings.TrimSpace(q.Group) != "" {
		params.Set("group", strings.TrimSpace(q.Group))
	}
	if strings.TrimSpace(q.Tag) != "" {
		params.Set("tag", strings.TrimSpace(q.Tag))
	}
	if q.OnlineOnly {
		params.Set("onlineOnly", "1")
	}
	if q.AlertsOnly {
		params.Set("alertsOnly", "1")
	}
	path := "/api/v2/machines"
	if encoded := params.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var res MachinesResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) GetActions(ctx context.Context) (ActionsResponse, json.RawMessage, error) {
	var res ActionsResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/actions", nil, &res)
	return res, raw, err
}

func (c *Client) RunAction(ctx context.Context, action string, args map[string]any) (cp.ActionRecord, json.RawMessage, error) {
	if args == nil {
		args = map[string]any{}
	}
	body := map[string]any{
		"action": action,
		"args":   args,
	}
	var res cp.ActionRecord
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/actions/run", body, &res)
	return res, raw, err
}

func (c *Client) GetEgressAudit(ctx context.Context, refresh bool) (mcp.EgressAuditResult, json.RawMessage, error) {
	path := "/api/v2/egress/audit"
	if refresh {
		path += "?refresh=1"
	}
	var res mcp.EgressAuditResult
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) GetFleetHistory(ctx context.Context, nodeID string) (FleetHistoryResponse, json.RawMessage, error) {
	path := "/api/v2/fleet/history"
	if id := strings.TrimSpace(nodeID); id != "" {
		path += "?nodeId=" + url.QueryEscape(id)
	}
	var res FleetHistoryResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}
