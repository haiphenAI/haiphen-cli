package planner

import (
	"math"
	"strings"
	"testing"
)

func TestBestCanon_HighSimilarity(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()

	// "ingest" is a member of "acquire" group → should map with high similarity
	canon, sim := emb.BestCanon("ingest", 0.5)
	if canon != "acquire" {
		t.Errorf("BestCanon(ingest) = %q, want acquire", canon)
	}
	if sim < 0.8 {
		t.Errorf("BestCanon(ingest) similarity = %f, want > 0.8", sim)
	}
}

func TestBestCanon_LowSimilarity(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()

	// Unknown verb not in vectors → should return empty
	canon, sim := emb.BestCanon("frobnicate", 0.5)
	if canon != "" {
		t.Errorf("BestCanon(frobnicate) = %q, want empty", canon)
	}
	if sim != 0 {
		t.Errorf("BestCanon(frobnicate) similarity = %f, want 0", sim)
	}
}

func TestBestCanon_BackwardCompatible(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()

	// All verbCanon entries that have embedding vectors must map to their canonical form.
	// Verbs without embeddings are handled by the hard-map fallback in CompressTriplesSoft.
	for verb, expectedCanon := range verbCanon {
		canon, sim := emb.BestCanon(verb, 0.0)
		if canon == "" {
			// No embedding vector — verify hard-map fallback works instead
			if got := canonicalAction(verb); got != expectedCanon {
				t.Errorf("canonicalAction(%q) = %q, want %q (hard-map fallback)", verb, got, expectedCanon)
			}
			continue
		}
		if canon != expectedCanon {
			t.Errorf("BestCanon(%q) = %q (sim=%.3f), want %q (backward compat)", verb, canon, sim, expectedCanon)
		}
	}
}

func TestBestCluster_BackwardCompatible(t *testing.T) {
	obj := NewNgramObjectSimilarity(3, nil)

	// All suffixCluster entries must still match via hard suffix path
	for suffix, expectedCluster := range suffixCluster {
		// Test with a prefix_suffix pattern
		testObj := "test_" + suffix
		cluster, sim := obj.BestCluster(testObj, 0.0)
		if cluster != expectedCluster {
			t.Errorf("BestCluster(%q) = %q (sim=%.3f), want %q", testObj, cluster, sim, expectedCluster)
		}
		if sim != 1.0 {
			t.Errorf("BestCluster(%q) hard match should have sim=1.0, got %f", testObj, sim)
		}
	}
}

func TestNgramSimilarity_ClosePair(t *testing.T) {
	obj := NewNgramObjectSimilarity(3, nil)

	// Similar objects should have positive similarity (shared "report" suffix ngrams)
	sim := obj.Similarity("risk_report", "security_report")
	if sim < 0.2 {
		t.Errorf("Similarity(risk_report, security_report) = %f, want > 0.2", sim)
	}
}

func TestNgramSimilarity_DistantPair(t *testing.T) {
	obj := NewNgramObjectSimilarity(3, nil)

	// Very different objects should have low similarity
	sim := obj.Similarity("credential_keyring", "market_sequences")
	if sim > 0.5 {
		t.Errorf("Similarity(credential_keyring, market_sequences) = %f, want < 0.5", sim)
	}
}

func TestCosineSim(t *testing.T) {
	cases := []struct {
		a, b []float64
		want float64
		eps  float64
	}{
		{[]float64{1, 0, 0}, []float64{1, 0, 0}, 1.0, 1e-10},     // identical
		{[]float64{1, 0, 0}, []float64{0, 1, 0}, 0.0, 1e-10},     // orthogonal
		{[]float64{1, 0, 0}, []float64{-1, 0, 0}, -1.0, 1e-10},   // opposite
		{[]float64{3, 4}, []float64{4, 3}, 0.96, 0.01},            // similar
		{nil, nil, 0, 1e-10},                                       // empty
		{[]float64{}, []float64{}, 0, 1e-10},                       // empty
		{[]float64{0, 0}, []float64{0, 0}, 0, 1e-10},              // zero vectors
	}

	for i, tc := range cases {
		got := cosineSim(tc.a, tc.b)
		if math.Abs(got-tc.want) > tc.eps {
			t.Errorf("case %d: cosineSim(%v, %v) = %f, want %f (±%f)", i, tc.a, tc.b, got, tc.want, tc.eps)
		}
	}
}

func TestCharNgrams(t *testing.T) {
	grams := charNgrams("hello", 3)
	expected := map[string]bool{"hel": true, "ell": true, "llo": true}
	if len(grams) != len(expected) {
		t.Errorf("charNgrams(hello, 3) got %d grams, want %d", len(grams), len(expected))
	}
	for g := range expected {
		if !grams[g] {
			t.Errorf("missing ngram %q", g)
		}
	}

	// String shorter than n → empty
	empty := charNgrams("ab", 3)
	if len(empty) != 0 {
		t.Errorf("charNgrams(ab, 3) should be empty, got %d", len(empty))
	}
}

func TestNgramJaccard(t *testing.T) {
	// Identical strings → 1.0
	sim := ngramJaccard("hello", "hello", 3)
	if math.Abs(sim-1.0) > 1e-10 {
		t.Errorf("ngramJaccard(hello, hello) = %f, want 1.0", sim)
	}

	// Completely different → should be low
	sim = ngramJaccard("abcdef", "uvwxyz", 3)
	if sim > 0.1 {
		t.Errorf("ngramJaccard(abcdef, uvwxyz) = %f, want < 0.1", sim)
	}

	// Empty strings → 0
	sim = ngramJaccard("", "", 3)
	if sim != 0 {
		t.Errorf("ngramJaccard('', '') = %f, want 0", sim)
	}
}

func TestEmbeddingInterface_Swappable(t *testing.T) {
	// Verify that a mock implementation satisfies VerbEmbedding
	var _ VerbEmbedding = &mockVerbEmbedding{}
	var _ ObjectSimilarity = &mockObjectSimilarity{}
}

// Mock implementations for interface compliance testing
type mockVerbEmbedding struct{}

func (m *mockVerbEmbedding) Similarity(v1, v2 string) float64           { return 0.5 }
func (m *mockVerbEmbedding) BestCanon(v string, min float64) (string, float64) { return "mock", 1.0 }
func (m *mockVerbEmbedding) Dimension() int                              { return 8 }

type mockObjectSimilarity struct{}

func (m *mockObjectSimilarity) Similarity(o1, o2 string) float64              { return 0.5 }
func (m *mockObjectSimilarity) BestCluster(o string, min float64) (string, float64) { return "mock", 1.0 }

func TestVerbEmbeddings_SymmetricSimilarity(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()

	pairs := [][2]string{
		{"extract", "fetch"},
		{"analyze", "store"},
		{"deliver", "persist"},
	}

	for _, pair := range pairs {
		sim1 := emb.Similarity(pair[0], pair[1])
		sim2 := emb.Similarity(pair[1], pair[0])
		if math.Abs(sim1-sim2) > 1e-10 {
			t.Errorf("Similarity(%q, %q) = %f != Similarity(%q, %q) = %f",
				pair[0], pair[1], sim1, pair[1], pair[0], sim2)
		}
	}
}

func TestVerbEmbeddings_IntraGroupHigher(t *testing.T) {
	emb := NewPrecomputedVerbEmbeddings()

	// Same-group similarity should be higher than cross-group
	intraGroup := emb.Similarity("extract", "fetch")    // both acquire
	crossGroup := emb.Similarity("extract", "deliver")  // acquire vs deliver

	if intraGroup <= crossGroup {
		t.Errorf("intra-group sim (%f) should exceed cross-group sim (%f)", intraGroup, crossGroup)
	}
}

// ---- Enriched perturbative tests ----

// runEnrichedBaseline runs the mission pipeline with enrichment on unperturbed fixtures.
func runEnrichedBaseline() *PlanResult {
	services := makeMissionFixtures()
	config := DefaultPlanConfig()
	config.Name = "enriched-baseline"
	config.Enrichment = DefaultEnrichmentConfig()
	config.Enrichment.Enabled = true
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	return RunMissionPipeline(services, "tech", config)
}

// perturbEnriched runs the enriched pipeline on mutated fixtures.
func perturbEnriched(mutate func([]MissionService)) *PlanResult {
	services := makeMissionFixtures()
	mutate(services)
	config := DefaultPlanConfig()
	config.Name = "enriched-perturbed"
	config.Enrichment = DefaultEnrichmentConfig()
	config.Enrichment.Enabled = true
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	return RunMissionPipeline(services, "tech", config)
}

func TestPerturbativeEnriched_SynonymSubstitution(t *testing.T) {
	baseline := runEnrichedBaseline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in enriched baseline — Tucker path not exercised")
	}

	// Also run non-enriched baseline for comparison
	hardBaseline := runBaselinePipeline()
	if hardBaseline.CoordinateFeatures == nil {
		t.Skip("no discovered coordinates in hard baseline")
	}

	perturbedResult := perturbEnriched(func(services []MissionService) {
		for i := range services {
			for j := range services[i].UseCases.Tech {
				uc := &services[i].UseCases.Tech[j]
				uc.Title = strings.ReplaceAll(uc.Title, "Security", "Protection")
				uc.Title = strings.ReplaceAll(uc.Title, "Audit", "Analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "vulnerability", "security flaw")
				uc.Solution = strings.ReplaceAll(uc.Solution, "scanning", "analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "compliance", "regulatory adherence")
			}
			services[i].Tech.Solution = strings.ReplaceAll(services[i].Tech.Solution, "scanning", "analysis")
		}
	})

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("enriched perturbed run produced no discovered coordinates")
	}

	// Enriched synonym similarity
	enrichedSim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)

	// Hard synonym similarity (for comparison)
	hardPerturbed := perturbFixtures(func(services []MissionService) {
		for i := range services {
			for j := range services[i].UseCases.Tech {
				uc := &services[i].UseCases.Tech[j]
				uc.Title = strings.ReplaceAll(uc.Title, "Security", "Protection")
				uc.Title = strings.ReplaceAll(uc.Title, "Audit", "Analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "vulnerability", "security flaw")
				uc.Solution = strings.ReplaceAll(uc.Solution, "scanning", "analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "compliance", "regulatory adherence")
			}
			services[i].Tech.Solution = strings.ReplaceAll(services[i].Tech.Solution, "scanning", "analysis")
		}
	})
	hardConfig := DefaultPlanConfig()
	hardConfig.Name = "hard-synonym-perturbed"
	hardPerturbedResult := RunMissionPipeline(hardPerturbed, "tech", hardConfig)

	hardSim := 0.0
	if hardPerturbedResult.CoordinateFeatures != nil {
		hardSim = coordinateSetSimilarity(hardBaseline.CoordinateFeatures, hardPerturbedResult.CoordinateFeatures)
	}

	t.Logf("Synonym substitution — enriched sim=%.2f, hard sim=%.2f (higher is better)", enrichedSim, hardSim)
	t.Logf("  Enriched baseline coords: %v", coordinateDisplayNames(baseline.CoordinateFeatures))
	t.Logf("  Enriched perturbed coords: %v", coordinateDisplayNames(perturbedResult.CoordinateFeatures))

	// Coordinate count should be preserved (±1)
	baseCount := len(baseline.CoordinateFeatures)
	pertCount := len(perturbedResult.CoordinateFeatures)
	diff := baseCount - pertCount
	if diff < 0 {
		diff = -diff
	}
	if diff > 1 {
		t.Errorf("coordinate count diverged by %d (baseline=%d, perturbed=%d)", diff, baseCount, pertCount)
	}

	if enrichedSim < 0.2 {
		t.Errorf("enriched coordinate name similarity %.2f < 0.2 — structural breakdown", enrichedSim)
	}
}

func TestPerturbativeEnriched_UseCaseReordering(t *testing.T) {
	baseline := runEnrichedBaseline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in enriched baseline")
	}

	perturbedResult := perturbEnriched(func(services []MissionService) {
		for i := range services {
			ucs := services[i].UseCases.Tech
			if len(ucs) >= 2 {
				ucs[0], ucs[len(ucs)-1] = ucs[len(ucs)-1], ucs[0]
			}
		}
	})

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("enriched perturbed run produced no discovered coordinates")
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("Enriched use case reordering: coordinate similarity = %.2f", sim)

	if sim < 0.6 {
		t.Errorf("coordinate similarity %.2f < 0.6 — enriched pipeline sensitive to ordering", sim)
	}

	overlap := featureOverlapByCoord(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("  Feature overlap on matched coords: %.2f", overlap)
}

func TestPerturbativeEnriched_NoiseInjection(t *testing.T) {
	baseline := runEnrichedBaseline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in enriched baseline")
	}

	perturbedResult := perturbEnriched(func(services []MissionService) {
		for i := range services {
			services[i].UseCases.Tech = append(services[i].UseCases.Tech,
				MissionUseCase{
					Title:    "Lorem Ipsum Dolor Sit Amet",
					Problem:  "Placeholder problem that means nothing.",
					Solution: "Apply random transformations to arbitrary data streams.",
				},
				MissionUseCase{
					Title:    "Quantum Blockchain Synergy",
					Problem:  "Need to leverage quantum blockchain for synergistic outcomes.",
					Solution: "Deploy quantum-entangled microservices with blockchain consensus.",
				},
			)
		}
	})

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("enriched perturbed run produced no discovered coordinates")
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	baseCount := len(baseline.CoordinateFeatures)
	pertCount := len(perturbedResult.CoordinateFeatures)

	t.Logf("Enriched noise injection: coordinate name similarity = %.2f", sim)
	t.Logf("  Baseline: %d coords, Perturbed: %d coords", baseCount, pertCount)

	// Noise should not collapse existing coordinates
	if pertCount < baseCount-1 {
		t.Errorf("noise collapsed coordinates: baseline=%d, perturbed=%d", baseCount, pertCount)
	}

	if sim == 0 && baseCount > 0 && pertCount > 0 {
		t.Errorf("zero coordinate name overlap — noise completely displaced all real coordinates")
	}
}

func TestPerturbativeEnriched_ServiceRenaming(t *testing.T) {
	baseline := runEnrichedBaseline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in enriched baseline")
	}

	perturbedResult := perturbEnriched(func(services []MissionService) {
		for i := range services {
			switch services[i].Key {
			case "secure":
				services[i].Key = "security"
				services[i].ServiceID = "haiphen_security"
			case "risk":
				services[i].Key = "risk_engine"
				services[i].ServiceID = "haiphen_risk_engine"
			}
		}
	})

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("enriched perturbed run produced no discovered coordinates")
	}

	baselineCoordCount := len(baseline.CoordinateFeatures)
	perturbedCoordCount := len(perturbedResult.CoordinateFeatures)

	t.Logf("Enriched service renaming: baseline=%d coords, perturbed=%d coords",
		baselineCoordCount, perturbedCoordCount)

	diff := baselineCoordCount - perturbedCoordCount
	if diff < 0 {
		diff = -diff
	}
	if diff > 1 {
		t.Errorf("coordinate count diverged by %d (baseline=%d, perturbed=%d)",
			diff, baselineCoordCount, perturbedCoordCount)
	}

	// Feature type distribution should be similar
	baselineTypeCounts := make(map[AssetType]int)
	perturbedTypeCounts := make(map[AssetType]int)
	for _, cf := range baseline.CoordinateFeatures {
		for _, sf := range cf.Scored {
			baselineTypeCounts[sf.AssetType]++
		}
	}
	for _, cf := range perturbedResult.CoordinateFeatures {
		for _, sf := range cf.Scored {
			perturbedTypeCounts[sf.AssetType]++
		}
	}

	for at, baseCount := range baselineTypeCounts {
		pertCount := perturbedTypeCounts[at]
		if baseCount == 0 {
			continue
		}
		ratio := float64(pertCount) / float64(baseCount)
		if ratio < 0.5 || ratio > 2.0 {
			t.Errorf("type %q count diverged: baseline=%d, perturbed=%d (ratio=%.2f)",
				at, baseCount, pertCount, ratio)
		}
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("  Coordinate name similarity: %.2f (expected low due to renamed services)", sim)
}

func TestPerturbativeEnriched_DensityImprovement(t *testing.T) {
	// Verify that enrichment produces a denser tensor than baseline
	services := makeMissionFixtures()

	hardConfig := DefaultPlanConfig()
	hardConfig.Name = "hard-density"
	hardResult := RunMissionPipeline(services, "tech", hardConfig)

	enrichedConfig := DefaultPlanConfig()
	enrichedConfig.Name = "enriched-density"
	enrichedConfig.Enrichment = DefaultEnrichmentConfig()
	enrichedConfig.Enrichment.Enabled = true
	enrichedResult := RunMissionPipeline(services, "tech", enrichedConfig)

	if hardResult.Tensor == nil || enrichedResult.Tensor == nil {
		t.Skip("tensor not available")
	}

	hardDensity := hardResult.Tensor.Density()
	enrichedDensity := enrichedResult.Tensor.Density()

	t.Logf("Tensor density: hard=%.4f (%.2f%%), enriched=%.4f (%.2f%%)",
		hardDensity, hardDensity*100, enrichedDensity, enrichedDensity*100)
	t.Logf("Hard tensor:     %dx%dx%d (%d cells)",
		hardResult.Tensor.DimS, hardResult.Tensor.DimA, hardResult.Tensor.DimO,
		len(hardResult.Tensor.Data))
	t.Logf("Enriched tensor: %dx%dx%d (%d cells)",
		enrichedResult.Tensor.DimS, enrichedResult.Tensor.DimA, enrichedResult.Tensor.DimO,
		len(enrichedResult.Tensor.Data))

	// On small fixtures (2 services), enrichment may not change density because
	// there aren't enough overlapping triples to benefit from sum-with-decay.
	// On real mission.js (8 services), density improves ~33% (1.56% → 2.08%).
	// Here we check the weaker invariant: enrichment should not decrease density.
	if enrichedDensity < hardDensity {
		t.Errorf("enriched density (%.4f) should not be less than hard density (%.4f)", enrichedDensity, hardDensity)
	}

	// Enriched should have fewer or equal action dimensions (soft canonicalization merges synonyms)
	if enrichedResult.Tensor.DimA > hardResult.Tensor.DimA {
		t.Errorf("enriched actions (%d) should be <= hard actions (%d)",
			enrichedResult.Tensor.DimA, hardResult.Tensor.DimA)
	}

	// Log improvement ratio for monitoring
	if hardDensity > 0 {
		ratio := enrichedDensity / hardDensity
		t.Logf("Density ratio (enriched/hard): %.2fx", ratio)
	}
}
