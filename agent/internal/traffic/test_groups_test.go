package traffic

import (
	"testing"

	"homelab-agent/internal/config"
)

func TestConfiguredTestGroupsAreNotUserTraffic(t *testing.T) {
	site := &config.SiteConfig{SpeedTest: config.SpeedTestConfig{ProxyGroup: "My Speed"}}
	site.Autopilot.Hosts = []config.AutopilotHost{{Protocols: []config.AutopilotProtocol{{ProbeGroup: "Check A"}}}}
	tc := &Collector{SiteFn: func() *config.SiteConfig { return site }}
	for chain, user := range map[string]bool{"My Speed": false, "Check A": false, "Video": true} {
		tick := newTrafficTickState()
		tick.testGroups = tc.testGroups()
		accountMihomoRouteTotals(NewActiveBucket(0), tick, LiveConnection{Chains: []string{"Exit", chain}}, "Exit", "app.example", true, 1000, 0, 1)
		if tick.proxyDown != 1000 || (tick.userProxyBytes == 1000) != user {
			t.Errorf("%s: proxy %d, user %d", chain, tick.proxyDown, tick.userProxyBytes)
		}
	}
}
