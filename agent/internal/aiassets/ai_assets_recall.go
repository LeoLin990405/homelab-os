package aiassets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// AIAssetsRecallRequest asks Homelab OS to semantically recall and rank Skills & MCP servers for a prompt.
type AIAssetsRecallRequest struct {
	Query   string `json:"query"`
	Kind    string `json:"kind,omitempty"`   // all | skill | mcp
	NodeID  string `json:"nodeId,omitempty"` // optional preferred host (m5 | m4a | m2 | ...)
	TopK    int    `json:"topK,omitempty"`   // default 8, max 20
	Reindex bool   `json:"reindex,omitempty"`
}

// AIAssetsRecallHit represents one ranked Skill or MCP candidate with transparent score breakdown.
type AIAssetsRecallHit struct {
	Rank               int      `json:"rank"`
	Kind               string   `json:"kind"` // skill | mcp
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	DescriptionQuality string   `json:"descriptionQuality"` // good | weak | missing
	Score              float64  `json:"score"`              // 0..100
	SemanticScore      float64  `json:"semanticScore"`      // 0..100
	LexicalScore       float64  `json:"lexicalScore"`       // 0..100
	RerankDelta        float64  `json:"rerankDelta"`        // signed points
	MatchedTerms       []string `json:"matchedTerms"`
	Reason             string   `json:"reason"`
	RecommendedNode    string   `json:"recommendedNode"`
	AvailableNodes     []string `json:"availableNodes"`
	Clients            []string `json:"clients"`
	Healthy            bool     `json:"healthy"`
	Transport          string   `json:"transport,omitempty"`
	SampleCommand      string   `json:"sampleCommand,omitempty"`
}

// AIAssetsRecallResponse returns ranked candidates plus retrieval engine diagnostics.
type AIAssetsRecallResponse struct {
	OK             bool                `json:"ok"`
	Query          string              `json:"query"`
	Kind           string              `json:"kind"`
	Mode           string              `json:"mode"` // hybrid_bge_m3 | lexical_fallback
	EmbedModel     string              `json:"embedModel,omitempty"`
	EmbedEndpoint  string              `json:"embedEndpoint,omitempty"`
	EmbedError     string              `json:"embedError,omitempty"`
	LatencyMs      int64               `json:"latencyMs"`
	TotalDocs      int                 `json:"totalDocs"`
	IndexedVectors int                 `json:"indexedVectors"`
	WeakDescSkills []string            `json:"weakDescSkills,omitempty"`
	Hits           []AIAssetsRecallHit `json:"hits"`
}

type aiRecallDoc struct {
	ID             string
	Kind           string // skill | mcp
	Name           string
	Description    string
	DescQuality    string
	CardText       string
	DocHash        string
	AvailableNodes []string
	Healthy        bool
	Recommended    string
	Clients        []string
	Transport      string
	SampleCommand  string
}

type cachedEmbedEntry struct {
	Hash string    `json:"hash"`
	Vec  []float32 `json:"vec"`
}

type aiRecallEmbedCache struct {
	mu      sync.Mutex
	loaded  string
	model   string
	entries map[string]cachedEmbedEntry
}

var GlobalRecallCache = &aiRecallEmbedCache{
	model:   "bge-m3",
	entries: make(map[string]cachedEmbedEntry),
}

// Default embedder endpoints (M4a 24x7 bge-m3 primary, M5 Ollama fallback).
var aiRecallEmbedEndpoints = []struct {
	BaseURL string
	Model   string
	Label   string
}{
	{BaseURL: "http://100.94.112.1:11444", Model: "bge-m3", Label: "m4a:bge-m3"},
	{BaseURL: "http://100.97.22.64:11434", Model: "bge-m3", Label: "m5:bge-m3"},
}

// Bilingual capability descriptions for known fleet MCP servers so semantic recall works accurately.
var knownMCPDescriptions = map[string]string{
	"homelab-os":        "Homelab OS 全网控制面：路由器 OpenWrt 出口分流与健康巡检、全网主机运维、NAS 飞牛存储、K3s 容器、水冷温控、本地模型算力路由与 AI 资产管理。",
	"memfw":             "长期记忆与跨对话知识库：跨会话接续 conversation_handoff、语义记忆检索 memory_search/recall、候选记忆提议 memory_propose、笔记检索与知识图谱。",
	"ocr":               "本地多引擎文档与图片 OCR 识别：PDF/扫描件/图片转 Markdown，自动调用 ocr-decision-0.8b 分诊、pdftotext、PaddleOCR 与 MinerU。",
	"asr":               "音视频语音转写与双路校准：本地与云端 ASR 字幕生成、长音频转文字、媒体信息探查与最终稿校准。",
	"blurt":             "本地语音听写与口语笔记整理：语音转录会话、词库管理、待修条目与口语指令归档。",
	"codegraph":         "代码库符号图谱与调用链分析：在已索引仓库中一步获取符号源码、跨文件调用路径与动态分发关系，替代低效 grep。",
	"crossdesk":         "跨设备远程桌面控制与带外救援：远程截图、鼠标键盘 GUI 操作、窗口核验、剪贴板与文件传输（Windows/macOS/Linux 远程操控）。",
	"rea":               "软件逆向工程与二进制分析（Reverse Engineer Anything）：反编译、Mach-O/ELF/PE/APK/Web Bundle/Frida/GDB/Rizin 动态静态分析。",
	"craft-anything":    "证据驱动的软件原理调查与替代品重建：记录假设、证据、发现、报告与干净室实现对比。",
	"context7":          "第三方开源库与框架最新官方文档查询（React、Next.js、Vue、Go、Python 等 API 文档与代码示例）。",
	"wechat-download":   "微信公众号文章与合集批量下载导出：展开 appmsgalbum 专辑，导出 Markdown/HTML/CSV 供 Obsidian 知识库整理。",
	"github-remote":     "GitHub 仓库远程协作：读取/检索 PR、Issue、提交记录、工作流 CI 状态与代码审查。",
	"notebooklm-remote": "NotebookLM 笔记本知识库交互与文档综合问答。",
	"gemini-notebook":   "Gemini 笔记本与个人资料检索问答。",
	"opencat":           "OpenCat AI 桌面客户端辅助工具。",
	"computer-use":      "桌面屏幕自动化与图形界面操控代理。",
	"node_repl":         "Node.js 交互式脚本执行环境。",
}

// Bilingual synonym clusters for lexical recall boost and offline fallback.
var aiRecallSynonyms = [][]string{
	{"水冷", "散热", "温控", "温度", "结露", "风扇", "cooler", "thermal", "tempmonitor", "fan"},
	{"网页", "浏览器", "抓页", "爬虫", "登录态", "表单", "点击", "browser", "ego", "playwright", "web"},
	{"语音", "听写", "转写", "音频", "字幕", "录音", "asr", "blurt", "whisper", "audio", "speech"},
	{"记忆", "对话", "会话", "接续", "知识库", "笔记", "memfw", "memory", "conversation", "handoff", "vault"},
	{"路由", "网络", "断流", "代理", "分流", "网关", "wifi", "openwrt", "router", "proxy", "mihomo", "homelab"},
	{"编译", "测试", "分流", "构建", "推送", "ci", "offload", "build", "test", "compute", "pytest"},
	{"文档", "扫描", "图片", "识别", "转文字", "ocr", "pdf", "mineru", "paddle"},
	{"逆向", "反编译", "抓包", "二进制", "固件", "调试", "rea", "reverse", "craft", "frida", "decompile"},
	{"代码", "调用链", "符号", "函数", "重构", "图谱", "codegraph", "symbol", "callgraph"},
	{"远程", "桌面", "截屏", "弹窗", "控制", "救援", "crossdesk", "desktop", "gui", "ssh"},
	{"微信", "公众号", "文章", "合集", "wechat", "album", "mp"},
	{"前端", "设计", "样式", "动效", "动画", "界面", "视觉", "frontend", "ui", "ux", "design", "style", "skill-hub"},
	{"存储", "硬盘", "休眠", "备份", "nas", "storage", "disk", "fnos", "standby", "tier"},
	{"模型", "算力", "显存", "调度", "配额", "model", "ollama", "mlx", "vram", "quota", "orca"},
}

func (c *aiRecallEmbedCache) loadLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || c.loaded == dir {
		return
	}
	c.loaded = dir
	c.entries = make(map[string]cachedEmbedEntry)
	raw, err := os.ReadFile(filepath.Join(dir, "ai-assets-embeddings.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var saved struct {
		Model   string                      `json:"model"`
		Entries map[string]cachedEmbedEntry `json:"entries"`
	}
	if json.Unmarshal(raw, &saved) == nil && saved.Model == c.model && saved.Entries != nil {
		c.entries = saved.Entries
	}
}

func (c *aiRecallEmbedCache) saveLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return
	}
	payload := map[string]any{"model": c.model, "entries": c.entries}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if err := atomicWriteFile(filepath.Join(dir, "ai-assets-embeddings.json"), raw, 0o600); err != nil {
		log.Printf("ai-assets recall: failed to save embedding cache: %v", err)
	}
}

func shortSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func buildRecallDocs(snap AIAssetsFleetSnapshot, kindFilter, preferNode string) ([]aiRecallDoc, []string) {
	onlineNodeSet := make(map[string]bool, len(snap.Nodes))
	for _, n := range snap.Nodes {
		if !n.Stale {
			onlineNodeSet[n.NodeID] = true
		}
	}
	wantSkill := kindFilter == "" || kindFilter == "all" || kindFilter == "skill"
	wantMCP := kindFilter == "" || kindFilter == "all" || kindFilter == "mcp"
	pref := strings.ToLower(strings.TrimSpace(preferNode))

	var docs []aiRecallDoc
	var weakSkills []string

	if wantSkill {
		for _, sk := range snap.SkillCatalog {
			desc := strings.TrimSpace(sk.Description)
			qual := "good"
			if desc == "" {
				qual = "missing"
				weakSkills = append(weakSkills, sk.Name)
			} else if len([]rune(desc)) < 16 {
				qual = "weak"
			}
			var avail []string
			for nid, st := range sk.Nodes {
				if st.Status != "missing" && onlineNodeSet[nid] {
					avail = append(avail, nid)
				}
			}
			sort.Slice(avail, func(i, j int) bool { return nodeSortRank(avail[i]) < nodeSortRank(avail[j]) })
			recNode := pickRecommendedNode(avail, pref, snap.Summary.BaselineNodeID)
			card := fmt.Sprintf("Skill: %s\nDescription: %s\nClients: %s",
				sk.Name, desc, strings.Join(sk.BaselineClients, ", "))
			docs = append(docs, aiRecallDoc{
				ID:             "skill:" + sk.Name,
				Kind:           "skill",
				Name:           sk.Name,
				Description:    desc,
				DescQuality:    qual,
				CardText:       card,
				DocHash:        shortSHA256(card),
				AvailableNodes: avail,
				Healthy:        len(avail) > 0,
				Recommended:    recNode,
				Clients:        append([]string(nil), sk.BaselineClients...),
			})
		}
	}

	if wantMCP {
		for _, m := range snap.MCPCatalog {
			desc := knownMCPDescriptions[strings.ToLower(m.Name)]
			if desc == "" {
				desc = fmt.Sprintf("%s MCP 服务（%s 传输，客户端：%s）", m.Name, m.Transport, strings.Join(m.BaselineClients, "/"))
			}
			var avail []string
			anyHealthy := false
			for nid, st := range m.Nodes {
				if st.Installed && onlineNodeSet[nid] {
					avail = append(avail, nid)
					if st.BinaryOK && st.EnabledCount > 0 {
						anyHealthy = true
					}
				}
			}
			sort.Slice(avail, func(i, j int) bool { return nodeSortRank(avail[i]) < nodeSortRank(avail[j]) })
			recNode := pickRecommendedNode(avail, pref, snap.Summary.BaselineNodeID)
			card := fmt.Sprintf("MCP Server: %s\nDescription: %s\nTransport: %s\nCommand: %s\nEnvKeys: %s",
				m.Name, desc, m.Transport, m.SampleCommand, strings.Join(m.EnvKeys, ", "))
			docs = append(docs, aiRecallDoc{
				ID:             "mcp:" + m.Name,
				Kind:           "mcp",
				Name:           m.Name,
				Description:    desc,
				DescQuality:    "good",
				CardText:       card,
				DocHash:        shortSHA256(card),
				AvailableNodes: avail,
				Healthy:        anyHealthy,
				Recommended:    recNode,
				Clients:        append([]string(nil), m.BaselineClients...),
				Transport:      m.Transport,
				SampleCommand:  m.SampleCommand,
			})
		}
	}
	return docs, weakSkills
}

func pickRecommendedNode(avail []string, preferNode, baseline string) string {
	if preferNode != "" {
		for _, n := range avail {
			if n == preferNode {
				return n
			}
		}
	}
	for _, n := range avail {
		if n == baseline {
			return n
		}
	}
	if len(avail) > 0 {
		return avail[0]
	}
	return baseline
}

func callOllamaEmbed(ctx context.Context, baseURL, model string, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	body, err := json.Marshal(map[string]any{"model": model, "input": inputs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embed HTTP %d", resp.StatusCode)
	}
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(inputs) {
		return nil, fmt.Errorf("embed count mismatch: got %d want %d", len(out.Embeddings), len(inputs))
	}
	return out.Embeddings, nil
}

func fetchEmbeddingsWithFallback(ctx context.Context, inputs []string, overrideBase string) ([][]float32, string, string, error) {
	if strings.TrimSpace(overrideBase) != "" {
		vecs, err := callOllamaEmbed(ctx, overrideBase, "bge-m3", inputs)
		return vecs, "bge-m3", overrideBase, err
	}
	var lastErr error
	for _, ep := range aiRecallEmbedEndpoints {
		tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		vecs, err := callOllamaEmbed(tctx, ep.BaseURL, ep.Model, inputs)
		cancel()
		if err == nil {
			return vecs, ep.Model, ep.Label, nil
		}
		lastErr = fmt.Errorf("%s: %w", ep.Label, err)
	}
	if lastErr == nil {
		lastErr = errors.New("no embedder endpoint available")
	}
	return nil, "", "", lastErr
}

func cosineSim(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		if math.IsNaN(fa) || math.IsInf(fa, 0) || math.IsNaN(fb) || math.IsInf(fb, 0) {
			return 0
		}
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if !(na > 0 && nb > 0) || math.IsInf(na, 0) || math.IsInf(nb, 0) {
		return 0
	}
	res := dot / (math.Sqrt(na) * math.Sqrt(nb))
	if math.IsNaN(res) || math.IsInf(res, 0) {
		return 0
	}
	return math.Max(-1, math.Min(1, res))
}

func sanitizeUnitScore(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func tokenizeBilingual(text string) []string {
	low := strings.ToLower(text)
	var out []string
	var asciiBuf []rune
	var cjkRun []rune

	flushASCII := func() {
		if len(asciiBuf) >= 2 {
			out = append(out, string(asciiBuf))
		}
		asciiBuf = asciiBuf[:0]
	}
	flushCJK := func() {
		if len(cjkRun) == 1 {
			out = append(out, string(cjkRun))
		} else if len(cjkRun) >= 2 {
			for i := 0; i < len(cjkRun)-1; i++ {
				out = append(out, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range low {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			flushCJK()
			asciiBuf = append(asciiBuf, r)
		} else if unicode.Is(unicode.Han, r) {
			flushASCII()
			cjkRun = append(cjkRun, r)
		} else {
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return out
}

func expandQuerySynonyms(query string, baseTokens []string) []string {
	low := strings.ToLower(query)
	seen := make(map[string]bool, len(baseTokens)+16)
	for _, t := range baseTokens {
		seen[t] = true
	}
	var extra []string
	for _, group := range aiRecallSynonyms {
		hit := false
		for _, w := range group {
			if strings.Contains(low, w) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		for _, w := range group {
			for _, tk := range tokenizeBilingual(w) {
				if !seen[tk] {
					seen[tk] = true
					extra = append(extra, tk)
				}
			}
		}
	}
	return extra
}

func computeLexicalScores(query string, docs []aiRecallDoc) ([]float64, [][]string) {
	qBase := tokenizeBilingual(query)
	qSyn := expandQuerySynonyms(query, qBase)
	if len(qBase) == 0 && len(qSyn) == 0 {
		return make([]float64, len(docs)), make([][]string, len(docs))
	}

	docFreqs := make([]map[string]int, len(docs))
	docLens := make([]int, len(docs))
	df := make(map[string]int)
	totalLen := 0
	for i, d := range docs {
		tks := tokenizeBilingual(d.Name + " " + d.Name + " " + d.Description + " " + d.CardText)
		tf := make(map[string]int, len(tks))
		for _, tk := range tks {
			tf[tk]++
		}
		for tk := range tf {
			df[tk]++
		}
		docFreqs[i] = tf
		docLens[i] = len(tks)
		totalLen += len(tks)
	}
	avgLen := math.Max(1, float64(totalLen)/math.Max(1, float64(len(docs))))
	nDocs := float64(len(docs))

	rawScores := make([]float64, len(docs))
	matched := make([][]string, len(docs))
	maxRaw := 0.0

	scoreTerm := func(tf map[string]int, docLen float64, tk string, weight float64) float64 {
		c := float64(tf[tk])
		if c == 0 {
			return 0
		}
		idf := math.Log(1.0 + (nDocs-float64(df[tk])+0.5)/(float64(df[tk])+0.5))
		k1, b := 1.2, 0.75
		return weight * idf * (c * (k1 + 1.0)) / (c + k1*(1.0-b+b*docLen/avgLen))
	}

	for i, tf := range docFreqs {
		dLen := math.Max(1, float64(docLens[i]))
		s := 0.0
		seenM := make(map[string]bool)
		for _, tk := range qBase {
			if gain := scoreTerm(tf, dLen, tk, 1.0); gain > 0 {
				s += gain
				if !seenM[tk] && len(matched[i]) < 8 {
					seenM[tk] = true
					matched[i] = append(matched[i], tk)
				}
			}
		}
		for _, tk := range qSyn {
			if gain := scoreTerm(tf, dLen, tk, 0.55); gain > 0 {
				s += gain
				if !seenM[tk] && len(matched[i]) < 8 {
					seenM[tk] = true
					matched[i] = append(matched[i], tk)
				}
			}
		}
		rawScores[i] = s
		if s > maxRaw {
			maxRaw = s
		}
	}

	norm := make([]float64, len(docs))
	if maxRaw > 0 {
		for i, v := range rawScores {
			norm[i] = v / maxRaw
		}
	}
	return norm, matched
}

// RecallAIAssets runs hybrid semantic (bge-m3) + lexical BM25 recall and multi-signal operational reranking.
func RecallAIAssets(ctx context.Context, dataDir string, snap AIAssetsFleetSnapshot, req AIAssetsRecallRequest, embedOverride string) (AIAssetsRecallResponse, error) {
	t0 := time.Now()
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return AIAssetsRecallResponse{}, errors.New("query is required")
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = "all"
	}
	if kind != "all" && kind != "skill" && kind != "mcp" {
		return AIAssetsRecallResponse{}, errors.New("kind must be all, skill, or mcp")
	}
	topK := req.TopK
	if topK <= 0 {
		topK = 8
	}
	if topK > 20 {
		topK = 20
	}

	docs, weakSkills := buildRecallDocs(snap, kind, req.NodeID)
	if len(docs) == 0 {
		return AIAssetsRecallResponse{
			OK: true, Query: q, Kind: kind, Mode: "lexical_fallback",
			LatencyMs: time.Since(t0).Milliseconds(), Hits: []AIAssetsRecallHit{},
		}, nil
	}

	semScores, mode, embedModel, embedEP, embedErrStr, indexedVectors := resolveRecallSemantics(ctx, dataDir, q, docs, req.Reindex, embedOverride)
	lexScores, matchedTerms := computeLexicalScores(q, docs)
	hits := scoreAndRankRecallHits(q, req.NodeID, mode, docs, semScores, lexScores, matchedTerms, topK)

	return AIAssetsRecallResponse{
		OK:             true,
		Query:          q,
		Kind:           kind,
		Mode:           mode,
		EmbedModel:     embedModel,
		EmbedEndpoint:  embedEP,
		EmbedError:     embedErrStr,
		LatencyMs:      time.Since(t0).Milliseconds(),
		TotalDocs:      len(docs),
		IndexedVectors: indexedVectors,
		WeakDescSkills: weakSkills,
		Hits:           hits,
	}, nil
}

func resolveRecallSemantics(
	ctx context.Context,
	dataDir, q string,
	docs []aiRecallDoc,
	reindex bool,
	embedOverride string,
) ([]float64, string, string, string, string, int) {
	GlobalRecallCache.mu.Lock()
	GlobalRecallCache.loadLocked(dataDir)
	missingIdx := make([]int, 0)
	if reindex {
		for i := range docs {
			missingIdx = append(missingIdx, i)
		}
	} else {
		for i, d := range docs {
			ent, ok := GlobalRecallCache.entries[d.ID]
			if !ok || ent.Hash != d.DocHash || len(ent.Vec) == 0 {
				missingIdx = append(missingIdx, i)
			}
		}
	}
	GlobalRecallCache.mu.Unlock()

	embedInputs := make([]string, 0, 1+len(missingIdx))
	embedInputs = append(embedInputs, q)
	for _, idx := range missingIdx {
		embedInputs = append(embedInputs, docs[idx].CardText)
	}

	mode := "lexical_fallback"
	embedModel, embedEP, embedErrStr := "", "", ""
	var queryVec []float32
	vecs, emModel, emEP, emErr := fetchEmbeddingsWithFallback(ctx, embedInputs, embedOverride)
	if emErr == nil && len(vecs) == len(embedInputs) {
		mode = "hybrid_bge_m3"
		embedModel, embedEP, queryVec = emModel, emEP, vecs[0]
		if len(missingIdx) > 0 {
			GlobalRecallCache.mu.Lock()
			for j, idx := range missingIdx {
				GlobalRecallCache.entries[docs[idx].ID] = cachedEmbedEntry{Hash: docs[idx].DocHash, Vec: vecs[j+1]}
			}
			GlobalRecallCache.saveLocked(dataDir)
			GlobalRecallCache.mu.Unlock()
		}
	} else if emErr != nil {
		embedErrStr = emErr.Error()
	}

	semScores := make([]float64, len(docs))
	indexedVectors := 0
	if mode == "hybrid_bge_m3" {
		GlobalRecallCache.mu.Lock()
		for i, d := range docs {
			if ent, ok := GlobalRecallCache.entries[d.ID]; ok && len(ent.Vec) > 0 {
				indexedVectors++
				rawCos := cosineSim(queryVec, ent.Vec)
				semScores[i] = math.Max(0, math.Min(1, (rawCos-0.25)/0.55))
			}
		}
		GlobalRecallCache.mu.Unlock()
	}
	return semScores, mode, embedModel, embedEP, embedErrStr, indexedVectors
}

func scoreAndRankRecallHits(
	q, nodeID, mode string,
	docs []aiRecallDoc,
	semScores, lexScores []float64,
	matchedTerms [][]string,
	topK int,
) []AIAssetsRecallHit {
	cleanSem := make([]float64, len(docs))
	cleanLex := make([]float64, len(docs))
	for i := range docs {
		if i < len(semScores) {
			cleanSem[i] = sanitizeUnitScore(semScores[i])
		}
		if i < len(lexScores) {
			cleanLex[i] = sanitizeUnitScore(lexScores[i])
		}
	}
	semRank := rankIndices(cleanSem)
	lexRank := rankIndices(cleanLex)
	qLower := strings.ToLower(q)
	prefNode := strings.ToLower(strings.TrimSpace(nodeID))

	hits := make([]AIAssetsRecallHit, 0, len(docs))
	for i, d := range docs {
		semVal, lexVal := cleanSem[i], cleanLex[i]
		rrf := 0.0
		if mode == "hybrid_bge_m3" {
			if semVal > 0 {
				rrf += 1.0 / (20.0 + float64(semRank[i]+1))
			}
			if lexVal > 0 {
				rrf += 1.0 / (20.0 + float64(lexRank[i]+1))
			}
		}
		baseScore := lexVal
		if mode == "hybrid_bge_m3" {
			baseScore = 0.58*semVal + 0.27*lexVal + 0.15*math.Min(1.0, rrf*12.0)
		}

		rerank := 0.0
		var reasons []string
		nameLower := strings.ToLower(strings.TrimSpace(d.Name))
		if nameLower != "" && strings.Contains(qLower, nameLower) {
			rerank += 0.16
			reasons = append(reasons, "名称精确命中")
		}
		if d.Healthy {
			rerank += 0.05
		} else {
			rerank -= 0.10
			reasons = append(reasons, "当前无健康在线实例")
		}
		if prefNode != "" {
			for _, an := range d.AvailableNodes {
				if an == prefNode {
					rerank += 0.05
					reasons = append(reasons, fmt.Sprintf("已在 %s 就绪", strings.ToUpper(prefNode)))
					break
				}
			}
		}
		if mode == "hybrid_bge_m3" && semVal >= 0.45 {
			reasons = append(reasons, fmt.Sprintf("语义高度相关 (%.0f%%)", semVal*100))
		}
		if len(matchedTerms[i]) > 0 {
			reasons = append(reasons, "关键词命中："+strings.Join(matchedTerms[i][:min(4, len(matchedTerms[i]))], "/"))
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "综合语境召回")
		}

		mt, avail, cls := matchedTerms[i], d.AvailableNodes, d.Clients
		if mt == nil {
			mt = []string{}
		}
		if avail == nil {
			avail = []string{}
		}
		if cls == nil {
			cls = []string{}
		}
		hits = append(hits, AIAssetsRecallHit{
			Kind: d.Kind, Name: d.Name, Description: d.Description, DescriptionQuality: d.DescQuality,
			Score: round1(sanitizeUnitScore(baseScore+rerank) * 100),
			SemanticScore: round1(semVal * 100), LexicalScore: round1(lexVal * 100),
			RerankDelta: round1(rerank * 100), MatchedTerms: mt, Reason: strings.Join(reasons, " · "),
			RecommendedNode: d.Recommended, AvailableNodes: avail, Clients: cls,
			Healthy: d.Healthy, Transport: d.Transport, SampleCommand: d.SampleCommand,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Name != hits[j].Name {
			return hits[i].Name < hits[j].Name
		}
		return hits[i].Kind < hits[j].Kind
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	for i := range hits {
		hits[i].Rank = i + 1
	}
	return hits
}

func rankIndices(scores []float64) []int {
	idx := make([]int, len(scores))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(i, j int) bool {
		if scores[idx[i]] != scores[idx[j]] {
			return scores[idx[i]] > scores[idx[j]]
		}
		return idx[i] < idx[j]
	})
	ranks := make([]int, len(scores))
	for pos, orig := range idx {
		if pos > 0 && scores[orig] == scores[idx[pos-1]] {
			ranks[orig] = ranks[idx[pos-1]]
		} else {
			ranks[orig] = pos
		}
	}
	return ranks
}
