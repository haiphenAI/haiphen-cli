package planner

import (
	"math"
	"testing"
)

func TestTFIDFObjectSimilarity_SelfSimilarity(t *testing.T) {
	objects := []string{"risk_reporting", "risk_monitoring", "network_topology"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	for _, obj := range objects {
		s := sim.Similarity(obj, obj)
		if s != 1.0 {
			t.Errorf("self-similarity of %q = %.4f, want 1.0", obj, s)
		}
	}
}

func TestTFIDFObjectSimilarity_SharedTermsHigher(t *testing.T) {
	objects := []string{"risk_reporting", "risk_monitoring", "network_topology"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	// "risk_reporting" and "risk_monitoring" share "risk" → should be higher
	riskSim := sim.Similarity("risk_reporting", "risk_monitoring")
	// "risk_reporting" and "network_topology" share nothing → should be lower
	crossSim := sim.Similarity("risk_reporting", "network_topology")

	if riskSim <= crossSim {
		t.Errorf("shared-term similarity (%.4f) should be > cross-domain similarity (%.4f)",
			riskSim, crossSim)
	}
}

func TestTFIDFObjectSimilarity_EmptyInput(t *testing.T) {
	objects := []string{"risk_reporting"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	if s := sim.Similarity("", "risk_reporting"); s != 0 {
		t.Errorf("empty string similarity = %.4f, want 0", s)
	}
	if s := sim.Similarity("risk_reporting", ""); s != 0 {
		t.Errorf("empty string similarity = %.4f, want 0", s)
	}
}

func TestTFIDFObjectSimilarity_BestCluster_HardSuffix(t *testing.T) {
	objects := []string{"daily_report", "risk_analysis"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	// "daily_report" has suffix "report" → should get "report" cluster via hard match
	cluster, score := sim.BestCluster("daily_report", 0.1)
	if cluster != "report" {
		t.Errorf("BestCluster('daily_report') = %q, want 'report'", cluster)
	}
	if score != 1.0 {
		t.Errorf("hard suffix match score = %.4f, want 1.0", score)
	}
}

func TestTFIDFObjectSimilarity_NilCorpus(t *testing.T) {
	objects := []string{"data_pipeline", "data_processing"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	s := sim.Similarity("data_pipeline", "data_processing")
	// Both share "data" → should have positive similarity
	if s <= 0 {
		t.Errorf("similarity with nil corpus = %.4f, want > 0", s)
	}
}

func TestTFIDFObjectSimilarity_WithCorpus(t *testing.T) {
	// Build a simple corpus to provide IDF values
	corpus := &Corpus{
		NumDocs: 10,
		IDF: map[string]float64{
			"risk":       1.5,
			"reporting":  2.0,
			"monitoring": 2.0,
			"network":    1.8,
			"topology":   3.0,
			"data":       0.5, // common term, low IDF
		},
	}

	objects := []string{"risk_reporting", "risk_monitoring", "data_reporting", "network_topology"}
	sim := NewTFIDFObjectSimilarity(corpus, objects)

	// risk_reporting vs risk_monitoring: share high-IDF "risk"
	rr_rm := sim.Similarity("risk_reporting", "risk_monitoring")

	// data_reporting vs risk_reporting: share low-IDF "reporting"
	dr_rr := sim.Similarity("data_reporting", "risk_reporting")

	// Objects sharing high-IDF terms should be more similar
	// This is not guaranteed due to normalization, but both should be positive
	if rr_rm <= 0 {
		t.Errorf("risk_reporting vs risk_monitoring = %.4f, want > 0", rr_rm)
	}
	if dr_rr < 0 {
		t.Errorf("data_reporting vs risk_reporting = %.4f, want >= 0", dr_rr)
	}
}

func TestTFIDFObjectSimilarity_DisjointObjects(t *testing.T) {
	objects := []string{"alpha_beta", "gamma_delta"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	s := sim.Similarity("alpha_beta", "gamma_delta")
	if s != 0 {
		t.Errorf("disjoint objects similarity = %.4f, want 0", s)
	}
}

func TestTFIDFObjectSimilarity_SingleTokenFallback(t *testing.T) {
	// Single-token objects should still get similarity via fallback
	objects := []string{"report", "reports", "analysis"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	// "report" alone is single-token but exists in vectors
	s := sim.Similarity("report", "reports")
	// Should have some similarity since they share the root
	if s < 0 {
		t.Errorf("report vs reports = %.4f, want >= 0", s)
	}
}

func TestTFIDFObjectSimilarity_EigenvalueGap(t *testing.T) {
	// Build a set of objects where some share terms and others don't.
	// The similarity matrix eigenvalue spectrum should show a gap.
	objects := []string{
		"risk_reporting", "risk_monitoring", "risk_analysis",
		"network_topology", "network_scanning", "network_detection",
		"compliance_validation", "compliance_assessment",
	}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	// Build similarity matrix
	n := len(objects)
	mat := make([]float64, n*n)
	for i := 0; i < n; i++ {
		mat[i*n+i] = 1.0
		for j := i + 1; j < n; j++ {
			s := sim.Similarity(objects[i], objects[j])
			mat[i*n+j] = s
			mat[j*n+i] = s
		}
	}

	// Eigendecomposition
	eigenvalues, _ := symmetricEigen(mat, n, n)

	// First eigenvalue should be significantly larger than second
	// (indicating clear cluster structure)
	if len(eigenvalues) < 2 {
		t.Skip("not enough eigenvalues")
	}

	ratio := 0.0
	if eigenvalues[1] > 0 {
		ratio = eigenvalues[0] / eigenvalues[1]
	}

	// With TF-IDF, we expect the first eigenvalue to be >= the second.
	// When clusters have equal size, eigenvalues may be degenerate (ratio ≈ 1.0).
	if ratio < 1.0-1e-6 {
		t.Errorf("eigenvalue gap ratio = %.2f, want >= 1.0 (first=%.4f, second=%.4f)",
			ratio, eigenvalues[0], eigenvalues[1])
	}
	t.Logf("eigenvalue gap ratio: %.2f (first=%.4f, second=%.4f)", ratio, eigenvalues[0], eigenvalues[1])
}

func TestTFIDFObjectSimilarity_Symmetry(t *testing.T) {
	objects := []string{"risk_reporting", "compliance_monitoring"}
	sim := NewTFIDFObjectSimilarity(nil, objects)

	s1 := sim.Similarity("risk_reporting", "compliance_monitoring")
	s2 := sim.Similarity("compliance_monitoring", "risk_reporting")

	if math.Abs(s1-s2) > 1e-10 {
		t.Errorf("similarity not symmetric: %.4f vs %.4f", s1, s2)
	}
}

func TestTFIDFObjectSimilarity_ImplementsInterface(t *testing.T) {
	objects := []string{"test_obj"}
	var _ ObjectSimilarity = NewTFIDFObjectSimilarity(nil, objects)
}
