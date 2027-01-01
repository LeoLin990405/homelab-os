package controlplane

import "testing"

func TestSiliconSpecsValidation(t *testing.T) {
	specs := DefaultSpecs()
	st, ok := specs["silicon.status"]
	if !ok {
		t.Fatal("missing silicon.status spec")
	}
	if err := st.validate(map[string]any{"verify": true, "nucboxHost": "198.51.100.10:18110", "m4aHost": "198.51.100.11:18090"}); err != nil {
		t.Fatalf("valid silicon.status rejected: %v", err)
	}
	if err := st.validate(map[string]any{"verify": "yes"}); err == nil {
		t.Fatal("expected invalid verify bool error")
	}
	if err := st.validate(map[string]any{"nucboxHost": "http://bad/host"}); err == nil {
		t.Fatal("expected invalid nucboxHost error")
	}

	ms, ok := specs["silicon.media_search"]
	if !ok {
		t.Fatal("missing silicon.media_search spec")
	}
	if err := ms.validate(map[string]any{"query": "英特尔核显", "limit": 10}); err != nil {
		t.Fatalf("valid silicon.media_search rejected: %v", err)
	}
	for _, bad := range []map[string]any{
		{},
		{"query": "   "},
		{"query": "ok\nrm -rf"},
		{"query": "ok", "limit": 999},
	} {
		if err := ms.validate(bad); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}
