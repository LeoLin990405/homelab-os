package traffic

import (
	"context"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	mmdb "github.com/oschwald/maxminddb-golang/v2"
)

var (
	cgnatPrefix  = netip.MustParsePrefix("100.64.0.0/10")
	fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

func isPrivateOrSpecialAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] >= 240 || b[0] == 0 {
			return true
		}
		if cgnatPrefix.Contains(addr) || fakeIPPrefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isPrivateOrSpecialIP(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return true
	}
	return isPrivateOrSpecialAddr(addr)
}

// Only aggregates are persisted. Direct/proxy and down/up byte totals plus observed
// new connections. No outbound DNS, remote geo service or reverse lookup.
type CountryStat struct {
	Direct uint64 `json:"direct"`
	Proxy  uint64 `json:"proxy"`
	Down   uint64 `json:"down,omitempty"`
	Up     uint64 `json:"up,omitempty"`
	Conns  uint64 `json:"conns"`
}
type CountryStats map[string]CountryStat

// CountryLiveRate holds the smoothed live throughput and active connection count
// for one destination ISO-2 country code.
type CountryLiveRate struct {
	DownBps     float64 `json:"downBps"`
	UpBps       float64 `json:"upBps"`
	ActiveConns int     `json:"activeConns"`
}

func (s *CountryStats) add(code string, value CountryStat) {
	if code == "" {
		return
	}
	if *s == nil {
		*s = make(CountryStats)
	}
	v := (*s)[code]
	v.Direct += value.Direct
	v.Proxy += value.Proxy
	v.Down += value.Down
	v.Up += value.Up
	v.Conns += value.Conns
	(*s)[code] = v
}

func (s *CountryStats) merge(other CountryStats) {
	for code, value := range other {
		s.add(code, value)
	}
}

const (
	localCountries      = "/etc/nikki/run/Country.mmdb"
	countryCacheSize    = 4096
	countryLookupBudget = 256
)

// Owned solely by the poll loop after publication. A bounded FIFO also caches
// misses. Once the lookup budget runs out, bytes remain unlocated this tick.
type countryResolver struct {
	lookup func(netip.Addr) string
	keys   [countryCacheSize]netip.Addr
	cache  map[netip.Addr]string
	next   int
	budget int
}

func (r *countryResolver) resolve(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	if c, ok := r.cache[ip]; ok {
		return c
	}
	if r.budget < 1 {
		return ""
	}
	r.budget--
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		c = ""
	}
	if r.cache == nil {
		r.cache = make(map[netip.Addr]string)
	}
	delete(r.cache, r.keys[r.next])
	r.keys[r.next] = ip
	r.next = (r.next + 1) % len(r.keys)
	r.cache[ip] = c
	return c
}

// lookupISO performs a concurrency-safe read-only GeoIP lookup without touching
// the poll-loop-owned FIFO cache or budget.
func (r *countryResolver) lookupISO(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || r.lookup == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		return ""
	}
	return c
}

// extractFlagCountry decodes an explicit Unicode Regional Indicator flag pair
// (e.g. "🇺🇸 US1 Reality" -> "US", "🇭🇰 香港 E0" -> "HK") into an ISO-3166-1 alpha-2 code.
func extractFlagCountry(label string) string {
	var prev rune
	for _, r := range label {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			if prev >= 0x1F1E6 && prev <= 0x1F1FF {
				c := string([]byte{byte('A' + (prev - 0x1F1E6)), byte('A' + (r - 0x1F1E6))})
				switch c {
				case "ZZ", "XX", "EU", "AP", "UN", "AC", "CP", "DG", "EA", "IC", "TA":
					prev = 0
					continue
				default:
					return c
				}
			}
			prev = r
		} else {
			prev = 0
		}
	}
	return ""
}

// inferDomainCountry resolves a factual destination ISO-2 country code from an
// IP literal target, an explicit GeoIP(xx) rule, or unambiguous .cn / domestic
// / regional POP metadata.
func inferDomainCountry(host, rule string, r *countryResolver) string {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if c := r.lookupISO(ip); c != "" {
			return c
		}
	}
	if strings.HasPrefix(rule, "GeoIP (") && strings.HasSuffix(rule, ")") {
		inner := strings.ToUpper(strings.TrimSpace(rule[len("GeoIP (") : len(rule)-1]))
		if len(inner) == 2 && inner[0] >= 'A' && inner[0] <= 'Z' && inner[1] >= 'A' && inner[1] <= 'Z' && inner != "ZZ" && inner != "XX" && inner != "EU" && inner != "AP" {
			return inner
		}
	}
	lh := strings.ToLower(strings.TrimSpace(host))
	if strings.HasSuffix(lh, ".cn") || rule == "DomainSuffix (cn)" || rule == "RuleSet (domestic_non_ip)" || strings.HasPrefix(rule, "RuleSet (cn_") {
		return "CN"
	}
	if strings.Contains(lh, ".hkhkg") && strings.HasSuffix(lh, ".icloud-content.com") {
		return "HK"
	}
	return ""
}

// resolveConnectionCountry resolves the country for a live Mihomo connection when
// DestinationIP GeoIP is absent (e.g. Fake-IP / remote-DNS proxy flows).
// Priority: 1) real DestinationIP GeoIP, 2) explicit proxy exit flag ISO-2,
// 3) factual domain / GeoIP rule metadata.
func resolveConnectionCountry(conn LiveConnection, egress, host, ruleKey string, isProxy bool) string {
	if conn.country != "" {
		return conn.country
	}
	if isProxy {
		if c := extractFlagCountry(egress); c != "" {
			return c
		}
		for _, ch := range conn.Chains {
			if c := extractFlagCountry(ch); c != "" {
				return c
			}
		}
	}
	return inferDomainCountry(host, ruleKey, nil)
}

type regionBackfillBucket struct {
	down, up, total, conns uint64
}

func applyProportionalRegionBackfill(
	regions *CountryStats,
	budget uint64,
	byCC map[string]regionBackfillBucket,
	isProxy bool,
) {
	if budget == 0 || len(byCC) == 0 {
		return
	}
	var sumTotal uint64
	var topCC string
	var topBytes uint64
	for cc, b := range byCC {
		sumTotal += b.total
		if b.total > topBytes {
			topBytes = b.total
			topCC = cc
		}
	}
	if sumTotal == 0 {
		return
	}
	alloc := budget
	if alloc > sumTotal {
		alloc = sumTotal
	}
	scale := float64(alloc) / float64(sumTotal)
	var distributed uint64
	for cc, b := range byCC {
		part := uint64(float64(b.total) * scale)
		if part == 0 {
			continue
		}
		dPart := uint64(float64(b.down) * scale)
		uPart := uint64(float64(b.up) * scale)
		cPart := uint64(float64(b.conns) * scale)
		if cPart == 0 && b.conns > 0 {
			cPart = 1
		}
		st := CountryStat{Down: dPart, Up: uPart, Conns: cPart}
		if isProxy {
			st.Proxy = part
		} else {
			st.Direct = part
		}
		regions.add(cc, st)
		distributed += part
	}
	if alloc > distributed && topCC != "" {
		rem := alloc - distributed
		st := CountryStat{Down: rem}
		if isProxy {
			st.Proxy = rem
		} else {
			st.Direct = rem
		}
		regions.add(topCC, st)
	}
}

// backfillRegionStats attributes unlocated proxy bytes (recorded under Fake-IP
// before exit-flag attribution was enabled) from explicit exit-node flag codes,
// and unlocated direct domain bytes from factual domain/rule metadata.
func backfillRegionStats(
	regions *CountryStats,
	totalProxyBytes, totalDirectBytes uint64,
	proxies map[string]*ProxyBucketStat,
	unknownProxyDir map[string]uint64,
	domains map[string]*DomainBucketStat,
	resolver *countryResolver,
) {
	var knownProxy, knownDirect uint64
	for _, st := range *regions {
		knownProxy += st.Proxy
		knownDirect += st.Direct
	}
	if totalProxyBytes > knownProxy && len(proxies) > 0 {
		byCC := make(map[string]regionBackfillBucket, 8)
		for egress, ps := range proxies {
			if !ps.IsProxy {
				continue
			}
			cc := extractFlagCountry(egress)
			if cc == "" {
				cc = extractFlagCountry(ps.Chain)
			}
			if cc == "" {
				continue
			}
			extra := unknownProxyDir[egress]
			tot := ps.Down + ps.Up + extra
			if tot == 0 {
				continue
			}
			cur := byCC[cc]
			cur.down += ps.Down
			cur.up += ps.Up
			cur.total += tot
			cur.conns += uint64(ps.Conns)
			byCC[cc] = cur
		}
		applyProportionalRegionBackfill(regions, totalProxyBytes-knownProxy, byCC, true)
	}
	if totalDirectBytes > knownDirect && len(domains) > 0 {
		byCC := make(map[string]regionBackfillBucket, 8)
		for host, ds := range domains {
			if ds.IsProxy || ds.Country != "" {
				continue
			}
			cc := inferDomainCountry(host, ds.Rule, resolver)
			if cc == "" {
				continue
			}
			tot := ds.Down + ds.Up
			if tot == 0 {
				continue
			}
			cur := byCC[cc]
			cur.down += ds.Down
			cur.up += ds.Up
			cur.total += tot
			cur.conns += uint64(ds.Conns)
			byCC[cc] = cur
		}
		applyProportionalRegionBackfill(regions, totalDirectBytes-knownDirect, byCC, false)
	}
}

func readCountryDB(path string) *countryResolver {
	// The router may replace or truncate its DB. Keep an independent bounded
	// snapshot so a subscription refresh cannot invalidate a live mapping.
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 24<<20 {
		return nil
	}
	data := make([]byte, st.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return nil
	}
	db, err := mmdb.OpenBytes(data)
	if err != nil {
		return nil
	}
	return &countryResolver{lookup: func(ip netip.Addr) string {
		row := db.Lookup(ip)
		if !row.Found() || row.Err() != nil {
			return ""
		}
		var iso string
		if row.DecodePath(&iso, "country", "iso_code") == nil && iso != "" {
			return iso
		}
		// Compact rule databases sometimes use just a two-letter string.
		if row.Decode(&iso) == nil {
			return iso
		}
		return ""
	}}
}

// Loading and retrying happen outside the telemetry, query and archive locks.
// A missing or malformed file must never stop normal traffic collection.
func (tc *Collector) WatchCountryDB(ctx context.Context) {
	var last os.FileInfo
	for {
		wait := 5 * time.Minute
		if st, err := os.Stat(localCountries); err == nil {
			if last == nil || !os.SameFile(st, last) || !st.ModTime().Equal(last.ModTime()) || st.Size() != last.Size() {
				if resolver := readCountryDB(localCountries); resolver != nil {
					tc.countries.Store(resolver)
					last = st
				}
			}
			if last != nil {
				wait = time.Hour
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
