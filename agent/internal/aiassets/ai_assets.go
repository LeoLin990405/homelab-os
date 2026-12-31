package aiassets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	aiAssetsDefaultTTLSec  = 600
	aiAssetsMaxNodes       = 32
	BaselineNodeID         = "m5"
)

type AIAssetClientInfo struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	ConfigPath   string `json:"configPath"`
	Exists       bool   `json:"exists"`
	MCPCount     int    `json:"mcpCount"`
	EnabledCount int    `json:"enabledCount"`
	Error        string `json:"error,omitempty"`
}

type AIAssetMCPEntry struct {
	Name        string   `json:"name"`
	Client      string   `json:"client"`
	ClientLabel string   `json:"clientLabel"`
	Transport   string   `json:"transport"` // stdio | http | sse
	Enabled     bool     `json:"enabled"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	URL         string   `json:"url,omitempty"`
	EnvKeys     []string `json:"envKeys,omitempty"`
	HeaderKeys  []string `json:"headerKeys,omitempty"`
	HasSecrets  bool     `json:"hasSecrets"`
	BinaryOK    bool     `json:"binaryOk"`
	ConfigPath  string   `json:"configPath,omitempty"`
}

type AIAssetSkillEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Version     string   `json:"version,omitempty"`
	SHA256      string   `json:"sha256,omitempty"`
	Canonical   bool     `json:"canonical"`
	Clients     []string `json:"clients"`
	BrokenLinks []string `json:"brokenLinks,omitempty"`
	UpdatedAt   int64    `json:"updatedAt,omitempty"`
}

type AIAssetPluginEntry struct {
	Name       string `json:"name"`
	SkillCount int    `json:"skillCount"`
	HasMCP     bool   `json:"hasMcp"`
	Path       string `json:"path,omitempty"`
}

// AIAssetsNodeSnapshot is pushed by a machine (or scanned via M5 hub) and persisted on N100.
type AIAssetsNodeSnapshot struct {
	NodeID      string               `json:"nodeId"`
	HostName    string               `json:"hostName"`
	OS          string               `json:"os,omitempty"`
	Arch        string               `json:"arch,omitempty"`
	HomeDir     string               `json:"homeDir,omitempty"`
	CollectedAt int64                `json:"collectedAt"`
	ReceivedAt  int64                `json:"receivedAt"`
	TTLSec      int                  `json:"ttlSec,omitempty"`
	Stale       bool                 `json:"stale"`
	Clients     []AIAssetClientInfo  `json:"clients"`
	SkillRoots  []string             `json:"skillRoots"`
	MCPs        []AIAssetMCPEntry    `json:"mcps"`
	Skills      []AIAssetSkillEntry  `json:"skills"`
	Plugins     []AIAssetPluginEntry `json:"plugins"`
}

type AIMCPNodeState struct {
	Installed    bool              `json:"installed"`
	EnabledCount int               `json:"enabledCount"`
	TotalCount   int               `json:"totalCount"`
	BinaryOK     bool              `json:"binaryOk"`
	Drifted      bool              `json:"drifted"`
	Bindings     []AIAssetMCPEntry `json:"bindings"`
}

type AIMCPCatalogRow struct {
	Name            string                    `json:"name"`
	Transport       string                    `json:"transport"`
	HasSecrets      bool                      `json:"hasSecrets"`
	EnvKeys         []string                  `json:"envKeys,omitempty"`
	HeaderKeys      []string                  `json:"headerKeys,omitempty"`
	BaselineClients []string                  `json:"baselineClients"`
	SampleCommand   string                    `json:"sampleCommand,omitempty"`
	SampleURL       string                    `json:"sampleUrl,omitempty"`
	NodeCount       int                       `json:"nodeCount"`
	BrokenCount     int                       `json:"brokenCount"`
	Nodes           map[string]AIMCPNodeState `json:"nodes"`
}

type AISkillNodeState struct {
	Status      string   `json:"status"` // synced | drifted | missing | extra
	SHA256      string   `json:"sha256,omitempty"`
	Canonical   bool     `json:"canonical"`
	Clients     []string `json:"clients"`
	BrokenLinks []string `json:"brokenLinks,omitempty"`
}

type AISkillCatalogRow struct {
	Name            string                      `json:"name"`
	Description     string                      `json:"description,omitempty"`
	Version         string                      `json:"version,omitempty"`
	BaselineSHA256  string                      `json:"baselineSha256,omitempty"`
	BaselineClients []string                    `json:"baselineClients"`
	SyncedNodes     int                         `json:"syncedNodes"`
	DriftedNodes    int                         `json:"driftedNodes"`
	MissingNodes    int                         `json:"missingNodes"`
	Nodes           map[string]AISkillNodeState `json:"nodes"`
}

type AIPluginCatalogRow struct {
	Name       string   `json:"name"`
	SkillCount int      `json:"skillCount"`
	HasMCP     bool     `json:"hasMcp"`
	Nodes      []string `json:"nodes"`
}

type AIAssetsSummary struct {
	BaselineNodeID   string `json:"baselineNodeId"`
	TotalNodes       int    `json:"totalNodes"`
	OnlineNodes      int    `json:"onlineNodes"`
	UniqueMCPs       int    `json:"uniqueMcps"`
	TotalMCPBindings int    `json:"totalMcpBindings"`
	BrokenMCPs       int    `json:"brokenMcps"`
	UniqueSkills     int    `json:"uniqueSkills"`
	DriftedSkills    int    `json:"driftedSkills"`
	MissingSkills    int    `json:"missingSkills"`
	UniquePlugins    int    `json:"uniquePlugins"`
}

type AIAssetsFleetSnapshot struct {
	OK            bool                   `json:"ok"`
	GeneratedAt   int64                  `json:"generatedAt"`
	Summary       AIAssetsSummary        `json:"summary"`
	Nodes         []AIAssetsNodeSnapshot `json:"nodes"`
	MCPCatalog    []AIMCPCatalogRow      `json:"mcpCatalog"`
	SkillCatalog  []AISkillCatalogRow    `json:"skillCatalog"`
	PluginCatalog []AIPluginCatalogRow   `json:"pluginCatalog"`
}

type AIAssetsIngestResult struct {
	OK      bool   `json:"ok"`
	NodeID  string `json:"nodeId"`
	NewNode bool   `json:"newNode"`
	MCPs    int    `json:"mcps"`
	Skills  int    `json:"skills"`
	Plugins int    `json:"plugins"`
}

type AIAssetsStore struct {
	mu     sync.Mutex
	loaded string
	nodes  map[string]AIAssetsNodeSnapshot
}

var GlobalStore = NewStore()

func NewStore() *AIAssetsStore {
	return &AIAssetsStore{
		nodes: make(map[string]AIAssetsNodeSnapshot),
	}
}

func aiAssetsStorePath(dataDir string) string {
	return filepath.Join(strings.TrimSpace(dataDir), "ai-assets.json")
}

func (s *AIAssetsStore) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || s.loaded == dir {
		return
	}
	s.nodes = make(map[string]AIAssetsNodeSnapshot)
	s.loaded = dir
	raw, err := os.ReadFile(aiAssetsStorePath(dir))
	if err != nil || len(raw) == 0 {
		return
	}
	var saved map[string]AIAssetsNodeSnapshot
	if json.Unmarshal(raw, &saved) == nil && saved != nil {
		s.nodes = saved
	}
}

func (s *AIAssetsStore) persistLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return
	}
	raw, err := json.MarshalIndent(s.nodes, "", "  ")
	if err != nil {
		return
	}
	path := aiAssetsStorePath(dir)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func normalizeNodeSnapshot(in AIAssetsNodeSnapshot, now time.Time) (AIAssetsNodeSnapshot, error) {
	id := strings.ToLower(strings.TrimSpace(in.NodeID))
	if id == "" || len(id) > 64 {
		return AIAssetsNodeSnapshot{}, errors.New("valid nodeId is required")
	}
	in.NodeID = id
	if strings.TrimSpace(in.HostName) == "" {
		in.HostName = id
	}
	if in.TTLSec <= 0 {
		in.TTLSec = aiAssetsDefaultTTLSec
	}
	if in.CollectedAt <= 0 {
		in.CollectedAt = now.UnixMilli()
	}
	in.ReceivedAt = now.UnixMilli()
	in.Stale = false
	if in.Clients == nil {
		in.Clients = []AIAssetClientInfo{}
	}
	if in.SkillRoots == nil {
		in.SkillRoots = []string{}
	}
	if in.MCPs == nil {
		in.MCPs = []AIAssetMCPEntry{}
	}
	if in.Skills == nil {
		in.Skills = []AIAssetSkillEntry{}
	}
	if in.Plugins == nil {
		in.Plugins = []AIAssetPluginEntry{}
	}
	for i := range in.MCPs {
		if in.MCPs[i].Args == nil {
			in.MCPs[i].Args = []string{}
		}
		if in.MCPs[i].EnvKeys == nil {
			in.MCPs[i].EnvKeys = []string{}
		}
		if in.MCPs[i].HeaderKeys == nil {
			in.MCPs[i].HeaderKeys = []string{}
		}
		// Defensive URL query stripping in case an older client sends raw query strings.
		if idx := strings.Index(in.MCPs[i].URL, "?"); idx >= 0 {
			in.MCPs[i].URL = in.MCPs[i].URL[:idx] + "?***"
		}
	}
	for i := range in.Skills {
		if in.Skills[i].Clients == nil {
			in.Skills[i].Clients = []string{}
		}
		if in.Skills[i].BrokenLinks == nil {
			in.Skills[i].BrokenLinks = []string{}
		}
	}
	return in, nil
}

func (s *AIAssetsStore) Ingest(dataDir string, snap AIAssetsNodeSnapshot, now time.Time) (AIAssetsIngestResult, error) {
	norm, err := normalizeNodeSnapshot(snap, now)
	if err != nil {
		return AIAssetsIngestResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	_, existed := s.nodes[norm.NodeID]
	if !existed && len(s.nodes) >= aiAssetsMaxNodes {
		return AIAssetsIngestResult{}, errors.New("ai assets node capacity exceeded")
	}
	s.nodes[norm.NodeID] = norm
	s.persistLocked(dataDir)
	return AIAssetsIngestResult{
		OK:      true,
		NodeID:  norm.NodeID,
		NewNode: !existed,
		MCPs:    len(norm.MCPs),
		Skills:  len(norm.Skills),
		Plugins: len(norm.Plugins),
	}, nil
}

func nodeSortRank(id string) int {
	switch id {
	case "m5":
		return 0
	case "m4a":
		return 1
	case "m2":
		return 2
	case "n305":
		return 3
	case "nucbox":
		return 4
	default:
		return 10
	}
}

func (s *AIAssetsStore) Snapshot(dataDir string, now time.Time) AIAssetsFleetSnapshot {
	s.mu.Lock()
	s.ensureLoadedLocked(dataDir)
	nodes := make([]AIAssetsNodeSnapshot, 0, len(s.nodes))
	for _, n := range s.nodes {
		cp := n
		ttl := cp.TTLSec
		if ttl <= 0 {
			ttl = aiAssetsDefaultTTLSec
		}
		cp.Stale = now.UnixMilli()-cp.ReceivedAt > int64(ttl)*1000
		nodes = append(nodes, cp)
	}
	s.mu.Unlock()

	sort.Slice(nodes, func(i, j int) bool {
		ri, rj := nodeSortRank(nodes[i].NodeID), nodeSortRank(nodes[j].NodeID)
		if ri != rj {
			return ri < rj
		}
		return nodes[i].NodeID < nodes[j].NodeID
	})

	summary := AIAssetsSummary{
		BaselineNodeID: BaselineNodeID,
		TotalNodes:     len(nodes),
	}
	var baseline *AIAssetsNodeSnapshot
	for i := range nodes {
		if !nodes[i].Stale {
			summary.OnlineNodes++
		}
		if nodes[i].NodeID == BaselineNodeID {
			baseline = &nodes[i]
		}
	}
	if baseline == nil && len(nodes) > 0 {
		baseline = &nodes[0]
		summary.BaselineNodeID = baseline.NodeID
	}

	mcpCatalog, totalBindings, brokenMCPs := aggregateAIMCPCatalog(nodes, baseline)
	summary.UniqueMCPs = len(mcpCatalog)
	summary.TotalMCPBindings = totalBindings
	summary.BrokenMCPs = brokenMCPs

	skillCatalog, driftedSkills, missingSkills := aggregateAISkillCatalog(nodes, baseline, summary.BaselineNodeID)
	summary.UniqueSkills = len(skillCatalog)
	summary.DriftedSkills = driftedSkills
	summary.MissingSkills = missingSkills

	pluginCatalog := aggregateAIPluginCatalog(nodes)
	summary.UniquePlugins = len(pluginCatalog)

	return AIAssetsFleetSnapshot{
		OK:            true,
		GeneratedAt:   now.UnixMilli(),
		Summary:       summary,
		Nodes:         nodes,
		MCPCatalog:    mcpCatalog,
		SkillCatalog:  skillCatalog,
		PluginCatalog: pluginCatalog,
	}
}

func aggregateAIMCPCatalog(nodes []AIAssetsNodeSnapshot, baseline *AIAssetsNodeSnapshot) ([]AIMCPCatalogRow, int, int) {
	mcpNamesSet := make(map[string]struct{})
	nodeMCPMap := make(map[string]map[string][]AIAssetMCPEntry, len(nodes))
	totalBindings, brokenMCPs := 0, 0
	for _, n := range nodes {
		perNode := make(map[string][]AIAssetMCPEntry)
		for _, m := range n.MCPs {
			mcpNamesSet[m.Name] = struct{}{}
			perNode[m.Name] = append(perNode[m.Name], m)
			totalBindings++
			// Only count enabled MCPs on online (non-stale) nodes in the live error summary.
			if !n.Stale && m.Enabled && !m.BinaryOK {
				brokenMCPs++
			}
		}
		nodeMCPMap[n.NodeID] = perNode
	}

	mcpNames := make([]string, 0, len(mcpNamesSet))
	for name := range mcpNamesSet {
		mcpNames = append(mcpNames, name)
	}
	sort.Strings(mcpNames)

	catalog := make([]AIMCPCatalogRow, 0, len(mcpNames))
	for _, name := range mcpNames {
		row := AIMCPCatalogRow{
			Name:            name,
			Transport:       "stdio",
			BaselineClients: []string{},
			Nodes:           make(map[string]AIMCPNodeState, len(nodes)),
		}
		envSet := make(map[string]struct{})
		hdrSet := make(map[string]struct{})
		if baseline != nil {
			for _, bm := range nodeMCPMap[baseline.NodeID][name] {
				row.BaselineClients = append(row.BaselineClients, bm.Client)
				if row.SampleCommand == "" && bm.Command != "" {
					row.SampleCommand = bm.Command
				}
				if row.SampleURL == "" && bm.URL != "" {
					row.SampleURL = bm.URL
				}
				if bm.Transport != "" {
					row.Transport = bm.Transport
				}
			}
			sort.Strings(row.BaselineClients)
		}
		for _, n := range nodes {
			bindings := nodeMCPMap[n.NodeID][name]
			if len(bindings) == 0 {
				row.Nodes[n.NodeID] = AIMCPNodeState{
					Installed: false,
					BinaryOK:  true,
					Drifted:   len(row.BaselineClients) > 0,
					Bindings:  []AIAssetMCPEntry{},
				}
				continue
			}
			row.NodeCount++
			enCnt, allBinOK := 0, true
			for _, b := range bindings {
				if b.Enabled {
					enCnt++
				}
				if !b.BinaryOK {
					allBinOK = false
					row.BrokenCount++
				}
				if b.HasSecrets {
					row.HasSecrets = true
				}
				for _, ek := range b.EnvKeys {
					envSet[ek] = struct{}{}
				}
				for _, hk := range b.HeaderKeys {
					hdrSet[hk] = struct{}{}
				}
				if row.SampleCommand == "" && b.Command != "" {
					row.SampleCommand = b.Command
				}
				if row.SampleURL == "" && b.URL != "" {
					row.SampleURL = b.URL
				}
				if b.Transport != "" && row.Transport == "stdio" {
					row.Transport = b.Transport
				}
			}
			row.Nodes[n.NodeID] = AIMCPNodeState{
				Installed:    true,
				EnabledCount: enCnt,
				TotalCount:   len(bindings),
				BinaryOK:     allBinOK,
				Drifted:      !allBinOK,
				Bindings:     bindings,
			}
		}
		for ek := range envSet {
			row.EnvKeys = append(row.EnvKeys, ek)
		}
		sort.Strings(row.EnvKeys)
		for hk := range hdrSet {
			row.HeaderKeys = append(row.HeaderKeys, hk)
		}
		sort.Strings(row.HeaderKeys)
		catalog = append(catalog, row)
	}
	return catalog, totalBindings, brokenMCPs
}

func aggregateAISkillCatalog(nodes []AIAssetsNodeSnapshot, baseline *AIAssetsNodeSnapshot, baselineID string) ([]AISkillCatalogRow, int, int) {
	skillNamesSet := make(map[string]struct{})
	nodeSkillMap := make(map[string]map[string]AIAssetSkillEntry, len(nodes))
	for _, n := range nodes {
		perNode := make(map[string]AIAssetSkillEntry, len(n.Skills))
		for _, sk := range n.Skills {
			skillNamesSet[sk.Name] = struct{}{}
			perNode[sk.Name] = sk
		}
		nodeSkillMap[n.NodeID] = perNode
	}

	skillNames := make([]string, 0, len(skillNamesSet))
	for name := range skillNamesSet {
		skillNames = append(skillNames, name)
	}
	sort.Strings(skillNames)

	driftedTotal, missingTotal := 0, 0
	catalog := make([]AISkillCatalogRow, 0, len(skillNames))
	for _, name := range skillNames {
		row := AISkillCatalogRow{
			Name:            name,
			BaselineClients: []string{},
			Nodes:           make(map[string]AISkillNodeState, len(nodes)),
		}
		hasBaseline := false
		if baseline != nil {
			if bsk, ok := nodeSkillMap[baseline.NodeID][name]; ok {
				hasBaseline = true
				row.Description = bsk.Description
				row.Version = bsk.Version
				row.BaselineSHA256 = bsk.SHA256
				row.BaselineClients = append([]string(nil), bsk.Clients...)
			}
		}
		for _, n := range nodes {
			activeAINode := !n.Stale && (len(n.Skills) > 0 || len(n.MCPs) > 0)
			sk, ok := nodeSkillMap[n.NodeID][name]
			if !ok {
				if hasBaseline && activeAINode {
					row.MissingNodes++
					missingTotal++
				}
				row.Nodes[n.NodeID] = AISkillNodeState{Status: "missing", Clients: []string{}}
				continue
			}
			if row.Description == "" && sk.Description != "" {
				row.Description = sk.Description
			}
			if row.Version == "" && sk.Version != "" {
				row.Version = sk.Version
			}
			status := "synced"
			if !hasBaseline {
				status = "extra"
			} else if n.NodeID != baselineID && row.BaselineSHA256 != "" && sk.SHA256 != row.BaselineSHA256 {
				status = "drifted"
				if activeAINode {
					row.DriftedNodes++
					driftedTotal++
				}
			} else {
				row.SyncedNodes++
			}
			row.Nodes[n.NodeID] = AISkillNodeState{
				Status:      status,
				SHA256:      sk.SHA256,
				Canonical:   sk.Canonical,
				Clients:     append([]string(nil), sk.Clients...),
				BrokenLinks: append([]string(nil), sk.BrokenLinks...),
			}
		}
		catalog = append(catalog, row)
	}
	return catalog, driftedTotal, missingTotal
}

func aggregateAIPluginCatalog(nodes []AIAssetsNodeSnapshot) []AIPluginCatalogRow {
	pluginMap := make(map[string]*AIPluginCatalogRow)
	for _, n := range nodes {
		for _, pl := range n.Plugins {
			row, ok := pluginMap[pl.Name]
			if !ok {
				row = &AIPluginCatalogRow{
					Name:       pl.Name,
					SkillCount: pl.SkillCount,
					HasMCP:     pl.HasMCP,
					Nodes:      []string{},
				}
				pluginMap[pl.Name] = row
			}
			if pl.SkillCount > row.SkillCount {
				row.SkillCount = pl.SkillCount
			}
			if pl.HasMCP {
				row.HasMCP = true
			}
			row.Nodes = append(row.Nodes, n.NodeID)
		}
	}
	catalog := make([]AIPluginCatalogRow, 0, len(pluginMap))
	for _, row := range pluginMap {
		catalog = append(catalog, *row)
	}
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].Name < catalog[j].Name })
	return catalog
}
