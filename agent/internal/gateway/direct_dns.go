package gateway

import (
	"bufio"
	"bytes"
	"io"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"
)

func (t *DirectGatewayTracker) ingestDnsmasqLogLocked(ipToMac map[string]string, now time.Time) {
	f, err := os.OpenFile(t.DNSLogPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if !os.IsNotExist(err) {
			t.lastDNSErr = err.Error()
		} else if !t.DNSMissing {
			// Absent is never the same as quiet, also when it has not been there yet.
			t.DNSMissing = true
			if t.DNSIno != 0 {
				// The log existed before. Report the hole once and start over when it returns.
				t.dnsLogGapLocked(now, "missing")
			}
		}
		return
	}
	t.DNSMissing = false
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		if err != nil {
			t.lastDNSErr = err.Error()
		} else {
			t.lastDNSErr = "dns log is not a regular file"
		}
		return
	}

	dev, ino, hasStat := fileDevIno(fi)
	size := fi.Size()
	t.checkDNSLogContinuityLocked(f, dev, ino, hasStat, size, now)
	if hasStat {
		t.dnsDev = dev
		t.DNSIno = ino
	}

	isInitialRead := !t.dnsBootDone
	if size > t.dnsOffset {
		if !t.readDnsmasqDeltaLocked(f, size, ipToMac, now, isInitialRead) {
			_ = f.Close()
			return
		}
	}
	t.dnsBootDone = true
	t.lastDNSErr = ""
	t.dnsLastRead = now
	_ = f.Close()

	if t.MaxDNSLogBytes > 0 && size >= t.MaxDNSLogBytes {
		t.truncateDnsmasqLogLocked(dev, ino, hasStat)
	}
	t.pruneDNSCachesLocked(now)
}

func (t *DirectGatewayTracker) checkDNSLogContinuityLocked(f *os.File, dev, ino uint64, hasStat bool, size int64, now time.Time) {
	switch {
	case hasStat && t.DNSIno != 0 && (dev != t.dnsDev || ino != t.DNSIno):
		t.dnsLogGapLocked(now, "replaced")
	case size < t.dnsOffset:
		t.dnsLogGapLocked(now, "truncated")
	case t.dnsOffset > 0 && len(t.dnsAnchor) > 0:
		// Emptied and refilled past the old offset between two reads.
		var tail [dnsAnchorBytes]byte
		n := len(t.dnsAnchor)
		if _, rerr := f.ReadAt(tail[:n], t.dnsOffset-int64(n)); rerr != nil || !bytes.Equal(tail[:n], t.dnsAnchor) {
			t.dnsLogGapLocked(now, "rewritten")
		}
	}
}

func (t *DirectGatewayTracker) readDnsmasqDeltaLocked(f *os.File, size int64, ipToMac map[string]string, now time.Time, isInitialRead bool) bool {
	if t.dnsOffset > 0 {
		if _, serr := f.Seek(t.dnsOffset, io.SeekStart); serr != nil {
			t.lastDNSErr = serr.Error()
			return false
		}
	}
	// Limit work to the size sampled at open. Keep an unfinished record across
	// our own ftruncate, discard oversized records up to the next newline.
	t.dnsReader.Reset(io.LimitReader(f, size-t.dnsOffset))
	for {
		part, rerr := t.dnsReader.ReadSlice('\n')
		t.dnsOffset += int64(len(part))
		if len(part) >= dnsAnchorBytes {
			t.dnsAnchor = append(t.dnsAnchor[:0], part[len(part)-dnsAnchorBytes:]...)
		} else if len(part) > 0 {
			keep := min(len(t.dnsAnchor), dnsAnchorBytes-len(part))
			t.dnsAnchor = append(append(make([]byte, 0, dnsAnchorBytes), t.dnsAnchor[len(t.dnsAnchor)-keep:]...), part...)
		}
		if len(part)+len(t.dnsPartial) > maxDNSLine {
			t.dnsDiscard = true
		}
		if !t.dnsDiscard {
			if len(t.dnsPartial) > 0 || rerr != nil {
				t.dnsPartial = append(t.dnsPartial, part...)
				part = t.dnsPartial
			}
			if rerr == nil {
				t.parseDnsmasqLineLocked(string(part), ipToMac, now, isInitialRead)
			}
		}
		if rerr == nil {
			t.dnsPartial = t.dnsPartial[:0]
			t.dnsDiscard = false
			continue
		}
		if rerr == bufio.ErrBufferFull {
			continue
		}
		if rerr != io.EOF {
			t.lastDNSErr = rerr.Error()
			return false
		}
		return true
	}
}

// truncateDnsmasqLogLocked performs ujail-safe in-place truncation.
// OpenWrt ujail bind-mounts `/tmp/dnsmasq-queries.log` as a single file inode, and dnsmasq
// opens it with O_APPEND. Truncating in-place via O_WRONLY|O_NOFOLLOW + ftruncate(0) preserves
// the exact inode, requires zero signals, never leaves deleted FDs, and never breaks the jail.
func (t *DirectGatewayTracker) truncateDnsmasqLogLocked(dev, ino uint64, hasStat bool) {
	wf, werr := os.OpenFile(t.DNSLogPath, os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if werr != nil {
		t.lastDNSErr = "truncate open failed: " + werr.Error()
		return
	}
	defer wf.Close()
	wfi, serr := wf.Stat()
	wdev, wino, whas := fileDevIno(wfi)
	if serr != nil || !wfi.Mode().IsRegular() || !hasStat || !whas || wdev != dev || wino != ino {
		t.lastDNSErr = "dns log changed during truncation"
	} else if wfi.Size() == t.dnsOffset {
		if terr := wf.Truncate(0); terr != nil {
			t.lastDNSErr = "ftruncate failed: " + terr.Error()
		} else {
			t.dnsOffset = 0
			t.dnsAnchor = t.dnsAnchor[:0]
			t.TruncateCount++
		}
	}
}

// dnsLogGapLocked restarts the tail after bytes were lost to another writer.
func (t *DirectGatewayTracker) dnsLogGapLocked(now time.Time, reason string) {
	t.dnsOffset = 0
	t.dnsAnchor = t.dnsAnchor[:0]
	t.dnsPartial = t.dnsPartial[:0]
	t.dnsDiscard = false
	if reason != "missing" {
		t.foreignCount++
		t.foreignAt = now
	}
	if t.DNSObs != nil {
		t.DNSObs.Gap(now, t.dnsLastRead, reason)
	}
}

func parseSyslogTimeApprox(line string, now time.Time) (time.Time, bool) {
	if len(line) < 15 {
		return time.Time{}, false
	}
	// Format: "Dec 14 22:41:14"
	parsed, err := time.ParseInLocation("Jan _2 15:04:05", line[:15], now.Location())
	if err != nil {
		return time.Time{}, false
	}
	ts := time.Date(now.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, now.Location())
	if ts.After(now.Add(24 * time.Hour)) {
		ts = ts.AddDate(-1, 0, 0)
	}
	return ts, true
}

func (t *DirectGatewayTracker) parseDnsmasqLineLocked(line string, ipToMac map[string]string, now time.Time, isInitialRead bool) {
	// Skip DHCP lines (`dnsmasq-dhcp[...]:`)
	idx := strings.Index(line, "dnsmasq[")
	if idx < 0 {
		return
	}
	lineTime := now
	if ts, ok := parseSyslogTimeApprox(line, now); ok {
		if isInitialRead && now.Sub(ts) > dnsStartupMaxAge {
			return
		}
		lineTime = ts
	}

	colon := strings.Index(line[idx:], "]: ")
	if colon < 0 {
		return
	}
	fields := strings.Fields(strings.TrimSpace(line[idx+colon+3:]))
	if len(fields) < 4 {
		return
	}

	qid := ""
	clientIP := ""
	pos := 0
	if isAllDigits(fields[0]) && strings.Contains(fields[1], "/") {
		qid = fields[0]
		if slash := strings.LastIndex(fields[1], "/"); slash > 0 {
			clientIP = CanonicalIPString(fields[1][:slash])
		}
		pos = 2
	}
	if len(fields) < pos+4 {
		return
	}

	action := fields[pos]
	if t.DNSObs != nil && !isInitialRead {
		t.DNSObs.Record(now, lineTime, qid, clientIP, strings.ToUpper(strings.TrimSpace(ipToMac[clientIP])), fields[pos:])
	}
	if strings.HasPrefix(action, "query[") && fields[pos+2] == "from" {
		dom := NormalizeDNSDomain(fields[pos+1])
		if fromIP := CanonicalIPString(fields[pos+3]); fromIP != "" {
			clientIP = fromIP
		}
		if qid != "" && clientIP != "" && dom != "" {
			mac := strings.ToUpper(strings.TrimSpace(ipToMac[clientIP]))
			qk := qid + "|" + clientIP
			if _, exists := t.recentQueries[qk]; !exists {
				t.recentQueryOrder = append(t.recentQueryOrder, qk)
			}
			t.recentQueries[qk] = dnsQueryRef{domain: dom, mac: mac, ts: lineTime}
			if len(t.recentQueries) > maxRecentDNSQueries {
				t.evictRecentQueriesLocked(now)
			}
		}
		return
	}

	if (action == "reply" || action == "cached" || action == "config") && fields[pos+2] == "is" {
		t.recordDNSReplyLocked(qid, clientIP, fields[pos+1], fields[pos+3], ipToMac, lineTime, now)
	}
}

func (t *DirectGatewayTracker) recordDNSReplyLocked(qid, clientIP, rawDomain, rawAddr string, ipToMac map[string]string, lineTime, now time.Time) {
	dstAddr, err := netip.ParseAddr(strings.TrimSpace(rawAddr))
	if err != nil {
		return
	}
	dstAddr = dstAddr.Unmap()
	if IsPrivateOrSpecialAddr(dstAddr) {
		return
	}

	dom := NormalizeDNSDomain(rawDomain)
	mac := ""
	if clientIP != "" {
		mac = strings.ToUpper(strings.TrimSpace(ipToMac[clientIP]))
	}
	if qid != "" && clientIP != "" {
		if ref, ok := t.recentQueries[qid+"|"+clientIP]; ok {
			if lineTime.Sub(ref.ts) <= dnsQueryMatchWindow && ref.ts.Sub(lineTime) <= 5*time.Second {
				if ref.mac != "" && mac != "" && ref.mac != mac {
					return
				}
				if ref.domain != "" {
					dom = ref.domain
				}
				if mac == "" {
					mac = ref.mac
				}
			}
		}
	}
	// Strict per-MAC attribution ONLY — never fall back to global cross-device cache.
	if dom == "" || mac == "" {
		return
	}
	key := macDNSKey{mac: mac, ip: dstAddr}
	t.dnsSeq++
	exp := lineTime.Add(dnsCacheTTL)
	if existing, ok := t.perMACDNS[key]; ok {
		ambig := (existing.ambiguous || existing.domain != dom) && lineTime.Before(existing.expiresAt)
		t.perMACDNS[key] = dnsCacheEntry{
			domain:    dom,
			updatedAt: lineTime,
			expiresAt: exp,
			ambiguous: ambig,
			seq:       t.dnsSeq,
		}
		return
	}
	t.perMACDNS[key] = dnsCacheEntry{
		domain:    dom,
		updatedAt: lineTime,
		expiresAt: exp,
		ambiguous: false,
		seq:       t.dnsSeq,
	}
	t.perMACOrder = append(t.perMACOrder, key)
	if len(t.perMACDNS) > maxPerMACDNSEntries {
		t.evictPerMACDNSLocked(now)
	}
}

func (t *DirectGatewayTracker) evictRecentQueriesLocked(now time.Time) {
	cutoff := now.Add(-dnsQueryMatchWindow)
	for len(t.recentQueryOrder) > 0 && (len(t.recentQueries) > maxRecentDNSQueries || len(t.recentQueryOrder) > maxRecentDNSQueries*2) {
		k := t.recentQueryOrder[0]
		t.recentQueryOrder = t.recentQueryOrder[1:]
		if ref, ok := t.recentQueries[k]; ok {
			if len(t.recentQueries) > maxRecentDNSQueries || ref.ts.Before(cutoff) {
				delete(t.recentQueries, k)
			}
		}
	}
	if len(t.recentQueries) > maxRecentDNSQueries {
		for k := range t.recentQueries {
			delete(t.recentQueries, k)
			if len(t.recentQueries) <= maxRecentDNSQueries*3/4 {
				break
			}
		}
		t.recentQueryOrder = t.recentQueryOrder[:0]
		for k := range t.recentQueries {
			t.recentQueryOrder = append(t.recentQueryOrder, k)
		}
	}
}

func (t *DirectGatewayTracker) evictPerMACDNSLocked(now time.Time) {
	for len(t.perMACOrder) > 0 && len(t.perMACDNS) > maxPerMACDNSEntries {
		k := t.perMACOrder[0]
		t.perMACOrder = t.perMACOrder[1:]
		delete(t.perMACDNS, k)
	}
	if len(t.perMACDNS) > maxPerMACDNSEntries {
		for k, v := range t.perMACDNS {
			if now.After(v.expiresAt) || len(t.perMACDNS) > maxPerMACDNSEntries {
				delete(t.perMACDNS, k)
			}
			if len(t.perMACDNS) <= maxPerMACDNSEntries*3/4 {
				break
			}
		}
		t.perMACOrder = t.perMACOrder[:0]
		for k := range t.perMACDNS {
			t.perMACOrder = append(t.perMACOrder, k)
		}
	}
}

func (t *DirectGatewayTracker) pruneDNSCachesLocked(now time.Time) {
	cutoff := now.Add(-dnsQueryMatchWindow)
	for len(t.recentQueryOrder) > 0 {
		k := t.recentQueryOrder[0]
		ref, ok := t.recentQueries[k]
		if !ok {
			t.recentQueryOrder = t.recentQueryOrder[1:]
			continue
		}
		if ref.ts.Before(cutoff) {
			delete(t.recentQueries, k)
			t.recentQueryOrder = t.recentQueryOrder[1:]
			continue
		}
		break
	}
	for len(t.perMACOrder) > 0 {
		k := t.perMACOrder[0]
		e, ok := t.perMACDNS[k]
		if !ok {
			t.perMACOrder = t.perMACOrder[1:]
			continue
		}
		if now.After(e.expiresAt) {
			delete(t.perMACDNS, k)
			t.perMACOrder = t.perMACOrder[1:]
			continue
		}
		break
	}
}

func (t *DirectGatewayTracker) LookupDomainLocked(mac string, dst netip.Addr, now time.Time) string {
	if mac == "" {
		return ""
	}
	e, ok := t.perMACDNS[macDNSKey{mac: mac, ip: dst.Unmap()}]
	if !ok || now.After(e.expiresAt) || e.ambiguous {
		return ""
	}
	return e.domain
}
