package fleettune

import (
	"sort"
	"strings"
)

const (
	// DefaultAlwaysOnQSVFPS is the baseline 1080p throughput of the always-on QSV pool.
	DefaultAlwaysOnQSVFPS = 590.0
	// DefaultM5VideoToolboxFPS is the baseline 1080p throughput of M5 Max VideoToolbox.
	DefaultM5VideoToolboxFPS = 327.0
	// ElasticBurstMinVideoMinutes is the threshold strictly above which elastic QSV nodes wake.
	ElasticBurstMinVideoMinutes = 20.0
)

// RouterPlan is the formally verified OpenWrt dataplane configuration (Wave 8 Z3 PROVED_UNSAT).
type RouterPlan struct {
	FlowOffloading        bool `json:"flowOffloading"`
	PacketSteering        bool `json:"packetSteering"`
	DNSCacheSize          int  `json:"dnsCacheSize"`
	NetdevMaxBacklog      int  `json:"netdevMaxBacklog"`
	TCPFastopen           int  `json:"tcpFastopen"`
	TCPMTUProbing         int  `json:"tcpMtuProbing"`
	TCPSlowStartAfterIdle int  `json:"tcpSlowStartAfterIdle"`
}

// WifiAPInput configures WifiAPRadioPlan.
type WifiAPInput struct {
	Supports160MHz    bool
	DFSRequired       bool
	WpadWnmSupported  bool
	Sibling2GChannels []int // nil defaults to []int{1, 6}
}

// WifiAPPlan is the formally verified OpenWrt AX6000 AP radio & roaming plan (Wave 8 Z3 PROVED_UNSAT).
type WifiAPPlan struct {
	Radio0Channel int    `json:"radio0Channel"`
	Radio0HtMode  string `json:"radio0HtMode"`
	Radio1Channel int    `json:"radio1Channel"`
	Radio1HtMode  string `json:"radio1HtMode"`
	IEEE80211k    bool   `json:"ieee80211k"`
	BSSTransition bool   `json:"bssTransition"`
	WNMSleepMode  bool   `json:"wnmSleepMode"`
	WEDEnabled    bool   `json:"wedEnabled"`
}

// OMLXEnvelopeInput holds Apple Silicon oMLX KV quantization & memory envelope parameters.
type OMLXEnvelopeInput struct {
	Scheme          string
	Bits            float64
	HotCacheGB      float64
	TotalRAMGB      float64
	PinnedGB        float64
	OmniGB          float64
	OSReserveGB     float64
	SecondaryTTLSec int
}

// OMLXEnvelopeResult reports Wave-9 oMLX KV & memory envelope validation.
type OMLXEnvelopeResult struct {
	OK              bool    `json:"ok"`
	KVOK            bool    `json:"kvOk"`
	HotCacheOK      bool    `json:"hotCacheOk"`
	EnvelopeOK      bool    `json:"envelopeOk"`
	TTLOK           bool    `json:"ttlOk"`
	TotalResidentGB float64 `json:"totalResidentGb"`
	WiredCapGB      float64 `json:"wiredCapGb"`
}

// ElasticBurstInput configures Wave-10 Elastic QSV Burst planning.
type ElasticBurstInput struct {
	VideoMinutes      float64
	AlwaysOnQSVFPS    float64
	M5VideoToolboxFPS float64
	AllowWakeElastic  bool
}

// ElasticBurstPlan is the formally verified Wave-10 elastic media burst plan.
type ElasticBurstPlan struct {
	VideoMinutes    float64  `json:"videoMinutes"`
	WakeElastic     bool     `json:"wakeElastic"`
	WokenNodes      []string `json:"wokenNodes"`
	SleepAfterNodes []string `json:"sleepAfterNodes"`
	BaseFPS1080p    float64  `json:"baseFps1080p"`
	TotalFPS1080p   float64  `json:"totalFps1080p"`
	EstWallSec      float64  `json:"estWallSec"`
}

var elasticSleepAllowlist = map[string]bool{
	"leo-01": true,
	"leo-02": true,
	"leo-03": true,
	"n305":   true,
}

var alwaysOnProtectedNodes = map[string]bool{
	"flash":         true,
	"nucbox":        true,
	"m4a":           true,
	"m5":            true,
	"ha500":         true,
	"gen8":          true,
	"xiaobao":       true,
	"q2c":           true,
	"xiaoma":        true,
	"n100":          true,
	"datang":        true,
	"r4s":           true,
	"r6s":           true,
	"ap-main":       true,
	"ap-upstairs":   true,
	"ap-downstairs": true,
}

var elasticQSVBurstNodes = map[string]int{
	"leo-03": 260, // i5-12500T UHD 770 dual media pipe (est. 1080p fps)
	"leo-01": 200, // i7-8700T UHD 630 (est. 1080p fps)
	"leo-02": 200, // i7-8700T UHD 630 (est. 1080p fps)
	"n305":   120, // Intel N305 UHD 32EU (est. 1080p fps)
}

var validTurboQuantBits = map[float64]bool{
	2.0: true,
	2.5: true,
	3.0: true,
	3.5: true,
	4.0: true,
	6.0: true,
	8.0: true,
}

// ElasticSleepAllowlist returns the sorted list of elastic standby-wakeable nodes.
func ElasticSleepAllowlist() []string {
	out := make([]string, 0, len(elasticSleepAllowlist))
	for k := range elasticSleepAllowlist {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AlwaysOnProtectedNodes returns the sorted list of protected always-on nodes.
func AlwaysOnProtectedNodes() []string {
	out := make([]string, 0, len(alwaysOnProtectedNodes))
	for k := range alwaysOnProtectedNodes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ElasticQSVBurstNodes returns a copy of the elastic QSV burst throughput table.
func ElasticQSVBurstNodes() map[string]int {
	out := make(map[string]int, len(elasticQSVBurstNodes))
	for k, v := range elasticQSVBurstNodes {
		out[k] = v
	}
	return out
}

// RouterDataplanePlan computes the Wave-8 verified OpenWrt dataplane plan:
//   - R1: FlowOffloading is strictly false when transparent proxy is present (and never bypasses TProxy/SQM).
//   - R2: PacketSteering is enabled iff effective hardware RSS queues < CPU cores.
//   - R3: DNSCacheSize <= 10000 and <= 1% of RAM (at 256B/entry).
//   - R4: NetdevMaxBacklog >= 4096 (8192).
func RouterDataplanePlan(hasTransparentProxy bool, cpuCores, hwRSSQueues, ramMB int) RouterPlan {
	_ = hasTransparentProxy // flow offloading stays disabled on all gateway/side-routers to protect TProxy/SQM
	cores := max(1, cpuCores)
	rss := max(1, min(cores, hwRSSQueues))
	ram := max(256, ramMB)

	dnsCache := 1000
	if ram >= 8192 {
		dnsCache = 10000
	} else if ram >= 2048 {
		dnsCache = 4096
	}

	return RouterPlan{
		FlowOffloading:        false,
		PacketSteering:        rss < cores,
		DNSCacheSize:          dnsCache,
		NetdevMaxBacklog:      8192,
		TCPFastopen:           3,
		TCPMTUProbing:         1,
		TCPSlowStartAfterIdle: 0,
	}
}

// WifiAPRadioPlan computes the Wave-8 verified OpenWrt AX6000 AP radio & roaming plan:
//   - W1: 2.4GHz stays HE20 on non-overlapping channel {11, 6, 1} avoiding sibling channels.
//   - W2: 5GHz uses HE160 only when Supports160MHz && !DFSRequired, otherwise HE80.
//   - W3: 802.11v (BSSTransition & WNMSleepMode) is strictly gated on WpadWnmSupported.
func WifiAPRadioPlan(in WifiAPInput) WifiAPPlan {
	siblings := in.Sibling2GChannels
	if siblings == nil {
		siblings = []int{1, 6}
	}
	used := make(map[int]bool, len(siblings))
	for _, ch := range siblings {
		used[ch] = true
	}

	ch2g := 11
	for _, cand := range []int{11, 6, 1} {
		if !used[cand] {
			ch2g = cand
			break
		}
	}

	ht5g := "HE80"
	if in.Supports160MHz && !in.DFSRequired {
		ht5g = "HE160"
	}

	enable11v := in.WpadWnmSupported
	return WifiAPPlan{
		Radio0Channel: ch2g,
		Radio0HtMode:  "HE20",
		Radio1Channel: 36,
		Radio1HtMode:  ht5g,
		IEEE80211k:    true,
		BSSTransition: enable11v,
		WNMSleepMode:  enable11v,
		WEDEnabled:    true,
	}
}

// SleepAfterCandidates applies Wave-9 SleepAfterGuard: returns sorted, deduplicated
// hostnames that are strictly in the elastic sleep allowlist and never in the
// always-on protected set.
func SleepAfterCandidates(hosts []string) []string {
	seen := make(map[string]struct{}, len(hosts))
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		hl := strings.ToLower(strings.TrimSpace(h))
		if hl == "" {
			continue
		}
		if _, dup := seen[hl]; dup {
			continue
		}
		if elasticSleepAllowlist[hl] && !alwaysOnProtectedNodes[hl] {
			seen[hl] = struct{}{}
			out = append(out, hl)
		}
	}
	sort.Strings(out)
	return out
}

// ValidateOMLXKvAndEnvelope enforces Wave-9 Apple Silicon oMLX KV quantization &
// unified memory envelope invariants (all NaN/Inf/negative inputs fail closed).
func ValidateOMLXKvAndEnvelope(in OMLXEnvelopeInput) OMLXEnvelopeResult {
	sc := strings.ToLower(strings.TrimSpace(in.Scheme))
	kvOK := false
	if isFinite(in.Bits) {
		switch sc {
		case "affine8":
			kvOK = in.Bits == 8.0
		case "affine4":
			kvOK = in.Bits == 4.0
		case "turboquant":
			kvOK = validTurboQuantBits[in.Bits]
		}
	}

	ramOK := isFinite(in.TotalRAMGB) && in.TotalRAMGB > 0
	wiredCapGB := 0.0
	if ramOK {
		wiredCapGB = 0.75 * in.TotalRAMGB
	}

	hotOK := ramOK && isFinite(in.HotCacheGB) && in.HotCacheGB > 0 && in.HotCacheGB <= 0.25*in.TotalRAMGB

	partsFinite := ramOK &&
		isFinite(in.PinnedGB) &&
		isFinite(in.OmniGB) &&
		isFinite(in.HotCacheGB) &&
		isFinite(in.OSReserveGB)
	partsNonNeg := in.PinnedGB >= 0 && in.OmniGB >= 0 && in.HotCacheGB >= 0 && in.OSReserveGB >= 0

	totalResidentGB := 0.0
	if partsFinite {
		totalResidentGB = in.PinnedGB + in.OmniGB + in.HotCacheGB + in.OSReserveGB
	}
	envelopeOK := partsFinite && partsNonNeg && isFinite(totalResidentGB) && totalResidentGB <= wiredCapGB
	ttlOK := in.SecondaryTTLSec > 0

	return OMLXEnvelopeResult{
		OK:              kvOK && hotOK && envelopeOK && ttlOK,
		KVOK:            kvOK,
		HotCacheOK:      hotOK,
		EnvelopeOK:      envelopeOK,
		TTLOK:           ttlOK,
		TotalResidentGB: roundTo(totalResidentGB, 2),
		WiredCapGB:      roundTo(wiredCapGB, 2),
	}
}

// DefaultElasticBurstInput builds an ElasticBurstInput with standard always-on QSV
// and M5 Max VideoToolbox baselines.
func DefaultElasticBurstInput(videoMinutes float64, allowWake bool) ElasticBurstInput {
	return ElasticBurstInput{
		VideoMinutes:      videoMinutes,
		AlwaysOnQSVFPS:    DefaultAlwaysOnQSVFPS,
		M5VideoToolboxFPS: DefaultM5VideoToolboxFPS,
		AllowWakeElastic:  allowWake,
	}
}

// PlanElasticMediaBurst computes the Wave-10 Elastic QSV Burst plan:
//   - Jobs <= 20 min (or AllowWakeElastic == false) stay on always-on nodes (0 woken).
//   - Jobs > 20 min with AllowWakeElastic wake the elastic Intel QSV pool and guarantee
//     100% of woken nodes are scheduled for S5/S3 sleep via SleepAfterCandidates.
func PlanElasticMediaBurst(in ElasticBurstInput) ElasticBurstPlan {
	mins := 0.0
	if isFinite(in.VideoMinutes) && in.VideoMinutes > 0 {
		mins = in.VideoMinutes
	}

	alwaysOn := in.AlwaysOnQSVFPS
	m5FPS := in.M5VideoToolboxFPS
	if alwaysOn == 0 && m5FPS == 0 {
		alwaysOn = DefaultAlwaysOnQSVFPS
		m5FPS = DefaultM5VideoToolboxFPS
	}
	if !isFinite(alwaysOn) {
		alwaysOn = 0
	}
	if !isFinite(m5FPS) {
		m5FPS = 0
	}
	baseFPS := alwaysOn + m5FPS
	if !isFinite(baseFPS) || baseFPS < 1.0 {
		baseFPS = 1.0
	}

	woken := []string{}
	burstFPS := 0.0
	if mins > ElasticBurstMinVideoMinutes && in.AllowWakeElastic {
		woken = make([]string, 0, len(elasticQSVBurstNodes))
		for node, fps := range elasticQSVBurstNodes {
			woken = append(woken, node)
			burstFPS += float64(fps)
		}
		sort.Strings(woken)
	}

	totalFPS := baseFPS + burstFPS
	sleepAfter := SleepAfterCandidates(woken)
	estWallSec := 0.0
	if mins > 0 {
		estWallSec = roundTo((mins*60.0*30.0)/totalFPS, 1)
	}

	return ElasticBurstPlan{
		VideoMinutes:    roundTo(mins, 2),
		WakeElastic:     len(woken) > 0,
		WokenNodes:      woken,
		SleepAfterNodes: sleepAfter,
		BaseFPS1080p:    roundTo(baseFPS, 1),
		TotalFPS1080p:   roundTo(totalFPS, 1),
		EstWallSec:      estWallSec,
	}
}
