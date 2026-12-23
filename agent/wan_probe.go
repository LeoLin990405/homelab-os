package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"homelab-agent/internal/config"
	gw "homelab-agent/internal/gateway"
)

// The probe uses ICMP because a transparent proxy on the router answers local
// TCP connections (port 53 above all) itself: they succeed in under a
// millisecond even while the line is down.

// Asked when the configured hosts stay silent, so that one resolver being down
// is not reported as an outage.
var wanProbeSpares = []string{"1.1.1.1", "8.8.8.8"}

const procRouteFile = "/proc/net/route"

// wanProbeHosts lists the hosts that prove the line is up, the preferred first.
// Only public addresses count: a LAN address, or a name the local DNS points at
// one, answers whether or not the line works.
func wanProbeHosts(site *config.SiteConfig) []string {
	var raw []string
	if site != nil {
		raw = append(raw, site.ProbeTargets.PingHosts...)
	}
	raw = append(raw, os.Getenv("HOMELAB_WAN_PROBE_TARGET"))
	raw = append(raw, wanProbeSpares...)
	seen := make(map[string]bool, len(raw))
	var out []string
	for _, h := range raw {
		h = strings.TrimSpace(h)
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		h = strings.Trim(h, "[]")
		if ip := net.ParseIP(h); ip == nil || !publicIP(ip) || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

func publicIP(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// carrierGateway returns the next hop of the default route when it belongs to
// the carrier. Behind a routing modem the next hop is the modem, which says
// nothing about the line, so there is none.
func carrierGateway(routes string) string {
	best, bestMetric := "", ""
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line) // Iface Destination Gateway Flags RefCnt Use Metric Mask ...
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, binary.LittleEndian.Uint32(b))
		if len(f[6]) < len(bestMetric) || (len(f[6]) == len(bestMetric) && f[6] < bestMetric) || bestMetric == "" {
			best, bestMetric = "", f[6]
			if publicIP(ip) {
				best = ip.String()
			}
		}
	}
	return best
}

// noRouteTo reports that the kernel has no way out to host. Connecting a UDP
// socket only looks up the route, nothing is sent.
func noRouteTo(host string) bool {
	conn, err := net.Dial("udp", net.JoinHostPort(host, "9"))
	if err == nil {
		_ = conn.Close()
		return false
	}
	return errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETDOWN)
}

type wanMeasurement struct {
	Measured bool // false: ping could not run, which says nothing about the line
	Online   bool
	Ms       float64
}

// pingLine asks the preferred host, and calls the line down only when a
// second round is lost to every host as well. A host that could not be asked
// leaves the answer open.
func pingLine(ctx context.Context, hosts []string, ping gw.PingFunc, noRoute func(string) bool) wanMeasurement {
	if len(hosts) == 0 {
		return wanMeasurement{}
	}
	if ms, state := ping(ctx, hosts[0]); state == gw.PingOK {
		return wanMeasurement{Measured: true, Online: true, Ms: ms}
	}
	type reply struct {
		ms    float64
		state string
	}
	replies := make([]reply, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		go func(i int, h string) {
			defer recoverTask("wan-probe")
			defer wg.Done()
			ms, state := ping(ctx, h)
			if state == gw.PingUnavailable && noRoute(h) {
				state = gw.PingTimeout
			}
			replies[i] = reply{ms, state}
		}(i, h)
	}
	wg.Wait()
	lost := 0
	for _, r := range replies {
		if r.state == gw.PingOK {
			return wanMeasurement{Measured: true, Online: true, Ms: r.ms}
		}
		if r.state == gw.PingTimeout {
			lost++
		}
	}
	return wanMeasurement{Measured: lost == len(hosts)}
}

func (a *Agent) probeWAN() {
	ctx := a.life.ctx
	ping := a.rates.wanPing
	if ping == nil {
		ping = gw.ICMPPing
	}
	var hop *float64
	var wg sync.WaitGroup
	if routes, err := os.ReadFile(procRouteFile); err == nil {
		if gateway := carrierGateway(string(routes)); gateway != "" {
			wg.Add(1)
			go func() {
				defer recoverTask("wan-hop")
				defer wg.Done()
				if ms, state := ping(ctx, gateway); state == gw.PingOK {
					hop = &ms
				}
			}()
		}
	}
	got := pingLine(ctx, wanProbeHosts(a.siteConfig()), ping, noRouteTo)
	wg.Wait()
	if ctx.Err() != nil {
		return // shutting down: a killed ping measured nothing
	}
	a.rates.mu.Lock()
	a.rates.wanHopMs = hop
	if !got.Measured {
		a.rates.mu.Unlock()
		return
	}
	// Record one observation per completed probe, regardless of UI refreshes.
	now := time.Now()
	sys := SystemTelemetry{WanOnline: got.Online}
	if got.Online {
		sys.WanLatencyMs = &got.Ms
	}
	a.recordWAN(now.UnixMilli(), sys)
	a.rates.mu.Unlock()
	if a.sub.health != nil {
		a.sub.health.probes.record(wanObservation{At: now.Unix(), OK: got.Online}, (gatewayBridge{a}).auditWAN)
	}
}

// wanLatencies returns the last measurements for telemetry: to the internet and
// to the carrier's gateway, nil when unknown. Call with rates.mu held.
func (s *agentRateState) wanLatencies(now time.Time) (internet, carrier *float64) {
	if !s.wanProbeOnline || !s.wanProbeFresh(now) {
		return nil, nil
	}
	v := s.wanLatencyMs
	if s.wanHopMs != nil {
		h := *s.wanHopMs
		carrier = &h
	}
	return &v, carrier
}

const wanProbeMaxAge = time.Minute

// lineDown reports that a recent probe reached nothing. Call with rates.mu held.
func (s *agentRateState) lineDown(now time.Time) bool {
	return !s.wanProbeOnline && s.wanProbeFresh(now)
}

func (s *agentRateState) wanProbeFresh(now time.Time) bool {
	return !s.wanProbeAt.IsZero() && now.Sub(s.wanProbeAt) <= wanProbeMaxAge
}
