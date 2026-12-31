package aiassets

import (
	"encoding/json"
	"math"
	"testing"
)

func TestRecallVFCounterexample_HybridMonotonicityAndTieSymmetry(t *testing.T) {
	// Z3 v1 witnesses:
	// 1) Monotonicity under ties: 46 docs with lexScore=0, doc A (sem=0.05) strictly dominates doc B (sem=0.04).
	//    In v1, arbitrary sequential lexRank gave doc B a higher score than doc A.
	// 2) Symmetry: two docs with identical (sem, lex) must get identical Score regardless of slice order.
	// 3) Zero-match baseline: (sem=0, lex=0) must contribute baseScore=0 (no phantom RRF bonus).
	const n = 46
	docs := make([]aiRecallDoc, n)
	sems := make([]float64, n)
	lexs := make([]float64, n)
	matched := make([][]string, n)

	for i := 0; i < n; i++ {
		docs[i] = aiRecallDoc{
			ID:      "skill:tie-" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))),
			Kind:    "skill",
			Name:    "tie-doc-" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))),
			Healthy: true,
		}
	}
	// Put strictly higher-semantic doc A at the END (worst sequential position in v1) and lower-semantic doc B at index 0.
	docs[0].Name = "doc-b-lower"
	sems[0] = 0.04
	docs[n-1].Name = "doc-a-higher"
	sems[n-1] = 0.05
	// Two identical zero-match docs at indices 1 and n-2.
	docs[1].Name = "zero-first"
	docs[n-2].Name = "zero-last"

	hits := scoreAndRankRecallHits("unrelated query", "", "hybrid_bge_m3", docs, sems, lexs, matched, n)
	byName := make(map[string]AIAssetsRecallHit, len(hits))
	for _, h := range hits {
		byName[h.Name] = h
	}

	if byName["doc-a-higher"].Score < byName["doc-b-lower"].Score {
		t.Fatalf("monotonicity violated: doc-a-higher (sem=0.05) score=%.1f < doc-b-lower (sem=0.04) score=%.1f",
			byName["doc-a-higher"].Score, byName["doc-b-lower"].Score)
	}
	if byName["zero-first"].Score != byName["zero-last"].Score {
		t.Fatalf("tie symmetry violated: zero-first=%.1f != zero-last=%.1f",
			byName["zero-first"].Score, byName["zero-last"].Score)
	}
	// With Healthy (+5.0) and baseScore=0.0, zero-match score must be exactly 5.0 (no +15.0 phantom RRF).
	if byName["zero-first"].Score != 5.0 {
		t.Fatalf("zero-match inflated by phantom RRF: got %.1f want 5.0", byName["zero-first"].Score)
	}
}

func TestRecallVFCounterexample_NaNInfCosineAndJSONMarshal(t *testing.T) {
	nan32 := float32(math.NaN())
	inf32 := float32(math.Inf(1))
	ninf32 := float32(math.Inf(-1))

	for _, tc := range []struct {
		name string
		a, b []float32
	}{
		{"nan_in_a", []float32{nan32, 1}, []float32{1, 1}},
		{"nan_in_b", []float32{1, 1}, []float32{1, nan32}},
		{"pos_inf", []float32{inf32, 1}, []float32{1, 1}},
		{"neg_inf", []float32{ninf32, 1}, []float32{1, 1}},
		{"zero_norm", []float32{0, 0}, []float32{1, 0}},
		{"empty", nil, nil},
		{"len_mismatch", []float32{1}, []float32{1, 2}},
	} {
		got := cosineSim(tc.a, tc.b)
		if math.IsNaN(got) || math.IsInf(got, 0) || got < -1 || got > 1 {
			t.Fatalf("%s: invalid cosineSim=%v", tc.name, got)
		}
		if got != 0 {
			t.Fatalf("%s: want 0, got %v", tc.name, got)
		}
	}

	docs := []aiRecallDoc{
		{ID: "skill:bad", Kind: "skill", Name: "bad-vec", Healthy: true},
		{ID: "skill:unnamed", Kind: "skill", Name: "", Healthy: true},
	}
	hits := scoreAndRankRecallHits(
		"check router",
		"",
		"hybrid_bge_m3",
		docs,
		[]float64{math.NaN(), math.Inf(1)},
		[]float64{math.NaN(), -5.0},
		make([][]string, 2),
		5,
	)
	for _, h := range hits {
		if math.IsNaN(h.Score) || math.IsInf(h.Score, 0) || h.Score < 0 || h.Score > 100 {
			t.Fatalf("hit %q produced out-of-bounds/non-finite score %v", h.Name, h.Score)
		}
		if h.Name == "" && h.RerankDelta > 5.0 {
			t.Fatalf("empty-name doc received exact-name match bonus: rerankDelta=%.1f reason=%q", h.RerankDelta, h.Reason)
		}
	}
	if _, err := json.Marshal(hits); err != nil {
		t.Fatalf("json.Marshal failed on sanitized recall hits: %v", err)
	}
}

func TestRecallVFCounterexample_BM25LengthNormAndSameNameTieBreak(t *testing.T) {
	// SymPy v1 witness: repeated tokens inflated totalLen while dLen used len(tf)=1.
	// With true token-count dLen, a spammy doc repeating "alpha" 10x does not distort avgLen vs its own dLen.
	docs := []aiRecallDoc{
		{ID: "skill:spam", Kind: "skill", Name: "alpha", Description: "alpha alpha alpha alpha alpha alpha alpha alpha alpha alpha", CardText: "alpha alpha alpha alpha alpha"},
		{ID: "skill:clean", Kind: "skill", Name: "alpha", Description: "beta gamma delta", CardText: "alpha beta"},
	}
	lex, _ := computeLexicalScores("alpha beta", docs)
	if len(lex) != 2 || lex[1] <= lex[0] {
		t.Fatalf("expected clean multi-term match to outscore single-term spam doc under true BM25 dLen, got lex=%v", lex)
	}

	// Deterministic tie-breaking when Skill and MCP share the exact same Name and Score.
	sameA := []aiRecallDoc{
		{ID: "skill:blurt", Kind: "skill", Name: "blurt", Healthy: true},
		{ID: "mcp:blurt", Kind: "mcp", Name: "blurt", Healthy: true},
	}
	sameB := []aiRecallDoc{sameA[1], sameA[0]}
	hitsA := scoreAndRankRecallHits("blurt", "", "hybrid_bge_m3", sameA, []float64{0.8, 0.8}, []float64{0.8, 0.8}, make([][]string, 2), 2)
	hitsB := scoreAndRankRecallHits("blurt", "", "hybrid_bge_m3", sameB, []float64{0.8, 0.8}, []float64{0.8, 0.8}, make([][]string, 2), 2)
	if hitsA[0].Kind != "mcp" || hitsB[0].Kind != "mcp" || hitsA[1].Kind != "skill" || hitsB[1].Kind != "skill" {
		t.Fatalf("non-deterministic same-name tie-break: A=%+v B=%+v", hitsA, hitsB)
	}
}
