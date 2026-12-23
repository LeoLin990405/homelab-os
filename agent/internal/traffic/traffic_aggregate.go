package traffic

import (
	"maps"
	"sort"
)

func NewActiveBucket(minUnix int64) *TrafficMinuteBucket {
	return &TrafficMinuteBucket{
		MinuteUnix:    minUnix,
		Countries:     make(map[string]CountryStat, 8),
		Domains:       make(map[string]*DomainBucketStat, 32),
		Clients:       make(map[string]*ClientBucketStat, 16),
		Proxies:       make(map[string]*ProxyBucketStat, 8),
		Rules:         make(map[string]*RuleBucketStat, 16),
		DstIPs:        make(map[string]*DstIPBucketStat, 32),
		ClientDomains: make(map[string]map[string]*DomainBucketStat, 16),
		ClientProxies: make(map[string]map[string]*ProxyBucketStat, 16),
		ProxyDomains:  make(map[string]map[string]*DomainBucketStat, 8),
	}
}

func cloneBucket(src *TrafficMinuteBucket) *TrafficMinuteBucket {
	if src == nil {
		return nil
	}
	cp := &TrafficMinuteBucket{
		Countries:        maps.Clone(src.Countries),
		MinuteUnix:       src.MinuteUnix,
		DomainsTruncated: src.DomainsTruncated,
		ProxyDown:        src.ProxyDown,
		ProxyUp:          src.ProxyUp,
		DirectDown:       src.DirectDown,
		DirectUp:         src.DirectUp,
		Conns:            src.Conns,
		TCPConns:         src.TCPConns,
		UDPConns:         src.UDPConns,
		Domains:          make(map[string]*DomainBucketStat, len(src.Domains)),
		Clients:          make(map[string]*ClientBucketStat, len(src.Clients)),
		Proxies:          make(map[string]*ProxyBucketStat, len(src.Proxies)),
		Rules:            make(map[string]*RuleBucketStat, len(src.Rules)),
		DstIPs:           make(map[string]*DstIPBucketStat, len(src.DstIPs)),
		ClientDomains:    make(map[string]map[string]*DomainBucketStat, len(src.ClientDomains)),
		ClientProxies:    make(map[string]map[string]*ProxyBucketStat, len(src.ClientProxies)),
		ProxyDomains:     make(map[string]map[string]*DomainBucketStat, len(src.ProxyDomains)),
	}
	for k, v := range src.Domains {
		vv := *v
		cp.Domains[k] = &vv
	}
	for k, v := range src.Clients {
		vv := *v
		cp.Clients[k] = &vv
	}
	for k, v := range src.Proxies {
		vv := *v
		cp.Proxies[k] = &vv
	}
	for k, v := range src.Rules {
		vv := *v
		cp.Rules[k] = &vv
	}
	for k, v := range src.DstIPs {
		vv := *v
		cp.DstIPs[k] = &vv
	}
	for ck, m := range src.ClientDomains {
		nm := make(map[string]*DomainBucketStat, len(m))
		for k, v := range m {
			vv := *v
			nm[k] = &vv
		}
		cp.ClientDomains[ck] = nm
	}
	for ck, m := range src.ClientProxies {
		nm := make(map[string]*ProxyBucketStat, len(m))
		for k, v := range m {
			vv := *v
			nm[k] = &vv
		}
		cp.ClientProxies[ck] = nm
	}
	for pk, m := range src.ProxyDomains {
		nm := make(map[string]*DomainBucketStat, len(m))
		for k, v := range m {
			vv := *v
			nm[k] = &vv
		}
		cp.ProxyDomains[pk] = nm
	}
	return cp
}

// Seal-time compaction (called ONCE when a minute rolls over; never trims a still-growing minute).
func compactBucket(bk *TrafficMinuteBucket) {
	bk.DomainsTruncated = bk.DomainsTruncated || len(bk.Domains) > 60
	bk.Domains = trimDomainMap(bk.Domains, 60)
	bk.Clients = trimClientMap(bk.Clients, 128)
	bk.Proxies = trimProxyMap(bk.Proxies, 24)
	bk.Rules = trimRuleMap(bk.Rules, 40)
	bk.DstIPs = trimDstIPMap(bk.DstIPs, 40)
	for ck, m := range bk.ClientDomains {
		if c := bk.Clients[ck]; c != nil && len(m) > 16 {
			c.DomainsTruncated = true
		}
		bk.ClientDomains[ck] = trimDomainMap(m, 16)
	}
	for ck, m := range bk.ClientProxies {
		bk.ClientProxies[ck] = trimProxyMap(m, 12)
	}
	for pk, m := range bk.ProxyDomains {
		bk.ProxyDomains[pk] = trimDomainMap(m, 16)
	}
}

func mergeBuckets(base, add *TrafficMinuteBucket) *TrafficMinuteBucket {
	if base == nil {
		return cloneBucket(add)
	}
	if add == nil {
		return cloneBucket(base)
	}
	dst := cloneBucket(base)
	dst.Countries.merge(add.Countries)
	dst.DomainsTruncated = dst.DomainsTruncated || add.DomainsTruncated
	dst.ProxyDown += add.ProxyDown
	dst.ProxyUp += add.ProxyUp
	dst.DirectDown += add.DirectDown
	dst.DirectUp += add.DirectUp
	dst.Conns += add.Conns
	dst.TCPConns += add.TCPConns
	dst.UDPConns += add.UDPConns
	mergeBucketFlatMaps(dst, add)
	mergeBucketNestedMaps(dst, add)
	compactBucket(dst)
	return dst
}

func mergeBucketFlatMaps(dst, add *TrafficMinuteBucket) {
	for k, v := range add.Domains {
		if cur, ok := dst.Domains[k]; ok {
			cur.Down += v.Down
			cur.Up += v.Up
			cur.Conns += v.Conns
			if cur.Egress == "" {
				cur.Egress = v.Egress
			}
			if cur.Rule == "" {
				cur.Rule = v.Rule
			}
			if v.IsProxy {
				cur.IsProxy = true
			}
		} else {
			cp := *v
			dst.Domains[k] = &cp
		}
	}
	for k, v := range add.Clients {
		if cur, ok := dst.Clients[k]; ok {
			cur.ProxyDown += v.ProxyDown
			cur.ProxyUp += v.ProxyUp
			cur.DirectDown += v.DirectDown
			cur.DirectUp += v.DirectUp
			cur.TCPConns += v.TCPConns
			cur.UDPConns += v.UDPConns
			cur.DomainsTruncated = cur.DomainsTruncated || v.DomainsTruncated
			cur.Conns += v.Conns
		} else {
			cp := *v
			dst.Clients[k] = &cp
		}
	}
	for k, v := range add.Proxies {
		if cur, ok := dst.Proxies[k]; ok {
			cur.Down += v.Down
			cur.Up += v.Up
			cur.Conns += v.Conns
			if v.IsProxy {
				cur.IsProxy = true
			}
		} else {
			cp := *v
			dst.Proxies[k] = &cp
		}
	}
	for k, v := range add.Rules {
		if cur, ok := dst.Rules[k]; ok {
			cur.Down += v.Down
			cur.Up += v.Up
			cur.Conns += v.Conns
			if v.IsProxy {
				cur.IsProxy = true
			}
		} else {
			cp := *v
			dst.Rules[k] = &cp
		}
	}
	for k, v := range add.DstIPs {
		if cur, ok := dst.DstIPs[k]; ok {
			cur.Down += v.Down
			cur.Up += v.Up
			cur.Conns += v.Conns
			if cur.Host == "" {
				cur.Host = v.Host
			}
		} else {
			cp := *v
			dst.DstIPs[k] = &cp
		}
	}
}

func mergeBucketNestedMaps(dst, add *TrafficMinuteBucket) {
	for ck, dm := range add.ClientDomains {
		if dst.ClientDomains[ck] == nil {
			dst.ClientDomains[ck] = make(map[string]*DomainBucketStat, len(dm))
		}
		for k, v := range dm {
			if cur, ok := dst.ClientDomains[ck][k]; ok {
				cur.Down += v.Down
				cur.Up += v.Up
				cur.Conns += v.Conns
			} else {
				cp := *v
				dst.ClientDomains[ck][k] = &cp
			}
		}
	}
	for ck, pm := range add.ClientProxies {
		if dst.ClientProxies[ck] == nil {
			dst.ClientProxies[ck] = make(map[string]*ProxyBucketStat, len(pm))
		}
		for k, v := range pm {
			if cur, ok := dst.ClientProxies[ck][k]; ok {
				cur.Down += v.Down
				cur.Up += v.Up
				cur.Conns += v.Conns
			} else {
				cp := *v
				dst.ClientProxies[ck][k] = &cp
			}
		}
	}
	for pk, dm := range add.ProxyDomains {
		if dst.ProxyDomains[pk] == nil {
			dst.ProxyDomains[pk] = make(map[string]*DomainBucketStat, len(dm))
		}
		for k, v := range dm {
			if cur, ok := dst.ProxyDomains[pk][k]; ok {
				cur.Down += v.Down
				cur.Up += v.Up
				cur.Conns += v.Conns
			} else {
				cp := *v
				dst.ProxyDomains[pk][k] = &cp
			}
		}
	}
}

func trimDomainMap(m map[string]*DomainBucketStat, limit int) map[string]*DomainBucketStat {
	if len(m) <= limit {
		return m
	}
	type kv struct {
		k string
		v *DomainBucketStat
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		arr = append(arr, kv{k, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		ti, tj := arr[i].v.Down+arr[i].v.Up, arr[j].v.Down+arr[j].v.Up
		if ti != tj {
			return ti > tj
		}
		return arr[i].v.Conns > arr[j].v.Conns
	})
	out := make(map[string]*DomainBucketStat, limit)
	for i := 0; i < limit; i++ {
		out[arr[i].k] = arr[i].v
	}
	return out
}

func trimClientMap(m map[string]*ClientBucketStat, limit int) map[string]*ClientBucketStat {
	if len(m) <= limit {
		return m
	}
	type kv struct {
		k string
		v *ClientBucketStat
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		arr = append(arr, kv{k, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		ti := arr[i].v.ProxyDown + arr[i].v.ProxyUp + arr[i].v.DirectDown + arr[i].v.DirectUp
		tj := arr[j].v.ProxyDown + arr[j].v.ProxyUp + arr[j].v.DirectDown + arr[j].v.DirectUp
		if ti != tj {
			return ti > tj
		}
		return arr[i].v.Conns > arr[j].v.Conns
	})
	out := make(map[string]*ClientBucketStat, limit)
	for i := 0; i < limit; i++ {
		out[arr[i].k] = arr[i].v
	}
	return out
}

func trimProxyMap(m map[string]*ProxyBucketStat, limit int) map[string]*ProxyBucketStat {
	if len(m) <= limit {
		return m
	}
	type kv struct {
		k string
		v *ProxyBucketStat
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		arr = append(arr, kv{k, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		ti, tj := arr[i].v.Down+arr[i].v.Up, arr[j].v.Down+arr[j].v.Up
		if ti != tj {
			return ti > tj
		}
		return arr[i].v.Conns > arr[j].v.Conns
	})
	out := make(map[string]*ProxyBucketStat, limit)
	for i := 0; i < limit; i++ {
		out[arr[i].k] = arr[i].v
	}
	return out
}

func trimRuleMap(m map[string]*RuleBucketStat, limit int) map[string]*RuleBucketStat {
	if len(m) <= limit {
		return m
	}
	type kv struct {
		k string
		v *RuleBucketStat
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		arr = append(arr, kv{k, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		ti, tj := arr[i].v.Down+arr[i].v.Up, arr[j].v.Down+arr[j].v.Up
		if ti != tj {
			return ti > tj
		}
		return arr[i].v.Conns > arr[j].v.Conns
	})
	out := make(map[string]*RuleBucketStat, limit)
	for i := 0; i < limit; i++ {
		out[arr[i].k] = arr[i].v
	}
	return out
}

func trimDstIPMap(m map[string]*DstIPBucketStat, limit int) map[string]*DstIPBucketStat {
	if len(m) <= limit {
		return m
	}
	type kv struct {
		k string
		v *DstIPBucketStat
	}
	arr := make([]kv, 0, len(m))
	for k, v := range m {
		arr = append(arr, kv{k, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		ti, tj := arr[i].v.Down+arr[i].v.Up, arr[j].v.Down+arr[j].v.Up
		if ti != tj {
			return ti > tj
		}
		return arr[i].v.Conns > arr[j].v.Conns
	})
	out := make(map[string]*DstIPBucketStat, limit)
	for i := 0; i < limit; i++ {
		out[arr[i].k] = arr[i].v
	}
	return out
}
