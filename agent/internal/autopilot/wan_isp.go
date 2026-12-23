package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

// ==================== HARDENED DYNAMIC WAN ISP / ASN RESOLVER ====================

type WanISPCache struct {
	IP        string `json:"ip"`
	ISP       string `json:"isp"`
	ASN       string `json:"asn"`
	CarrierID string `json:"carrierId"` // "telecom" | "unicom" | "mobile" | "other"
	UpdatedAt int64  `json:"updatedAt"`
}

func isPublicUnicastIP(raw string) bool {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
		if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
			return false
		}
	}
	return true
}

func extractExactASN(raw string) string {
	for _, f := range strings.Fields(strings.ToUpper(raw)) {
		tok := strings.Trim(f, ",;()[]")
		if strings.HasPrefix(tok, "AS") && len(tok) > 2 {
			if _, err := strconv.Atoi(tok[2:]); err == nil {
				return tok
			}
		}
	}
	return ""
}

// classifyCNCarrier maps exact CN carrier names & exact ASN tokens to China Telecom / Unicom / Mobile.
// Never matches generic substrings like "telecom" (British Telecom) or "mobile" (T-Mobile)!
func classifyCNCarrier(isp, org, asn string) (display string, carrierID string) {
	exactAS := extractExactASN(asn)
	switch exactAS {
	case "AS4134", "AS4809", "AS4812", "AS4811", "AS4816", "AS23724", "AS134774":
		return "China Telecom", "telecom"
	case "AS4837", "AS9929", "AS17621", "AS17623", "AS17622", "AS17816":
		return "China Unicom", "unicom"
	case "AS9808", "AS56040", "AS56041", "AS56046", "AS56048", "AS24400":
		return "China Mobile", "mobile"
	}

	blob := strings.ToLower(strings.TrimSpace(isp + " " + org))
	switch {
	case strings.Contains(blob, "china telecom") ||
		strings.Contains(blob, "chinatelecom") ||
		strings.Contains(blob, "chinanet") ||
		strings.Contains(blob, "shanghai telecom") ||
		strings.Contains(blob, "中国电信"):
		return "China Telecom", "telecom"
	case strings.Contains(blob, "china unicom") ||
		strings.Contains(blob, "chinaunicom") ||
		strings.Contains(blob, "cncgroup") ||
		strings.Contains(blob, "china169") ||
		strings.Contains(blob, "中国联通"):
		return "China Unicom", "unicom"
	case strings.Contains(blob, "china mobile") ||
		strings.Contains(blob, "chinamobile") ||
		strings.Contains(blob, "cmnet") ||
		strings.Contains(blob, "cmcc") ||
		strings.Contains(blob, "中国移动"):
		return "China Mobile", "mobile"
	default:
		clean := strings.TrimSpace(isp)
		if clean == "" {
			clean = strings.TrimSpace(org)
		}
		return clean, "other"
	}
}

func ResolveWanISP(
	ctx context.Context,
	dataDir, wanIP string,
	mu *sync.Mutex,
	cache *WanISPCache,
	attempts *map[string]time.Time,
) (isp, asn, carrierID string) {
	wanIP = strings.TrimSpace(wanIP)
	if !isPublicUnicastIP(wanIP) {
		return "", "", ""
	}

	mu.Lock()
	if cache.IP == wanIP && cache.ISP != "" && time.Since(time.Unix(cache.UpdatedAt, 0)) < WanISPCacheTTL {
		isp, asn, carrierID = cache.ISP, cache.ASN, cache.CarrierID
		mu.Unlock()
		return
	}
	cachePath := filepath.Join(dataDir, "wan-isp.json")
	if *attempts == nil {
		*attempts = make(map[string]time.Time, 8)
	}
	lastAttemptAt := (*attempts)[wanIP]
	mu.Unlock()

	if raw, err := os.ReadFile(cachePath); err == nil && len(raw) > 0 {
		var disk WanISPCache
		if json.Unmarshal(raw, &disk) == nil && disk.IP == wanIP && disk.ISP != "" && time.Since(time.Unix(disk.UpdatedAt, 0)) < WanISPCacheTTL {
			mu.Lock()
			*cache = disk
			mu.Unlock()
			return disk.ISP, disk.ASN, disk.CarrierID
		}
	}

	// Per-IP 10-minute rate limit (defeats A->B->A flapping!).
	if !lastAttemptAt.IsZero() && time.Since(lastAttemptAt) < 10*time.Minute {
		return "", "", ""
	}
	mu.Lock()
	if len(*attempts) > 32 {
		*attempts = make(map[string]time.Time, 8)
	}
	(*attempts)[wanIP] = time.Now()
	mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	secureClient := &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var gotISP, gotOrg, gotAS string
	if req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://ipwho.is/"+url.PathEscape(wanIP), nil); err == nil {
		if resp, err := secureClient.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var r struct {
					Success    bool `json:"success"`
					Connection struct {
						ASN int    `json:"asn"`
						Org string `json:"org"`
						ISP string `json:"isp"`
					} `json:"connection"`
				}
				if json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&r) == nil && r.Success {
					gotISP = r.Connection.ISP
					gotOrg = r.Connection.Org
					if r.Connection.ASN > 0 {
						gotAS = fmt.Sprintf("AS%d", r.Connection.ASN)
					}
				}
			}
		}
	}
	if gotISP == "" && gotOrg == "" {
		if req2, err2 := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://rdap.apnic.net/ip/"+url.PathEscape(wanIP), nil); err2 == nil {
			if resp2, err2 := secureClient.Do(req2); err2 == nil {
				defer resp2.Body.Close()
				if resp2.StatusCode == http.StatusOK {
					var rdap struct {
						Name string `json:"name"`
					}
					if json.NewDecoder(io.LimitReader(resp2.Body, 64*1024)).Decode(&rdap) == nil && rdap.Name != "" {
						gotOrg = rdap.Name
					}
				}
			}
		}
	}

	if gotISP == "" && gotOrg == "" && gotAS == "" {
		return "", "", ""
	}

	disp, cid := classifyCNCarrier(gotISP, gotOrg, gotAS)
	asnCode := extractExactASN(gotAS)
	entry := WanISPCache{
		IP:        wanIP,
		ISP:       disp,
		ASN:       asnCode,
		CarrierID: cid,
		UpdatedAt: time.Now().Unix(),
	}
	mu.Lock()
	*cache = entry
	mu.Unlock()
	if data, err := json.Marshal(entry); err == nil && dataDir != "" {
		if err := sysx.Replace(cachePath, data, 0o600, false); err != nil {
			log.Printf("wan isp cache save failed: %v", err)
		}
	}
	return entry.ISP, entry.ASN, entry.CarrierID
}
