package traffic

// Completed hours no longer need mutable per-domain hash tables. The wire
// format stays unchanged. Only the 24h in-memory copy uses dictionary indices.
type minuteRow struct {
	down, up                          uint64
	conns                             uint32
	group, key, egress, detail, proto uint16
	proxy                             bool
}

type minuteRows struct {
	names                                                                    []string
	domains, clientDomains, proxyDomains, clientProxies, destinations, rules []minuteRow
}

func FreezeMinute(b *TrafficMinuteBucket) *TrafficMinuteBucket {
	if b.frozen != nil {
		return b
	}
	out := *b
	rows := &minuteRows{}
	out.frozen = rows
	ids := make(map[string]uint16, 128)
	id := func(s string) uint16 {
		if v, ok := ids[s]; ok {
			return v
		}
		v := uint16(len(rows.names))
		ids[s] = v
		rows.names = append(rows.names, s)
		return v
	}
	domains := func(list []minuteRow, group string, dm map[string]*DomainBucketStat) []minuteRow {
		for host, d := range dm {
			list = append(list, minuteRow{group: id(group), key: id(host), down: d.Down, up: d.Up, conns: d.Conns, egress: id(d.Egress), detail: id(d.Rule), proto: id(d.Country), proxy: d.IsProxy})
		}
		return list
	}
	rows.domains = domains(make([]minuteRow, 0, len(b.Domains)), "", b.Domains)
	rows.clientDomains = make([]minuteRow, 0, rowCount(b.ClientDomains))
	rows.proxyDomains = make([]minuteRow, 0, rowCount(b.ProxyDomains))
	rows.clientProxies = make([]minuteRow, 0, rowCount(b.ClientProxies))
	for k, m := range b.ClientDomains {
		rows.clientDomains = domains(rows.clientDomains, k, m)
	}
	for k, m := range b.ProxyDomains {
		rows.proxyDomains = domains(rows.proxyDomains, k, m)
	}
	for k, m := range b.ClientProxies {
		for proxy, p := range m {
			rows.clientProxies = append(rows.clientProxies, minuteRow{group: id(k), key: id(proxy), down: p.Down, up: p.Up, conns: p.Conns, detail: id(p.Chain), proxy: p.IsProxy})
		}
	}
	rows.destinations = make([]minuteRow, 0, len(b.DstIPs))
	for ip, d := range b.DstIPs {
		rows.destinations = append(rows.destinations, minuteRow{key: id(ip), down: d.Down, up: d.Up, conns: d.Conns, egress: id(d.Egress), detail: id(d.Host), proto: id(d.Proto), proxy: d.IsProxy})
	}
	rows.rules = make([]minuteRow, 0, len(b.Rules))
	for key, r := range b.Rules {
		rows.rules = append(rows.rules, minuteRow{key: id(key), down: r.Down, up: r.Up, conns: r.Conns, egress: id(r.Egress), proxy: r.IsProxy})
	}
	// Legacy input might exceed today's acquisition limits. Preserve the
	// original representation instead of publishing wrapped indices.
	if len(rows.names) > 1<<16 {
		return b
	}
	out.Domains = nil
	out.ClientDomains = nil
	out.ProxyDomains = nil
	out.ClientProxies = nil
	out.DstIPs = nil
	out.Rules = nil
	return &out
}

func rowCount[T any](groups map[string]map[string]*T) int {
	n := 0
	for _, g := range groups {
		n += len(g)
	}
	return n
}

// A reader owns its scratch maps. Results are valid until its next read.
// Aggregators copy values and retain no references to the scratch entries.
type minuteView struct {
	bucket       TrafficMinuteBucket
	domains      []DomainBucketStat
	proxies      []ProxyBucketStat
	dst          []DstIPBucketStat
	rules        []RuleBucketStat
	domainGroups []map[string]*DomainBucketStat
	proxyGroups  []map[string]*ProxyBucketStat
}

func scratchSlice[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

func scratchGroup[T any](pool *[]map[string]*T, groups map[string]map[string]*T, key string) map[string]*T {
	if m := groups[key]; m != nil {
		return m
	}
	i := len(groups)
	if i >= len(*pool) {
		*pool = append(*pool, make(map[string]*T))
	}
	m := (*pool)[i]
	clear(m)
	groups[key] = m
	return m
}

func (v *minuteView) read(b *TrafficMinuteBucket, clients map[string]bool, proxy string, all bool) *TrafficMinuteBucket {
	rows := b.frozen
	if rows == nil {
		return b
	}
	x := &v.bucket
	if x.Domains == nil {
		*x = *NewActiveBucket(0)
	}
	x.MinuteUnix = b.MinuteUnix
	x.Countries = b.Countries
	x.ProxyDown, x.ProxyUp, x.DirectDown, x.DirectUp = b.ProxyDown, b.ProxyUp, b.DirectDown, b.DirectUp
	x.Conns, x.TCPConns, x.UDPConns = b.Conns, b.TCPConns, b.UDPConns
	x.DomainsTruncated = b.DomainsTruncated
	x.Clients, x.Proxies = b.Clients, b.Proxies
	clear(x.Domains)
	clear(x.ClientDomains)
	clear(x.ProxyDomains)
	clear(x.ClientProxies)
	clear(x.Rules)
	clear(x.DstIPs)
	names := rows.names
	v.domains = scratchSlice(v.domains, len(rows.domains)+len(rows.clientDomains)+len(rows.proxyDomains))
	i := 0
	put := func(m map[string]*DomainBucketStat, r minuteRow) {
		v.domains[i] = DomainBucketStat{Down: r.down, Up: r.up, Conns: r.conns, Egress: names[r.egress], Rule: names[r.detail], Country: names[r.proto], IsProxy: r.proxy}
		m[names[r.key]] = &v.domains[i]
		i++
	}
	if all || len(clients) == 0 && proxy == "" {
		for _, r := range rows.domains {
			put(x.Domains, r)
		}
		v.dst = scratchSlice(v.dst, len(rows.destinations))
		for j, r := range rows.destinations {
			v.dst[j] = DstIPBucketStat{Down: r.down, Up: r.up, Conns: r.conns, Egress: names[r.egress], Host: names[r.detail], Proto: names[r.proto], IsProxy: r.proxy}
			x.DstIPs[names[r.key]] = &v.dst[j]
		}
		v.rules = scratchSlice(v.rules, len(rows.rules))
		for j, r := range rows.rules {
			v.rules[j] = RuleBucketStat{Down: r.down, Up: r.up, Conns: r.conns, Egress: names[r.egress], IsProxy: r.proxy}
			x.Rules[names[r.key]] = &v.rules[j]
		}
	}
	if all || len(clients) > 0 {
		for _, r := range rows.clientDomains {
			key := names[r.group]
			if all || clients[key] {
				put(scratchGroup(&v.domainGroups, x.ClientDomains, key), r)
			}
		}
	} else if proxy != "" {
		for _, r := range rows.proxyDomains {
			if names[r.group] == proxy {
				put(scratchGroup(&v.domainGroups, x.ProxyDomains, proxy), r)
			}
		}
	}
	if all || len(clients) > 0 || proxy != "" {
		v.proxies = scratchSlice(v.proxies, len(rows.clientProxies))
		for j, r := range rows.clientProxies {
			key := names[r.group]
			if !all && !clients[key] && names[r.key] != proxy {
				continue
			}
			v.proxies[j] = ProxyBucketStat{Down: r.down, Up: r.up, Conns: r.conns, Chain: names[r.detail], IsProxy: r.proxy}
			scratchGroup(&v.proxyGroups, x.ClientProxies, key)[names[r.key]] = &v.proxies[j]
		}
	}
	return x
}
