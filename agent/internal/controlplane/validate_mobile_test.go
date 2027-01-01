package controlplane

import "testing"

func TestMobileShadowrocketStatusValidation(t *testing.T) {
	specs := DefaultSpecs()
	spec, ok := specs["mobile.shadowrocket_status"]
	if !ok {
		t.Fatal("missing mobile.shadowrocket_status spec")
	}
	if spec.Capability != "mobile" || spec.Tier != "L0" {
		t.Fatalf("unexpected spec metadata: %+v", spec)
	}
	valid := []map[string]any{
		{},
		{"verify": true},
		{"verify": false, "phoneHost": "192.0.2.10:8080"},
		{"phoneHost": "iphone.local"},
	}
	for _, tc := range valid {
		if err := spec.validate(tc); err != nil {
			t.Fatalf("expected valid args %v, got %v", tc, err)
		}
	}
	invalid := []map[string]any{
		{"verify": "yes"},
		{"phoneHost": "http://192.0.2.10:8080"},
		{"phoneHost": "192.0.2.10:99999"},
		{"phoneHost": "192.0.2.10/list"},
	}
	for _, tc := range invalid {
		if err := spec.validate(tc); err == nil {
			t.Fatalf("expected error for invalid args %v", tc)
		}
	}
}

func TestMobileShadowrocketActionValidation(t *testing.T) {
	specs := DefaultSpecs()
	spec, ok := specs["mobile.shadowrocket_action"]
	if !ok {
		t.Fatal("missing mobile.shadowrocket_action spec")
	}
	if spec.Capability != "mobile" || spec.Tier != "L1" {
		t.Fatalf("unexpected spec metadata: %+v", spec)
	}
	valid := []map[string]any{
		{"op": "push_wifi", "phoneHost": "192.0.2.10:8080"},
		{"op": "clean_wifi_dups", "phoneHost": "192.0.2.10"},
		{"op": "add_direct_domain", "domain": "douban.com", "pushWifi": true, "phoneHost": "192.0.2.10:8080"},
		{"op": "remove_direct_domain", "domain": "sub.example.cn"},
	}
	for _, tc := range valid {
		if err := spec.validate(tc); err != nil {
			t.Fatalf("expected valid args %v, got %v", tc, err)
		}
	}
	invalid := []map[string]any{
		{},
		{"op": "exec"},
		{"op": "push_wifi"},
		{"op": "add_direct_domain", "domain": ""},
		{"op": "add_direct_domain", "domain": "*.bad.com"},
		{"op": "add_direct_domain", "domain": "bad;rm -rf /"},
		{"op": "add_direct_domain", "domain": "douban.com", "pushWifi": "true"},
	}
	for _, tc := range invalid {
		if err := spec.validate(tc); err == nil {
			t.Fatalf("expected error for invalid args %v", tc)
		}
	}
}
