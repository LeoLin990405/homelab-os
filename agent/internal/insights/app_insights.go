package insights

import (
	"sort"
	"strings"

	"homelab-agent/internal/config"
)

// AppCategoryDef defines a UniFi-style application traffic category.
type AppCategoryDef struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Color string `json:"color"`
}

// RankRow represents a ranked domain or client row inside an app category summary.
type RankRow struct {
	Key        string `json:"key"`
	Label      string `json:"label,omitempty"`
	MAC        string `json:"mac,omitempty"`
	Down       uint64 `json:"down"`
	Up         uint64 `json:"up"`
	Total      uint64 `json:"total"`
	Conns      uint32 `json:"conns"`
	Egress     string `json:"egress,omitempty"`
	Rule       string `json:"rule,omitempty"`
	Country    string `json:"country,omitempty"`
	IsProxy    bool   `json:"isProxy"`
	Extra      string `json:"extra,omitempty"`
	ProxyBytes uint64 `json:"proxyBytes,omitempty"`
}

// AppCategorySummary holds aggregated traffic, top domains, and top devices for one app category.
type AppCategorySummary struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Color       string    `json:"color"`
	Down        uint64    `json:"down"`
	Up          uint64    `json:"up"`
	Total       uint64    `json:"total"`
	ProxyBytes  uint64    `json:"proxyBytes"`
	DirectBytes uint64    `json:"directBytes"`
	Conns       uint32    `json:"conns"`
	TopDomains  []RankRow `json:"topDomains"`
	TopClients  []RankRow `json:"topClients"`
}

// AppTimelineSlot stores per-slot stacked bytes by application category ID.
type AppTimelineSlot struct {
	Label      string            `json:"label"`
	Ts         int64             `json:"ts"`
	Total      uint64            `json:"total"`
	ByCategory map[string]uint64 `json:"byCategory"`
}

// AppInsightsPayload is attached to /api/v1/analytics/traffic responses.
type AppInsightsPayload struct {
	Categories []AppCategorySummary `json:"categories"`
	Timeline   []AppTimelineSlot    `json:"timeline"`
}

// AppCategories lists all known application categories in display order.
var AppCategories = []AppCategoryDef{
	{ID: "ai", Label: "AI / LLM", Color: "#8b5cf6"},
	{ID: "streaming", Label: "视频与流媒体", Color: "#ef4444"},
	{ID: "dev", Label: "开发与代码", Color: "#0f172a"},
	{ID: "apple", Label: "Apple / iCloud", Color: "#64748b"},
	{ID: "social", Label: "社交与通讯", Color: "#10b981"},
	{ID: "cloud", Label: "云服务与办公", Color: "#3b82f6"},
	{ID: "smart", Label: "智能家居 / IoT", Color: "#f97316"},
	{ID: "gaming", Label: "游戏与下载", Color: "#ec4899"},
	{ID: "homelab", Label: "自建与内网", Color: "#006FFF"},
	{ID: "other", Label: "其他流量", Color: "#94a3b8"},
}

// AppCategoryByID maps category ID to its definition.
var AppCategoryByID = func() map[string]AppCategoryDef {
	m := make(map[string]AppCategoryDef, len(AppCategories))
	for _, c := range AppCategories {
		m[c.ID] = c
	}
	return m
}()

// exactOrSuffixAppMap maps domain suffixes (exact or ".suffix") to UniFi Insights category IDs.
// Checked from most-specific to broadest via label peeling (zero regex allocation on hot path).
var exactOrSuffixAppMap = map[string]string{
	// AI / LLM
	"openai.com":                        "ai",
	"chatgpt.com":                       "ai",
	"oaiusercontent.com":                "ai",
	"anthropic.com":                     "ai",
	"claude.ai":                         "ai",
	"claude.com":                        "ai",
	"cursor.sh":                         "ai",
	"cursor.com":                        "ai",
	"perplexity.ai":                     "ai",
	"perplexity.com":                    "ai",
	"deepseek.com":                      "ai",
	"mistral.ai":                        "ai",
	"huggingface.co":                    "ai",
	"poe.com":                           "ai",
	"cohere.com":                        "ai",
	"doubao.com":                        "ai",
	"gemini.google.com":                 "ai",
	"generativelanguage.googleapis.com": "ai",
	"cloudcode-pa.googleapis.com":       "ai",
	"aiplatform.googleapis.com":         "ai",
	"aistudio.google.com":               "ai",
	"x.ai":                              "ai",
	"grok.com":                          "ai",

	// Video & Streaming
	"youtube.com":     "streaming",
	"googlevideo.com": "streaming",
	"ytimg.com":       "streaming",
	"youtu.be":        "streaming",
	"ggpht.com":       "streaming",
	"bilibili.com":    "streaming",
	"bilivideo.com":   "streaming",
	"bilivideo.cn":    "streaming",
	"hdslb.com":       "streaming",
	"biliapi.net":     "streaming",
	"acgvideo.com":    "streaming",
	"douyin.com":      "streaming",
	"douyinvod.com":   "streaming",
	"douyinpic.com":   "streaming",
	"douyincdn.com":   "streaming",
	"tiktok.com":      "streaming",
	"tiktokv.com":     "streaming",
	"tiktokcdn.com":   "streaming",
	"netflix.com":     "streaming",
	"nflxvideo.net":   "streaming",
	"nflxso.net":      "streaming",
	"twitch.tv":       "streaming",
	"spotify.com":     "streaming",
	"scdn.co":         "streaming",
	"iqiyi.com":       "streaming",
	"youku.com":       "streaming",
	"v.qq.com":        "streaming",
	"ixigua.com":      "streaming",
	"plex.tv":         "streaming",
	"emby.media":      "streaming",

	// Dev & Code
	"github.com":            "dev",
	"githubusercontent.com": "dev",
	"githubassets.com":      "dev",
	"gitlab.com":            "dev",
	"npmjs.org":             "dev",
	"npmjs.com":             "dev",
	"yarnpkg.com":           "dev",
	"pypi.org":              "dev",
	"pythonhosted.org":      "dev",
	"docker.io":             "dev",
	"docker.com":            "dev",
	"ghcr.io":               "dev",
	"gcr.io":                "dev",
	"vercel.com":            "dev",
	"vercel.app":            "dev",
	"netlify.com":           "dev",
	"cloudflare.com":        "dev",
	"workers.dev":           "dev",
	"sentry.io":             "dev",
	"linear.app":            "dev",
	"figma.com":             "dev",
	"crates.io":             "dev",
	"brew.sh":               "dev",
	"golang.org":            "dev",
	"go.dev":                "dev",
	"stackoverflow.com":     "dev",
	"visualstudio.com":      "dev",
	"vscode.dev":            "dev",

	// Apple / iCloud
	"apple.com":          "apple",
	"icloud.com":         "apple",
	"icloud-content.com": "apple",
	"mzstatic.com":       "apple",
	"cdn-apple.com":      "apple",
	"aaplimg.com":        "apple",
	"apple-dns.net":      "apple",
	"apple-cloudkit.com": "apple",
	"apple.news":         "apple",
	"me.com":             "apple",
	"mac.com":            "apple",

	// Social & Messaging
	"qq.com":            "social",
	"weixin.qq.com":     "social",
	"wechat.com":        "social",
	"qpic.cn":           "social",
	"qlogo.cn":          "social",
	"gtimg.cn":          "social",
	"servicewechat.com": "social",
	"tenpay.com":        "social",
	"telegram.org":      "social",
	"t.me":              "social",
	"tdesktop.com":      "social",
	"x.com":             "social",
	"twitter.com":       "social",
	"twimg.com":         "social",
	"discord.com":       "social",
	"discordapp.com":    "social",
	"discordapp.net":    "social",
	"instagram.com":     "social",
	"cdninstagram.com":  "social",
	"facebook.com":      "social",
	"fbcdn.net":         "social",
	"whatsapp.net":      "social",
	"whatsapp.com":      "social",
	"xiaohongshu.com":   "social",
	"xhscdn.com":        "social",
	"weibo.com":         "social",
	"zhihu.com":         "social",
	"reddit.com":        "social",
	"redd.it":           "social",

	// Cloud & Productivity
	"google.com":            "cloud",
	"googleapis.com":        "cloud",
	"gstatic.com":           "cloud",
	"googleusercontent.com": "cloud",
	"gvt1.com":              "cloud",
	"gvt2.com":              "cloud",
	"1e100.net":             "cloud",
	"microsoft.com":         "cloud",
	"microsoftonline.com":   "cloud",
	"office.com":            "cloud",
	"office365.com":         "cloud",
	"live.com":              "cloud",
	"onedrive.com":          "cloud",
	"sharepoint.com":        "cloud",
	"azure.com":             "cloud",
	"windowsupdate.com":     "cloud",
	"feishu.cn":             "cloud",
	"larksuite.com":         "cloud",
	"larkoffice.com":        "cloud",
	"notion.so":             "cloud",
	"amazonaws.com":         "cloud",
	"aliyuncs.com":          "cloud",
	"aliyun.com":            "cloud",
	"myqcloud.com":          "cloud",
	"tencent.com":           "cloud",
	"tencent-cloud.net":     "cloud",
	"bytedance.com":         "cloud",
	"byteimg.com":           "cloud",
	"snssdk.com":            "cloud",
	"pstatp.com":            "cloud",
	"dropbox.com":           "cloud",

	// Smart Home / IoT
	"mi.com":            "smart",
	"miui.com":          "smart",
	"xiaomi.com":        "smart",
	"xiaomi.net":        "smart",
	"xiaomi.io":         "smart",
	"miwifi.com":        "smart",
	"mijia.tech":        "smart",
	"miot-spec.org":     "smart",
	"tuyacn.com":        "smart",
	"tuyaus.com":        "smart",
	"tuya.com":          "smart",
	"roborock.com":      "smart",
	"midea.com":         "smart",
	"aqara.com":         "smart",
	"yeelight.com":      "smart",
	"home-assistant.io": "smart",

	// Gaming & Downloads
	"steampowered.com":   "gaming",
	"steamcontent.com":   "gaming",
	"steamstatic.com":    "gaming",
	"steamcommunity.com": "gaming",
	"epicgames.com":      "gaming",
	"nintendo.net":       "gaming",
	"nintendo.com":       "gaming",
	"playstation.net":    "gaming",
	"playstation.com":    "gaming",
	"xboxlive.com":       "gaming",
	"battle.net":         "gaming",
	"blizzard.com":       "gaming",
	"riotgames.com":      "gaming",
	"mihoyo.com":         "gaming",
	"hoyoverse.com":      "gaming",

	// Self-hosted / Homelab (deployment-specific private domains come from SiteConfig)
	"tailscale.com": "homelab",
	"tailscale.io":  "homelab",
	"lan":           "homelab",
	"local":         "homelab",
}

// ClassifyAppCategory maps a host or host:port to a UniFi-style application category ID.
func ClassifyAppCategory(host string, site *config.SiteConfig) string {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return "other"
	}
	if idx := strings.LastIndexByte(h, ':'); idx > 0 && strings.IndexByte(h, ']') == -1 && strings.Count(h, ":") == 1 {
		h = h[:idx]
	}
	if site != nil && site.IsPrivateDomain(h) {
		return "homelab"
	}
	if strings.Contains(h, "antigravity") {
		return "ai"
	}
	cur := h
	for {
		if cat, ok := exactOrSuffixAppMap[cur]; ok {
			return cat
		}
		dot := strings.IndexByte(cur, '.')
		if dot < 0 || dot+1 >= len(cur) {
			break
		}
		cur = cur[dot+1:]
	}
	return "other"
}

type domainAccum struct {
	down, up uint64
	conns    uint32
	egress   string
	rule     string
	isProxy  bool
}

type clientAccum struct {
	proxyDown, proxyUp   uint64
	directDown, directUp uint64
	conns                uint32
}

type appCatAccum struct {
	down, up, proxyBytes, directBytes uint64
	conns                             uint32
	domains                           map[string]*domainAccum
	clients                           map[string]*clientAccum
	clientMac                         map[string]string
}

// AppInsightsAggregator accumulates per-category domain, client, and timeline traffic totals.
type AppInsightsAggregator struct {
	site  *config.SiteConfig
	cats  map[string]*appCatAccum
	slots map[int64]*AppTimelineSlot
}

// NewAppInsightsAggregator creates an aggregator over the given timeline slots.
func NewAppInsightsAggregator(timelineOrder []int64, slotLabels map[int64]string, site *config.SiteConfig) *AppInsightsAggregator {
	slots := make(map[int64]*AppTimelineSlot, len(timelineOrder))
	for _, ts := range timelineOrder {
		slots[ts] = &AppTimelineSlot{
			Label:      slotLabels[ts],
			Ts:         ts,
			ByCategory: make(map[string]uint64),
		}
	}
	return &AppInsightsAggregator{
		site:  site,
		cats:  make(map[string]*appCatAccum, len(AppCategories)),
		slots: slots,
	}
}

func (a *AppInsightsAggregator) ensure(catID string) *appCatAccum {
	acc := a.cats[catID]
	if acc == nil {
		acc = &appCatAccum{
			domains:   make(map[string]*domainAccum),
			clients:   make(map[string]*clientAccum),
			clientMac: make(map[string]string),
		}
		a.cats[catID] = acc
	}
	return acc
}

// AddDomain records traffic for a host into its category and timeline slot.
func (a *AppInsightsAggregator) AddDomain(slotTs int64, host string, down, up uint64, conns uint32, egress, rule string, isProxy bool) {
	tot := down + up
	if tot == 0 && conns == 0 {
		return
	}
	catID := ClassifyAppCategory(host, a.site)
	acc := a.ensure(catID)
	acc.down += down
	acc.up += up
	acc.conns += conns
	if isProxy {
		acc.proxyBytes += tot
	} else {
		acc.directBytes += tot
	}
	if slot := a.slots[slotTs]; slot != nil && tot > 0 {
		slot.Total += tot
		slot.ByCategory[catID] += tot
	}
	cur := acc.domains[host]
	if cur == nil {
		acc.domains[host] = &domainAccum{
			down: down, up: up, conns: conns, egress: egress, rule: rule, isProxy: isProxy,
		}
	} else {
		cur.down += down
		cur.up += up
		cur.conns += conns
		if egress != "" {
			cur.egress = egress
		}
		if rule != "" {
			cur.rule = rule
		}
		cur.isProxy = cur.isProxy || isProxy
	}
}

// AddClientDomain records per-client traffic attributed to a host's category.
func (a *AppInsightsAggregator) AddClientDomain(clientKey, clientMAC, host string, down, up uint64, conns uint32, isProxy bool) {
	tot := down + up
	if tot == 0 && conns == 0 {
		return
	}
	catID := ClassifyAppCategory(host, a.site)
	acc := a.ensure(catID)
	if clientMAC != "" {
		acc.clientMac[clientKey] = clientMAC
	}
	cs := acc.clients[clientKey]
	if cs == nil {
		cs = &clientAccum{}
		acc.clients[clientKey] = cs
	}
	if isProxy {
		cs.proxyDown += down
		cs.proxyUp += up
	} else {
		cs.directDown += down
		cs.directUp += up
	}
	cs.conns += conns
}

// Build finalizes ranked categories and the ordered timeline payload.
func (a *AppInsightsAggregator) Build(timelineOrder []int64, ipNames map[string]string) AppInsightsPayload {
	cats := make([]AppCategorySummary, 0, len(a.cats))
	for _, def := range AppCategories {
		acc := a.cats[def.ID]
		if acc == nil || (acc.down+acc.up == 0 && acc.conns == 0) {
			continue
		}
		cats = append(cats, AppCategorySummary{
			ID:          def.ID,
			Label:       def.Label,
			Color:       def.Color,
			Down:        acc.down,
			Up:          acc.up,
			Total:       acc.down + acc.up,
			ProxyBytes:  acc.proxyBytes,
			DirectBytes: acc.directBytes,
			Conns:       acc.conns,
			TopDomains:  topDomainRows(acc.domains, 8),
			TopClients:  topClientRows(acc.clients, acc.clientMac, ipNames, 8),
		})
	}
	sort.Slice(cats, func(i, j int) bool {
		if cats[i].Total != cats[j].Total {
			return cats[i].Total > cats[j].Total
		}
		return cats[i].Conns > cats[j].Conns
	})

	tl := make([]AppTimelineSlot, 0, len(timelineOrder))
	for _, ts := range timelineOrder {
		if s := a.slots[ts]; s != nil {
			tl = append(tl, *s)
		}
	}
	return AppInsightsPayload{
		Categories: cats,
		Timeline:   tl,
	}
}

func topDomainRows(domains map[string]*domainAccum, limit int) []RankRow {
	rows := make([]RankRow, 0, len(domains))
	for h, d := range domains {
		rows = append(rows, RankRow{
			Key: h, Down: d.down, Up: d.up, Total: d.down + d.up, Conns: d.conns,
			Egress: d.egress, Rule: d.rule, IsProxy: d.isProxy,
		})
	}
	sortRankRows(rows)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func topClientRows(clients map[string]*clientAccum, macs, ipNames map[string]string, limit int) []RankRow {
	rows := make([]RankRow, 0, len(clients))
	for ck, cs := range clients {
		d := cs.proxyDown + cs.directDown
		u := cs.proxyUp + cs.directUp
		lbl := ipNames[ck]
		if lbl == "" {
			lbl = ck
		}
		rows = append(rows, RankRow{
			Key: ck, Label: lbl, MAC: macs[ck],
			Down: d, Up: u, Total: d + u, Conns: cs.conns,
			ProxyBytes: cs.proxyDown + cs.proxyUp,
		})
	}
	sortRankRows(rows)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func sortRankRows(rows []RankRow) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].Conns > rows[j].Conns
	})
}
