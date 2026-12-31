package traffic

import (
	"math"
	"time"

	"homelab-agent/internal/model"
)

const rateCapacity = 1200

func safeRateInt64(delta uint64, dt float64) int64 {
	if !(dt > 0) || math.IsInf(dt, 0) {
		return 0
	}
	v := math.Round(float64(delta) / dt)
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	const maxSafeFloatForInt64 = float64(uint64(1) << 63)
	if v >= maxSafeFloatForInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func proportionalShare(total, num, den uint64) uint64 {
	if total == 0 || den == 0 || num == 0 {
		return 0
	}
	if num >= den {
		return total
	}
	share := uint64(float64(total) * (float64(num) / float64(den)))
	if share > total {
		return total
	}
	return share
}

func appendRate(series []model.RateSample, now time.Time, dt float64, tx, rx, prevTx, prevRx uint64) []model.RateSample {
	if !(dt >= 0.2 && dt <= 6) || tx < prevTx || rx < prevRx {
		return nil
	}
	series = series[max(0, len(series)-(rateCapacity-1)):]
	return append(series, model.RateSample{At: now.UnixMilli(), Up: safeRateInt64(tx-prevTx, dt), Down: safeRateInt64(rx-prevRx, dt)})
}

func recordBucketDimensions(
	bk *TrafficMinuteBucket,
	clientKey, host, dstIP, egress, chainLabel, ruleKey, country, netProto string,
	isProxy, preserveExistingChain bool,
	dDown, dUp uint64, inc uint32,
) {
	// Bounded acquisition caps prevent high-cardinality bursts inside active minute
	if host != "" {
		ds, ok := bk.Domains[host]
		if !ok && len(bk.Domains) < 256 {
			ds = &DomainBucketStat{}
			bk.Domains[host] = ds
		}
		if ds == nil {
			bk.DomainsTruncated = true
		} else {
			ds.Down += dDown
			ds.Up += dUp
			ds.Conns += inc
			ds.Egress = egress
			ds.Rule = ruleKey
			if country != "" {
				ds.Country = country
			}
			ds.IsProxy = isProxy
		}
	}

	cs, ok := bk.Clients[clientKey]
	if !ok && len(bk.Clients) < 128 {
		cs = &ClientBucketStat{}
		bk.Clients[clientKey] = cs
	}
	if cs != nil {
		cs.Conns += inc
		if netProto == "UDP" {
			cs.UDPConns += inc
		} else {
			cs.TCPConns += inc
		}
		if isProxy {
			cs.ProxyDown += dDown
			cs.ProxyUp += dUp
		} else {
			cs.DirectDown += dDown
			cs.DirectUp += dUp
		}
	}

	ps, ok := bk.Proxies[egress]
	if !ok && len(bk.Proxies) < 64 {
		ps = &ProxyBucketStat{}
		bk.Proxies[egress] = ps
	}
	if ps != nil {
		ps.Down += dDown
		ps.Up += dUp
		ps.Conns += inc
		ps.IsProxy = isProxy
		if !preserveExistingChain || ps.Chain == "" {
			ps.Chain = chainLabel
		}
	}

	rs, ok := bk.Rules[ruleKey]
	if !ok && len(bk.Rules) < 128 {
		rs = &RuleBucketStat{}
		bk.Rules[ruleKey] = rs
	}
	if rs != nil {
		rs.Down += dDown
		rs.Up += dUp
		rs.Conns += inc
		rs.Egress = egress
		rs.IsProxy = isProxy
	}

	if dstIP != "" {
		is, ok := bk.DstIPs[dstIP]
		if !ok && len(bk.DstIPs) < 256 {
			is = &DstIPBucketStat{}
			bk.DstIPs[dstIP] = is
		}
		if is != nil {
			is.Down += dDown
			is.Up += dUp
			is.Conns += inc
			is.Egress = egress
			is.IsProxy = isProxy
			is.Proto = netProto
			if host != "" && host != dstIP {
				is.Host = host
			}
		}
	}

	recordBucketCrossDims(bk, cs, clientKey, host, egress, chainLabel, ruleKey, isProxy, dDown, dUp, inc)
}

func recordBucketCrossDims(
	bk *TrafficMinuteBucket,
	cs *ClientBucketStat,
	clientKey, host, egress, chainLabel, ruleKey string,
	isProxy bool,
	dDown, dUp uint64, inc uint32,
) {
	cpm, ok := bk.ClientProxies[clientKey]
	if !ok && len(bk.ClientProxies) < 128 {
		cpm = make(map[string]*ProxyBucketStat, 4)
		bk.ClientProxies[clientKey] = cpm
	}
	if cpm != nil {
		cps, ok := cpm[egress]
		if !ok && len(cpm) < 24 {
			cps = &ProxyBucketStat{}
			cpm[egress] = cps
		}
		if cps != nil {
			cps.Down += dDown
			cps.Up += dUp
			cps.Conns += inc
			cps.IsProxy = isProxy
			cps.Chain = chainLabel
		}
	}
	if host == "" {
		return
	}
	cdm, ok := bk.ClientDomains[clientKey]
	if !ok && len(bk.ClientDomains) < 128 {
		cdm = make(map[string]*DomainBucketStat, 8)
		bk.ClientDomains[clientKey] = cdm
	}
	if cdm != nil {
		cds, ok := cdm[host]
		if !ok && len(cdm) < 48 {
			cds = &DomainBucketStat{}
			cdm[host] = cds
		}
		if cds == nil && cs != nil {
			cs.DomainsTruncated = true
		}
		if cds != nil {
			cds.Down += dDown
			cds.Up += dUp
			cds.Conns += inc
			cds.Egress = egress
			cds.Rule = ruleKey
			cds.IsProxy = isProxy
		}
	}

	pdm, ok := bk.ProxyDomains[egress]
	if !ok && len(bk.ProxyDomains) < 64 {
		pdm = make(map[string]*DomainBucketStat, 8)
		bk.ProxyDomains[egress] = pdm
	}
	if pdm != nil {
		pds, ok := pdm[host]
		if !ok && len(pdm) < 48 {
			pds = &DomainBucketStat{}
			pdm[host] = pds
		}
		if pds != nil {
			pds.Down += dDown
			pds.Up += dUp
			pds.Conns += inc
			pds.Egress = egress
			pds.Rule = ruleKey
			pds.IsProxy = isProxy
		}
	}
}

func updateProxyRateHistory(summary, previous *LiveMihomoConnSummary, now time.Time, rawDt float64, baseline bool, tick *trafficTickState) {
	// Use only deltas attributed to observed proxy connections. The accounting
	// reconciliation below estimates short-lived traffic and must not inflate
	// the live chart. The core counter also guards against a reset or a gap.
	history := previous.ProxyRates
	if previous.ProxyRatePending && len(history) > 0 && now.UnixMilli()-history[len(history)-1].At > 60000 {
		history = nil
	}
	if baseline && previous.ProxyRatePending && len(history) > 0 {
		// Graceful restart: retain the graph, but never present the cached
		// endpoint or a zero as a reading while establishing a new baseline.
		summary.ProxyRates = history
		summary.ProxyRatePending = true
	} else if !baseline && len(summary.Rates) > 0 {
		summary.ProxyRates = appendRate(append([]model.RateSample(nil), history...), now, rawDt, tick.proxyUp, tick.proxyDown, 0, 0)
	}
}

func reconcileMihomoTotalsLocked(bk *TrafficMinuteBucket, totDownDelta, totUpDelta uint64, tick *trafficTickState) {
	sumConnDown := tick.proxyDown + tick.directDown + tick.unassignedDown
	if totDownDelta > sumConnDown {
		excess := totDownDelta - sumConnDown
		tick.mutated = true
		if sumConnDown > 0 {
			pShare := proportionalShare(excess, tick.proxyDown, sumConnDown)
			bk.ProxyDown += pShare
			bk.DirectDown += excess - pShare
		} else {
			bk.DirectDown += excess
		}
	}
	sumConnUp := tick.proxyUp + tick.directUp + tick.unassignedUp
	if totUpDelta > sumConnUp {
		excess := totUpDelta - sumConnUp
		tick.mutated = true
		if sumConnUp > 0 {
			pShare := proportionalShare(excess, tick.proxyUp, sumConnUp)
			bk.ProxyUp += pShare
			bk.DirectUp += excess - pShare
		} else {
			bk.DirectUp += excess
		}
	}
}

func recordDirectFlowsLocked(bk *TrafficMinuteBucket, directFlows []DirectFlowEntry, tick *trafficTickState) {
	const (
		gwEgress = "DIRECT"
		gwChain  = "网关直连"
		gwRule   = "GatewayDirect (内核直连)"
	)
	for _, df := range directFlows {
		if !df.IsNew && df.DeltaDown == 0 && df.DeltaUp == 0 {
			continue
		}
		tick.mutated = true
		dDown, dUp := df.DeltaDown, df.DeltaUp
		var inc uint32
		if df.IsNew {
			inc = 1
			bk.Conns++
			if df.Network == "UDP" {
				bk.UDPConns++
			} else {
				bk.TCPConns++
			}
		}
		bk.Countries.add(df.Country, CountryStat{Direct: dDown + dUp, Down: dDown, Up: dUp, Conns: uint64(inc)})
		if df.Country != "" {
			tick.countryActive[df.Country]++
			tick.countryDown[df.Country] += dDown
			tick.countryUp[df.Country] += dUp
		}
		clientKey := df.ClientMAC
		if clientKey == "" {
			clientKey = df.SourceIP
		}
		if df.SourceIP != "" {
			tick.clientDown[df.SourceIP] += dDown
			tick.clientUp[df.SourceIP] += dUp
		}
		if clientKey != "" && clientKey != df.SourceIP {
			tick.clientDown[clientKey] += dDown
			tick.clientUp[clientKey] += dUp
		}
		bk.DirectDown += dDown
		bk.DirectUp += dUp
		tick.directDown += dDown
		tick.directUp += dUp

		recordBucketDimensions(bk, clientKey, df.Host, df.DestinationIP, gwEgress, gwChain, gwRule, df.Country, df.Network, false, true, dDown, dUp, inc)
	}
}

func (tc *Collector) updateLiveRatesLocked(summary *LiveMihomoConnSummary, now time.Time, dtSec float64, baseline, gapDetected bool, tick *trafficTickState) {
	if !gapDetected && dtSec > 0 {
		tc.decayAndBlendClientRatesLocked(dtSec, tick)
		tc.decayAndBlendCountryRatesLocked(now, dtSec, tick)
	}
	clientRxSnap := make(map[string]float64, len(tc.clientLive))
	clientTxSnap := make(map[string]float64, len(tc.clientLive))
	for k, v := range tc.clientLive {
		if v[0] >= 0.00008 {
			clientRxSnap[k] = round4(v[0])
		}
		if v[1] >= 0.00008 {
			clientTxSnap[k] = round4(v[1])
		}
	}
	summary.ClientRxMbps = clientRxSnap
	summary.ClientTxMbps = clientTxSnap

	proxyRateBps := float64(tick.proxyDown+tick.proxyUp) / dtSec
	directRateBps := float64(tick.directDown+tick.directUp) / dtSec
	summary.ProxyRateMbps = (proxyRateBps * 8) / 1_000_000
	summary.DirectRateMbps = (directRateBps * 8) / 1_000_000

	// Keep comparison bars on the same valid intervals as the proxy graph.
	if !baseline && len(summary.ProxyRates) > 0 {
		pt := TrafficRatePoint{
			Time:          now.In(cstZone).Format("15:04:05"),
			Ts:            now.Unix(),
			ProxyDownBps:  float64(tick.proxyDown) / dtSec,
			ProxyUpBps:    float64(tick.proxyUp) / dtSec,
			DirectDownBps: float64(tick.directDown) / dtSec,
			DirectUpBps:   float64(tick.directUp) / dtSec,
			ActiveConns:   tc.ActiveConns,
		}
		tc.Rates = append(tc.Rates, pt)
		if len(tc.Rates) > 90 {
			tc.Rates = tc.Rates[len(tc.Rates)-90:]
		}
	}
}

func (tc *Collector) decayAndBlendClientRatesLocked(dtSec float64, tick *trafficTickState) {
	if tc.clientLive == nil {
		tc.clientLive = make(map[string][2]float64, 32)
	}
	seenKeys := make(map[string]struct{}, len(tick.clientDown)+len(tick.clientUp))
	for k := range tick.clientDown {
		seenKeys[k] = struct{}{}
	}
	for k := range tick.clientUp {
		seenKeys[k] = struct{}{}
	}
	for k, prev := range tc.clientLive {
		if _, active := seenKeys[k]; !active {
			nr := prev[0] * 0.55
			nt := prev[1] * 0.55
			if nr < 0.00008 && nt < 0.00008 {
				delete(tc.clientLive, k)
			} else {
				tc.clientLive[k] = [2]float64{nr, nt}
			}
		}
	}
	for k := range seenKeys {
		rxM := (float64(tick.clientDown[k]) * 8.0) / dtSec / 1_000_000.0
		txM := (float64(tick.clientUp[k]) * 8.0) / dtSec / 1_000_000.0
		prev := tc.clientLive[k]
		if prev[0] > 0 || prev[1] > 0 {
			rxM = rxM*0.7 + prev[0]*0.3
			txM = txM*0.7 + prev[1]*0.3
		}
		tc.clientLive[k] = [2]float64{rxM, txM}
	}
}

func (tc *Collector) decayAndBlendCountryRatesLocked(now time.Time, dtSec float64, tick *trafficTickState) {
	if tc.countryLive == nil {
		tc.countryLive = make(map[string]CountryLiveRate, 16)
	}
	seenCountries := make(map[string]struct{}, len(tick.countryActive)+len(tick.countryDown)+len(tick.countryUp))
	for cc := range tick.countryActive {
		seenCountries[cc] = struct{}{}
	}
	for cc := range tick.countryDown {
		seenCountries[cc] = struct{}{}
	}
	for cc := range tick.countryUp {
		seenCountries[cc] = struct{}{}
	}
	for cc, prev := range tc.countryLive {
		if _, active := seenCountries[cc]; !active {
			nd := prev.DownBps * 0.5
			nu := prev.UpBps * 0.5
			if nd < 16 && nu < 16 {
				delete(tc.countryLive, cc)
			} else {
				tc.countryLive[cc] = CountryLiveRate{DownBps: nd, UpBps: nu, ActiveConns: 0}
			}
		}
	}
	for cc := range seenCountries {
		dBps := float64(tick.countryDown[cc]) / dtSec
		uBps := float64(tick.countryUp[cc]) / dtSec
		prev := tc.countryLive[cc]
		if prev.DownBps > 0 || prev.UpBps > 0 {
			dBps = dBps*0.7 + prev.DownBps*0.3
			uBps = uBps*0.7 + prev.UpBps*0.3
		}
		tc.countryLive[cc] = CountryLiveRate{
			DownBps:     dBps,
			UpBps:       uBps,
			ActiveConns: tick.countryActive[cc],
		}
	}
	tc.countryLiveAt = now
}

func notifyAutopilotPassive(fn func(userProxyMbps float64, leafMbps map[string]float64, gap bool), tick *trafficTickState, dtSec float64, gapDetected bool) {
	if fn == nil {
		return
	}
	var leafMbps map[string]float64
	var userProxyMbps float64
	if !gapDetected && dtSec > 0 {
		userProxyMbps = (float64(tick.userProxyBytes) * 8.0) / dtSec / 1_000_000.0
		if len(tick.leafDown) > 0 {
			leafMbps = make(map[string]float64, len(tick.leafDown))
			for leaf, b := range tick.leafDown {
				leafMbps[leaf] = (float64(b) * 8.0) / dtSec / 1_000_000.0
			}
		}
	}
	fn(userProxyMbps, leafMbps, gapDetected || dtSec > 6.0)
}
