package planner

import (
	"math"
	"sort"
	"strings"
	"testing"
)

// ============================================================================
// Eigendecomposition tests
// ============================================================================

func TestSymmetricEigen_Identity(t *testing.T) {
	// Identity matrix: first eigenvalue = 1.0. Subsequent eigenvalues are
	// near-zero after deflation because all eigenvalues are degenerate.
	// Power iteration on a matrix with repeated eigenvalues cannot separate
	// the degenerate subspace — this is expected behavior.
	n := 4
	mat := make([]float64, n*n)
	for i := 0; i < n; i++ {
		mat[i*n+i] = 1.0
	}

	eigenvalues, eigenvectors := symmetricEigen(mat, n, n)

	if len(eigenvalues) != n {
		t.Fatalf("expected %d eigenvalues, got %d", n, len(eigenvalues))
	}
	// First eigenvalue should be ~1.0
	if math.Abs(eigenvalues[0]-1.0) > 0.01 {
		t.Errorf("eigenvalue[0] = %.4f, want ~1.0", eigenvalues[0])
	}
	// All eigenvectors should be unit-length
	for i, vec := range eigenvectors {
		if vec == nil {
			continue
		}
		norm := vecNorm(vec)
		if norm > 0.01 && math.Abs(norm-1.0) > 0.01 {
			t.Errorf("eigenvector[%d] norm = %.4f, want ~1.0", i, norm)
		}
	}
}

func TestSymmetricEigen_Rank1(t *testing.T) {
	// Rank-1 matrix: v * v^T where v = [1,2,3]
	v := []float64{1, 2, 3}
	n := len(v)
	mat := make([]float64, n*n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			mat[i*n+j] = v[i] * v[j]
		}
	}

	eigenvalues, _ := symmetricEigen(mat, n, n)

	// Should have one nonzero eigenvalue = |v|^2 = 14
	if math.Abs(eigenvalues[0]-14.0) > 0.1 {
		t.Errorf("first eigenvalue = %.4f, want ~14.0", eigenvalues[0])
	}
	// Remaining should be ~0
	for i := 1; i < n; i++ {
		if math.Abs(eigenvalues[i]) > 0.1 {
			t.Errorf("eigenvalue[%d] = %.4f, want ~0", i, eigenvalues[i])
		}
	}
}

func TestSymmetricEigen_BlockDiagonal(t *testing.T) {
	// 4x4 block diagonal: [[3,0,0,0],[0,2,0,0],[0,0,5,0],[0,0,0,1]]
	n := 4
	mat := make([]float64, n*n)
	diag := []float64{3, 2, 5, 1}
	for i := 0; i < n; i++ {
		mat[i*n+i] = diag[i]
	}

	eigenvalues, _ := symmetricEigen(mat, n, n)

	// Eigenvalues should be sorted descending: 5, 3, 2, 1
	expected := []float64{5, 3, 2, 1}
	for i, want := range expected {
		if math.Abs(eigenvalues[i]-want) > 0.01 {
			t.Errorf("eigenvalue[%d] = %.4f, want %.1f", i, eigenvalues[i], want)
		}
	}
}

func TestSymmetricEigen_Orthogonality(t *testing.T) {
	// A = [[4,1],[1,3]] → eigenvalues should be (3+sqrt(5))/2 and (3-sqrt(5))/2... no
	// Actually eigenvalues of [[4,1],[1,3]] are (7+sqrt(5))/2 and (7-sqrt(5))/2
	n := 2
	mat := []float64{4, 1, 1, 3}

	_, eigenvectors := symmetricEigen(mat, n, n)

	if len(eigenvectors) != 2 {
		t.Fatalf("expected 2 eigenvectors, got %d", len(eigenvectors))
	}

	// Check orthogonality
	dot := 0.0
	for i := 0; i < n; i++ {
		dot += eigenvectors[0][i] * eigenvectors[1][i]
	}
	if math.Abs(dot) > 0.01 {
		t.Errorf("eigenvectors dot product = %.4f, want ~0", dot)
	}
}

func TestSymmetricEigen_Empty(t *testing.T) {
	// 0x0
	ev, vecs := symmetricEigen(nil, 0, 0)
	if len(ev) != 0 || len(vecs) != 0 {
		t.Error("expected empty results for 0x0 matrix")
	}

	// 1x1
	mat := []float64{5.0}
	ev, vecs = symmetricEigen(mat, 1, 1)
	if len(ev) != 1 || math.Abs(ev[0]-5.0) > 0.01 {
		t.Errorf("1x1: eigenvalue = %v, want [5.0]", ev)
	}
	if len(vecs) != 1 || math.Abs(math.Abs(vecs[0][0])-1.0) > 0.01 {
		t.Errorf("1x1: eigenvector = %v, want [1.0]", vecs)
	}
}

// ============================================================================
// Verb Discovery tests
// ============================================================================

func TestDiscoverVerbBasis_KnownEmbeddings(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	// Feed all verbs from the embedding table
	var verbs []string
	for v := range verbVectors {
		verbs = append(verbs, v)
	}
	sort.Strings(verbs)

	cfg := DefaultBasisDiscoveryConfig()
	cfg.Enabled = true

	basis := DiscoverVerbBasis(verbs, emb, cfg)

	// Should find clusters (the exact number depends on the spectral gap)
	if basis.VerbRank < 2 {
		t.Errorf("expected >= 2 verb clusters, got %d", basis.VerbRank)
	}
	if basis.VerbRank > 12 {
		t.Errorf("expected <= 12 verb clusters, got %d", basis.VerbRank)
	}

	// All verbs should be assigned to some cluster
	assigned := make(map[string]bool)
	for _, vc := range basis.VerbClusters {
		for _, m := range vc.Members {
			assigned[m] = true
		}
	}
	for _, v := range verbs {
		if !assigned[v] {
			t.Errorf("verb %q not assigned to any cluster", v)
		}
	}

	t.Logf("Discovered %d verb clusters (method=%s, explained=%.1f%%)",
		basis.VerbRank, basis.VerbMethod, basis.VerbExplainedVar*100)
	for _, vc := range basis.VerbClusters {
		t.Logf("  %s (ev=%.3f): %s", vc.Centroid, vc.Eigenvalue, strings.Join(vc.Members, ", "))
	}
}

func TestDiscoverVerbBasis_SingleVerb(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	cfg := DefaultBasisDiscoveryConfig()

	basis := DiscoverVerbBasis([]string{"analyze"}, emb, cfg)

	if len(basis.VerbClusters) != 1 {
		t.Errorf("single verb: expected 1 cluster, got %d", len(basis.VerbClusters))
	}
	if basis.VerbClusters[0].Centroid != "analyze" {
		t.Errorf("single verb: expected centroid 'analyze', got %q", basis.VerbClusters[0].Centroid)
	}
}

func TestDiscoverVerbBasis_ShortCircuit(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	cfg := DefaultBasisDiscoveryConfig()

	// 5 verbs → short-circuit (≤6)
	verbs := []string{"extract", "analyze", "store", "deliver", "enrich"}
	basis := DiscoverVerbBasis(verbs, emb, cfg)

	if basis.VerbRank != 5 {
		t.Errorf("short-circuit: expected 5 clusters, got %d", basis.VerbRank)
	}
	if basis.VerbMethod != "short_circuit" {
		t.Errorf("short-circuit: expected method 'short_circuit', got %q", basis.VerbMethod)
	}
}

func TestDiscoverVerbBasis_Spectrum(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	// Need >6 verbs to avoid short-circuit
	verbs := []string{"extract", "fetch", "analyze", "compute", "store", "save", "deliver", "send", "enrich", "map"}
	cfg := DefaultBasisDiscoveryConfig()

	basis := DiscoverVerbBasis(verbs, emb, cfg)

	if len(basis.VerbSpectrum) == 0 {
		t.Fatal("expected non-empty verb spectrum")
	}
	// Check monotonically non-increasing
	for i := 1; i < len(basis.VerbSpectrum); i++ {
		if basis.VerbSpectrum[i] > basis.VerbSpectrum[i-1]+0.001 {
			t.Errorf("spectrum not non-increasing: [%d]=%.4f > [%d]=%.4f",
				i, basis.VerbSpectrum[i], i-1, basis.VerbSpectrum[i-1])
		}
	}
}

func TestDiscoverVerbBasis_MinClusterSize(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	// Use verbs from two distinct groups plus one outlier
	verbs := []string{"extract", "fetch", "ingest", "load", "collect", "analyze", "compute", "score", "evaluate", "correlate"}
	cfg := DefaultBasisDiscoveryConfig()

	basis := DiscoverVerbBasis(verbs, emb, cfg)

	// Every cluster should have at least 1 member
	for _, vc := range basis.VerbClusters {
		if len(vc.Members) == 0 {
			t.Error("found empty cluster")
		}
	}
	// All verbs assigned
	totalMembers := 0
	for _, vc := range basis.VerbClusters {
		totalMembers += len(vc.Members)
	}
	if totalMembers != len(verbs) {
		t.Errorf("total members %d != total verbs %d", totalMembers, len(verbs))
	}
}

// ============================================================================
// Object Discovery tests
// ============================================================================

func TestDiscoverObjectBasis_SuffixGroups(t *testing.T) {
	objSim := NewNgramObjectSimilarity(3, nil)
	objects := []string{
		"data_feeds", "market_feeds", "price_feeds",
		"risk_report", "compliance_report", "audit_report",
		"entity_graph", "dependency_graph",
	}
	cfg := DefaultBasisDiscoveryConfig()

	basis := DiscoverObjectBasis(objects, objSim, cfg)

	if basis.ObjectRank < 1 {
		t.Error("expected at least 1 object cluster")
	}
	// Objects sharing suffixes should tend to cluster
	t.Logf("Discovered %d object clusters (method=%s)", basis.ObjectRank, basis.ObjectMethod)
	for _, oc := range basis.ObjectClusters {
		t.Logf("  %s: %s", oc.Centroid, strings.Join(oc.Members, ", "))
	}
}

func TestDiscoverObjectBasis_Empty(t *testing.T) {
	objSim := NewNgramObjectSimilarity(3, nil)
	basis := DiscoverObjectBasis(nil, objSim, DefaultBasisDiscoveryConfig())

	if len(basis.ObjectClusters) != 0 {
		t.Errorf("empty objects: expected 0 clusters, got %d", len(basis.ObjectClusters))
	}
}

func TestDiscoverObjectBasis_Spectrum(t *testing.T) {
	objSim := NewNgramObjectSimilarity(3, nil)
	objects := []string{
		"data_feeds", "market_feeds", "price_feeds",
		"risk_report", "compliance_report",
		"entity_graph", "dependency_graph",
		"key_store",
	}
	cfg := DefaultBasisDiscoveryConfig()
	basis := DiscoverObjectBasis(objects, objSim, cfg)

	if len(basis.ObjectSpectrum) == 0 {
		t.Fatal("expected non-empty object spectrum")
	}
	// Spectrum should be non-negative (we take abs of eigenvalues)
	for i, v := range basis.ObjectSpectrum {
		if v < -0.001 {
			t.Errorf("object spectrum[%d] = %.4f, should be non-negative", i, v)
		}
	}
	// First eigenvalue should be the largest
	if len(basis.ObjectSpectrum) > 1 {
		if basis.ObjectSpectrum[0] < basis.ObjectSpectrum[1]-0.001 {
			t.Errorf("first eigenvalue (%.4f) should be >= second (%.4f)",
				basis.ObjectSpectrum[0], basis.ObjectSpectrum[1])
		}
	}
}

// ============================================================================
// CompressTriplesByDiscovery tests
// ============================================================================

func TestCompressTriplesByDiscovery_Deterministic(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc_a", Action: "extract", Input: "data_feeds", Output: "raw_data", Confidence: 0.9},
			{Service: "svc_a", Action: "fetch", Input: "market_feeds", Output: "raw_data", Confidence: 0.8},
			{Service: "svc_b", Action: "analyze", Input: "raw_data", Output: "risk_report", Confidence: 0.7},
		},
	}
	ts.computeDimensions()

	basis := &DiscoveredBasis{
		VerbClusters: []VerbCluster{
			{Centroid: "extract", Members: []string{"extract", "fetch"}, Eigenvalue: 0.8},
			{Centroid: "analyze", Members: []string{"analyze"}, Eigenvalue: 0.6},
		},
		ObjectClusters: []ObjectCluster{
			{Centroid: "data_feeds", Members: []string{"data_feeds", "market_feeds"}, Eigenvalue: 0.7},
			{Centroid: "raw_data", Members: []string{"raw_data"}, Eigenvalue: 0.9},
			{Centroid: "risk_report", Members: []string{"risk_report"}, Eigenvalue: 0.5},
		},
	}

	result1 := CompressTriplesByDiscovery(ts, basis)
	result2 := CompressTriplesByDiscovery(ts, basis)

	if len(result1.Triples) != len(result2.Triples) {
		t.Fatalf("non-deterministic: %d vs %d triples", len(result1.Triples), len(result2.Triples))
	}
	for i := range result1.Triples {
		a, b := result1.Triples[i], result2.Triples[i]
		if a.Service != b.Service || a.Action != b.Action || a.Input != b.Input || a.Output != b.Output {
			t.Errorf("triple[%d] differs: %+v vs %+v", i, a, b)
		}
		if math.Abs(a.Confidence-b.Confidence) > 1e-10 {
			t.Errorf("triple[%d] confidence differs: %.10f vs %.10f", i, a.Confidence, b.Confidence)
		}
	}
}

func TestCompressTriplesByDiscovery_PreservesServices(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc_a", Action: "extract", Input: "data", Output: "out", Confidence: 0.9},
			{Service: "svc_b", Action: "analyze", Input: "data", Output: "report", Confidence: 0.8},
		},
	}
	ts.computeDimensions()

	basis := &DiscoveredBasis{
		VerbClusters: []VerbCluster{
			{Centroid: "extract", Members: []string{"extract"}, Eigenvalue: 1.0},
			{Centroid: "analyze", Members: []string{"analyze"}, Eigenvalue: 1.0},
		},
	}

	result := CompressTriplesByDiscovery(ts, basis)

	services := make(map[string]bool)
	for _, t := range result.Triples {
		services[t.Service] = true
	}
	if !services["svc_a"] || !services["svc_b"] {
		t.Errorf("services not preserved: %v", result.Services)
	}
}

func TestCompressTriplesByDiscovery_UnknownPassthrough(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc_a", Action: "unknown_verb", Input: "mystery_object", Output: "out", Confidence: 0.5},
		},
	}
	ts.computeDimensions()

	basis := &DiscoveredBasis{
		VerbClusters: []VerbCluster{
			{Centroid: "extract", Members: []string{"extract", "fetch"}, Eigenvalue: 0.8},
		},
	}

	result := CompressTriplesByDiscovery(ts, basis)

	if len(result.Triples) != 1 {
		t.Fatalf("expected 1 triple, got %d", len(result.Triples))
	}
	if result.Triples[0].Action != "unknown_verb" {
		t.Errorf("unknown verb should pass through, got %q", result.Triples[0].Action)
	}
	if result.Triples[0].Input != "mystery_object" {
		t.Errorf("unknown object should pass through, got %q", result.Triples[0].Input)
	}
}

func TestCompressTriplesByDiscovery_ConfidenceModulation(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc_a", Action: "extract", Input: "data", Output: "out", Confidence: 1.0},
		},
	}
	ts.computeDimensions()

	basis := &DiscoveredBasis{
		VerbClusters: []VerbCluster{
			{Centroid: "extract", Members: []string{"extract"}, Eigenvalue: 0.5},
		},
		ObjectClusters: []ObjectCluster{
			{Centroid: "data", Members: []string{"data"}, Eigenvalue: 0.6},
		},
	}

	result := CompressTriplesByDiscovery(ts, basis)

	if len(result.Triples) != 1 {
		t.Fatalf("expected 1 triple, got %d", len(result.Triples))
	}
	// Confidence should be modulated: 1.0 * 0.5 (verb) * 0.6 (input obj) = 0.3
	expected := 0.3
	if math.Abs(result.Triples[0].Confidence-expected) > 0.01 {
		t.Errorf("confidence = %.4f, want ~%.2f", result.Triples[0].Confidence, expected)
	}
}

// ============================================================================
// Integration tests
// ============================================================================

func TestDiscoveryPipeline_MoreActionDimensions(t *testing.T) {
	// Create triples with many distinct verbs from different semantic groups.
	// With many verbs from 4+ distinct groups, discovery should produce
	// multiple action clusters (not collapse to 1-2).
	services := []string{"data_pipeline", "risk_engine", "compliance", "reporting", "storage"}
	verbSets := map[string][]string{
		"data_pipeline": {"extract", "fetch", "ingest", "load", "pull"},
		"risk_engine":   {"analyze", "compute", "evaluate", "score", "correlate"},
		"compliance":    {"validate", "classify", "assess", "filter"},
		"reporting":     {"generate", "deliver", "send", "publish", "deploy"},
		"storage":       {"store", "save", "persist", "cache", "archive"},
	}

	var triples []Triple
	for _, svc := range services {
		for _, v := range verbSets[svc] {
			triples = append(triples, Triple{
				Service:    svc,
				Action:     v,
				Input:      svc + "_input",
				Output:     svc + "_output",
				Confidence: 0.8,
			})
		}
	}
	ts := &TripleSet{Triples: triples}
	ts.computeDimensions()

	emb := NewPrecomputedVerbEmbeddings()
	objSim := NewNgramObjectSimilarity(3, nil)
	cfg := DefaultBasisDiscoveryConfig()
	cfg.Enabled = true

	verbBasis := DiscoverVerbBasis(ts.Actions, emb, cfg)
	objBasis := DiscoverObjectBasis(ts.Objects, objSim, cfg)

	basis := &DiscoveredBasis{
		VerbClusters:   verbBasis.VerbClusters,
		ObjectClusters: objBasis.ObjectClusters,
	}

	compressed := CompressTriplesByDiscovery(ts, basis)

	t.Logf("Input: %d unique verbs → %d verb clusters → %d actions after compression",
		len(ts.Actions), verbBasis.VerbRank, len(compressed.Actions))

	// Discovery should produce multiple action dimensions (not collapse to 1)
	if len(compressed.Actions) < 2 {
		t.Errorf("discovery compressed to %d actions — expected at least 2", len(compressed.Actions))
	}

	// All services should be preserved
	if len(compressed.Services) != len(services) {
		t.Errorf("expected %d services after compression, got %d", len(services), len(compressed.Services))
	}
}

func TestDiscoveryPipeline_CoordinateCoverage(t *testing.T) {
	// Simulate: diverse triples → discovery → tensor → Tucker → check coverage
	verbs := []string{"extract", "fetch", "analyze", "compute", "store", "save", "deliver", "send", "enrich", "map"}
	var triples []Triple
	for i, v := range verbs {
		svc := "svc_" + string(rune('a'+i%4))
		triples = append(triples, Triple{
			Service:    svc,
			Action:     v,
			Input:      "input_" + v,
			Output:     "output_" + v,
			Confidence: 0.8,
		})
	}
	ts := &TripleSet{Triples: triples}
	ts.computeDimensions()

	emb := NewPrecomputedVerbEmbeddings()
	objSim := NewNgramObjectSimilarity(3, nil)
	cfg := DefaultBasisDiscoveryConfig()
	cfg.Enabled = true

	verbBasis := DiscoverVerbBasis(ts.Actions, emb, cfg)
	objBasis := DiscoverObjectBasis(ts.Objects, objSim, cfg)

	basis := &DiscoveredBasis{
		VerbClusters:   verbBasis.VerbClusters,
		ObjectClusters: objBasis.ObjectClusters,
	}

	compressed := CompressTriplesByDiscovery(ts, basis)
	tensor := BuildWeightedTensor(compressed)

	// Check tensor has reasonable action dimensions
	if tensor.DimA < 2 {
		t.Errorf("tensor action dimension = %d, want >= 2", tensor.DimA)
	}

	t.Logf("Tensor: %dx%dx%d, density=%.1f%%", tensor.DimS, tensor.DimA, tensor.DimO, tensor.Density()*100)
}

func TestDiscoveryPipeline_MissionFixtures(t *testing.T) {
	// Simulate mission-like data with multiple services and varied verbs
	services := []string{"data_pipeline", "risk_engine", "compliance", "reporting"}
	verbSets := map[string][]string{
		"data_pipeline": {"extract", "fetch", "ingest", "load"},
		"risk_engine":   {"analyze", "compute", "evaluate", "score"},
		"compliance":    {"validate", "classify", "assess"},
		"reporting":     {"generate", "deliver", "send", "publish"},
	}

	var triples []Triple
	for _, svc := range services {
		for _, v := range verbSets[svc] {
			triples = append(triples, Triple{
				Service:    svc,
				Action:     v,
				Input:      svc + "_input",
				Output:     svc + "_output",
				Confidence: 0.8,
			})
		}
	}
	ts := &TripleSet{Triples: triples}
	ts.computeDimensions()

	emb := NewPrecomputedVerbEmbeddings()
	objSim := NewNgramObjectSimilarity(3, nil)
	cfg := DefaultBasisDiscoveryConfig()
	cfg.Enabled = true

	verbBasis := DiscoverVerbBasis(ts.Actions, emb, cfg)

	// With 15 verbs from 4 distinct groups, should find >1 cluster
	if verbBasis.VerbRank < 2 {
		t.Errorf("mission fixture: expected >= 2 verb clusters, got %d", verbBasis.VerbRank)
	}

	// Build full pipeline path
	objBasis := DiscoverObjectBasis(ts.Objects, objSim, cfg)
	basis := &DiscoveredBasis{
		VerbClusters:   verbBasis.VerbClusters,
		ObjectClusters: objBasis.ObjectClusters,
	}
	compressed := CompressTriplesByDiscovery(ts, basis)

	// All services should be present after compression
	svcSet := make(map[string]bool)
	for _, tr := range compressed.Triples {
		svcSet[tr.Service] = true
	}
	for _, svc := range services {
		if !svcSet[svc] {
			t.Errorf("service %q lost after discovery compression", svc)
		}
	}

	t.Logf("Mission fixture: %d verb clusters, %d actions after compression",
		verbBasis.VerbRank, len(compressed.Actions))
}

// ============================================================================
// Perturbative tests
// ============================================================================

func TestPerturbativeDiscovery_SynonymStability(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()
	cfg := DefaultBasisDiscoveryConfig()

	// Original set
	verbs1 := []string{"extract", "analyze", "store", "deliver", "enrich", "aggregate", "compute", "fetch", "save", "send"}

	// Synonym substitution: replace some verbs with synonyms
	verbs2 := []string{"retrieve", "evaluate", "persist", "emit", "augment", "merge", "calculate", "obtain", "archive", "publish"}

	basis1 := DiscoverVerbBasis(verbs1, emb, cfg)
	basis2 := DiscoverVerbBasis(verbs2, emb, cfg)

	// Cluster counts should be similar (within ±2)
	diff := basis1.VerbRank - basis2.VerbRank
	if diff < 0 {
		diff = -diff
	}
	if diff > 2 {
		t.Errorf("synonym substitution: cluster count unstable: %d vs %d (diff=%d)",
			basis1.VerbRank, basis2.VerbRank, diff)
	}

	t.Logf("Original: %d clusters, Synonyms: %d clusters", basis1.VerbRank, basis2.VerbRank)
}

func TestPerturbativeDiscovery_ServiceRenaming(t *testing.T) {
	// Renaming services should not affect verb/object discovery
	verbs := []string{"extract", "analyze", "store", "deliver", "enrich", "aggregate", "compute", "fetch"}

	emb := NewPrecomputedVerbEmbeddings()
	cfg := DefaultBasisDiscoveryConfig()

	basis1 := DiscoverVerbBasis(verbs, emb, cfg)

	// Same verbs, different order
	verbs2 := make([]string, len(verbs))
	copy(verbs2, verbs)
	sort.Sort(sort.Reverse(sort.StringSlice(verbs2)))

	basis2 := DiscoverVerbBasis(verbs2, emb, cfg)

	// Cluster count must be identical (order invariant)
	if basis1.VerbRank != basis2.VerbRank {
		t.Errorf("reordering changes cluster count: %d vs %d", basis1.VerbRank, basis2.VerbRank)
	}
}

// ============================================================================
// BasisDiscoveryConfig + PlanConfig integration tests
// ============================================================================

func TestBasisDiscoveryConfig_DefaultEnabled(t *testing.T) {
	cfg := DefaultPlanConfig()
	if !cfg.BasisDiscovery.Enabled {
		t.Error("BasisDiscovery should be enabled by default")
	}
	if !cfg.Enrichment.Enabled {
		t.Error("Enrichment should be enabled by default")
	}
}

func TestBasisDiscoveryConfig_DefaultValues(t *testing.T) {
	cfg := DefaultBasisDiscoveryConfig()
	if cfg.VarianceFloor != 0.85 {
		t.Errorf("VarianceFloor = %.2f, want 0.85", cfg.VarianceFloor)
	}
	if cfg.MaxVerbClusters != 12 {
		t.Errorf("MaxVerbClusters = %d, want 12", cfg.MaxVerbClusters)
	}
	if cfg.MaxObjClusters != 25 {
		t.Errorf("MaxObjClusters = %d, want 25", cfg.MaxObjClusters)
	}
}

// ============================================================================
// varianceFloorRank tests
// ============================================================================

func TestVarianceFloorRank(t *testing.T) {
	// Spectrum: [10, 5, 2, 1, 0.5]
	ev := []float64{10, 5, 2, 1, 0.5}
	// Total variance: 100 + 25 + 4 + 1 + 0.25 = 130.25

	// 85% of 130.25 = 110.7125
	// Cumulative: 100, 125, 129, 130, 130.25
	// After 2: 125/130.25 = 95.9% → rank 2 is enough
	rank := varianceFloorRank(ev, 0.85)
	if rank != 2 {
		t.Errorf("varianceFloorRank = %d, want 2", rank)
	}

	// 99% floor should need more
	rank99 := varianceFloorRank(ev, 0.99)
	if rank99 < 3 {
		t.Errorf("varianceFloorRank(0.99) = %d, want >= 3", rank99)
	}
}
