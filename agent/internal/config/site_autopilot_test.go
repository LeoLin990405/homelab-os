package config

import "testing"

func TestAutopilotValidate(t *testing.T) {
	valid := func() AutopilotConfig {
		p := func(id string, port int) AutopilotProtocol {
			return AutopilotProtocol{ID: id, Label: id, NodeName: "node-" + id, ProbeGroup: "probe-" + id, Port: port}
		}
		return AutopilotConfig{
			Hosts: []AutopilotHost{{ID: "a", GroupName: "A", Label: "A", Tier: "core", Protocols: []AutopilotProtocol{p("x", 19101), p("y", 19102)}}},
			Lanes: []AutopilotLane{{ID: "core", GroupName: "Core", Label: "Core", PriorityHosts: []string{"A"}, EligibilityKey: "core"}},
		}
	}
	if err := (AutopilotConfig{}).Validate(); err != nil {
		t.Fatalf("an absent section means disabled, not invalid: %v", err)
	}
	if err := valid().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*AutopilotConfig){
		"duplicate port":    func(c *AutopilotConfig) { c.Hosts[0].Protocols[1].Port = 19101 },
		"port range":        func(c *AutopilotConfig) { c.Hosts[0].Protocols[0].Port = 70000 },
		"no protocol":       func(c *AutopilotConfig) { c.Hosts[0].Protocols = nil },
		"duplicate host":    func(c *AutopilotConfig) { c.Hosts = append(c.Hosts, c.Hosts[0]) },
		"unknown tier":      func(c *AutopilotConfig) { c.Hosts[0].Tier = "fast" },
		"sync without core": func(c *AutopilotConfig) { c.Lanes[0].ID, c.Lanes[0].SyncWithCore = "other", true },
	} {
		c := valid()
		spoil(&c)
		if c.Validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
