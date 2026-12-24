package main

import "testing"

func TestClassifyIPType(t *testing.T) {
	tp, score, grade := classifyIPType("direct", "China Unicom", "Unicom", "")
	if tp != "家宽直连" || grade != "A" || score < 90 {
		t.Fatalf("unexpected direct classification: %s %d %s", tp, score, grade)
	}
	tp, score, grade = classifyIPType("proxy", "RackNerd LLC", "HostPapa", "colocrossing.com")
	if tp != "机房数据中心" || grade != "C" {
		t.Fatalf("unexpected datacenter classification: %s %d %s", tp, score, grade)
	}
	tp, score, grade = classifyIPType("residential", "Lumina Broadband UAB", "Lumina broadband UAB", "")
	if tp != "住宅 / ISP" || grade != "A" || score < 85 {
		t.Fatalf("unexpected residential classification: %s %d %s", tp, score, grade)
	}
}
