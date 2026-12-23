package main

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/netip"
	"time"

	"homelab-agent/internal/bridge"
	gw "homelab-agent/internal/gateway"
	hw "homelab-agent/internal/hardware"
	"homelab-agent/internal/insights"
	"homelab-agent/internal/ops"
	"homelab-agent/internal/policy"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/traffic"
)

// Test-only compatibility wrappers kept out of production binaries so deadcode
// reports zero unreachable functions while legacy root tests remain intact.

func classifyAppCategory(host string) string {
	return insights.ClassifyAppCategory(host, activeSite())
}

type appInsightsAggregator struct {
	inner *insights.AppInsightsAggregator
}

func newAppInsightsAggregator(timelineOrder []int64, slotLabels map[int64]string) *appInsightsAggregator {
	return &appInsightsAggregator{
		inner: insights.NewAppInsightsAggregator(timelineOrder, slotLabels, activeSite()),
	}
}

func (a *appInsightsAggregator) addDomain(slotTs int64, host string, down, up uint64, conns uint32, egress, rule string, isProxy bool) {
	a.inner.AddDomain(slotTs, host, down, up, conns, egress, rule, isProxy)
}

func (a *appInsightsAggregator) addClientDomain(clientKey, clientMAC, host string, down, up uint64, conns uint32, isProxy bool) {
	a.inner.AddClientDomain(clientKey, clientMAC, host, down, up, conns, isProxy)
}

func (a *appInsightsAggregator) build(timelineOrder []int64, ipNames map[string]string) AppInsightsPayload {
	return a.inner.Build(timelineOrder, ipNames)
}

func newCtlDeviceBook(d string) *ctlDeviceBook {
	return wrapBook(policy.NewDeviceBookAt(dataFile(d, "control-devices.json")))
}

func rescueCert(p string) (tls.Certificate, error) {
	return policy.RescueCert(p, rescueHost, activeSite())
}

func rescueHandler(s *safeops.Store) http.Handler {
	return policy.RescueHandler(s, rescueCfg)
}

func (b dbBridge) syncClientEventsToDB(e []ClientEvent) {
	bridge.SyncClientEvents(b.a.bh(), e)
}

func (t *probeTrace) snapshot() []wanObservation { return t.Snapshot() }

type healthAcc struct {
	healthHour
	traffic bool
}

func (a *healthAcc) add(x healthHour) {
	acc := gw.HealthAcc{HealthHour: a.healthHour, Traffic: a.traffic}
	acc.Add(x)
	a.healthHour, a.traffic = acc.HealthHour, acc.Traffic
}

func (a *healthAcc) point(ts int64) HealthPoint {
	return (&gw.HealthAcc{HealthHour: a.healthHour, Traffic: a.traffic}).Point(ts)
}

func (h *HealthHistory) Record(now time.Time, ct, mihomo int, mihomoOnline bool, latencyMs float64, wanOnline bool) bool {
	return h.RecordWithWAN(now, ct, mihomo, mihomoOnline, latencyMs, wanOnline, true)
}

func (t *DirectGatewayTracker) MaintainDNSLog(ipToMac map[string]string, now time.Time) {
	t.PollDirectFlows(ipToMac, nil, now)
}

func buildLedger(s []inventorySection, p map[string]netip.Prefix, l, n []byte, now int64) dhcpLedger {
	return dhcpLedger{gw.BuildLedger(toSecs(s), p, l, n, now)}
}

func (d upnpDeps) status() gw.UPnPStatus { return d.gw().Status() }

type wanJournal struct {
	dir      string
	audit    func(wanTimelineEvent)
	onChange func()
	inner    *gw.WANJournal
}

func (j *wanJournal) load(t time.Time) error {
	if j.inner == nil {
		j.inner = &gw.WANJournal{Dir: j.dir, Audit: j.audit, OnChange: j.onChange}
	}
	_, err := j.inner.Observe(t, wanAssignment{})
	j.onChange = j.inner.OnChange
	return err
}

func (j *wanJournal) observe(t time.Time, e wanAssignment) (*wanAddressSummary, error) {
	if j.inner == nil {
		j.inner = &gw.WANJournal{Dir: j.dir, Audit: j.audit, OnChange: j.onChange}
	}
	return j.inner.Observe(t, e)
}

func is5GClient(c apClientInfo) bool { return hw.Is5GClient(c.Ifname, c.Band) }

func (h *dockerHistory) loadLocked() {
	h.inner.SetPath(h.path)
	_ = h.inner.Points("")
}

func (h *dockerHistory) points(name string) []dockerHistPoint {
	h.inner.SetPath(h.path)
	return h.inner.Points(name)
}

func (h *dockerHistory) observe(t time.Time, s map[string]dockerStatSample) []byte {
	h.inner.SetPath(h.path)
	return h.inner.Observe(t, toDS(s))
}

func (d dockerBridge) auditContainerChanges(t time.Time, s map[string]dockerStatSample) {
	d.dh().AuditContainerChanges(t, toDS(s), d.a.recordAudit)
}

func (r *IPVendorResolver) save() error { return r.IPVendorResolver.Save() }

func (c *captureStore) put(n string, d []byte) string {
	c.SetOnChange(func(id string, b []byte, t *time.Timer) { c.id, c.data, c.timer = id, b, t })
	return c.Put(n, d)
}

func (c *captureStore) take(id string) (string, []byte, bool) { return c.Take(id) }

func (o opsBridge) createSnapshot(n string) (*configSnapshot, error) {
	return ops.CreateSnapshot(o.snapshotDir(), snapshotResources, n)
}

type cancellableReader struct {
	ctx context.Context
	r   traffic.Reader
}

func (r cancellableReader) Read(p []byte) (int, error) { return traffic.ReadCtx(r.ctx, r.r, p) }

func (tc *TrafficCollector) pollOnce(a *Agent) { tc.Collector.PollOnce(tc.pollDeps(a)) }

func (tc *TrafficCollector) queueMinuteLocked(b *TrafficMinuteBucket) { tc.Queue(tc.pendingSeal, b) }
