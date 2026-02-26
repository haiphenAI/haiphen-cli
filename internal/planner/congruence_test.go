package planner

import (
	"math"
	"testing"
)

// ---- Score Variance ----

func TestMetricScoreVariance_High(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Score: 0.9}, {ID: "2", Score: 0.3}, {ID: "3", Score: 0.1},
			}},
			{Name: "b", Items: []RequirementItem{
				{ID: "4", Score: 0.8}, {ID: "5", Score: 0.2},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricScoreVariance(doc, nil, DefaultPlanConfig(), cc)
	if m.Score < 0.9 {
		t.Errorf("expected high score for varied scores, got %.4f", m.Score)
	}
}

func TestMetricScoreVariance_Flat(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Score: 0.5}, {ID: "2", Score: 0.5}, {ID: "3", Score: 0.5},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	cfg := DefaultPlanConfig()
	m := metricScoreVariance(doc, nil, cfg, cc)
	if m.Score > 0.1 {
		t.Errorf("expected low score for flat scores, got %.4f", m.Score)
	}
	// With enrichment enabled by default, the enrichment.enabled correction
	// is NOT emitted (it's only suggested when enrichment is off).
	// Verify that flat scores still produce a low metric score regardless.
	t.Logf("Score=%.4f, corrections=%d", m.Score, len(m.Corrections))
}

func TestMetricScoreVariance_Flat_EnrichmentDisabled(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Score: 0.5}, {ID: "2", Score: 0.5}, {ID: "3", Score: 0.5},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	cfg := DefaultPlanConfig()
	cfg.Enrichment.Enabled = false
	m := metricScoreVariance(doc, nil, cfg, cc)
	if m.Score > 0.1 {
		t.Errorf("expected low score for flat scores, got %.4f", m.Score)
	}
	// Should emit enrichment correction when enrichment is disabled
	hasEnrichment := false
	for _, c := range m.Corrections {
		if c.Parameter == "enrichment.enabled" {
			hasEnrichment = true
		}
	}
	if !hasEnrichment {
		t.Error("expected enrichment.enabled correction for flat scores when enrichment disabled")
	}
}

// ---- Coordinate Coverage ----

func TestMetricCoordinateCoverage_Full(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{{ID: "1"}}},
			{Name: "b", Items: []RequirementItem{{ID: "2"}}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricCoordinateCoverage(doc, DefaultPlanConfig(), DefaultAggregationSchema(), cc)
	if m.Score != 1.0 {
		t.Errorf("expected score=1.0 for full coverage, got %.4f", m.Score)
	}
}

func TestMetricCoordinateCoverage_Empty(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{{ID: "1"}}},
			{Name: "b", Items: nil}, // empty
			{Name: "c", Items: []RequirementItem{{ID: "2"}}},
		},
	}
	cc := DefaultCongruenceConfig()
	cfg := DefaultPlanConfig()
	cfg.MergeEmptyCoords = false // explicitly disable to test correction suggestion
	m := metricCoordinateCoverage(doc, cfg, DefaultAggregationSchema(), cc)
	// Entropy-based: 2 coords with 1 item each, 1 empty.
	// entropy(0.5,0.5)/log2(3) ≈ 0.63 × (2/3 empty penalty) ≈ 0.42
	if m.Score > 0.85 {
		t.Errorf("expected score below target (0.85) due to empty coord + uneven dist, got %.4f", m.Score)
	}
	if m.Score < 0.1 {
		t.Errorf("expected non-trivial score, got %.4f", m.Score)
	}
	hasMerge := false
	for _, c := range m.Corrections {
		if c.Parameter == "merge_empty_coords" {
			hasMerge = true
		}
	}
	if !hasMerge {
		t.Error("expected merge_empty_coords correction")
	}
}

// ---- Dependency Completeness ----

func TestMetricDepCompleteness_Resolved(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "item_1", DependsOn: []string{"item_2"}},
				{ID: "item_2"},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricDependencyCompleteness(doc, cc)
	if m.Score != 1.0 {
		t.Errorf("expected score=1.0 for resolved deps, got %.4f", m.Score)
	}
}

func TestMetricDepCompleteness_Dangling(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "item_1", DependsOn: []string{"item_2", "item_missing"}},
				{ID: "item_2"},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricDependencyCompleteness(doc, cc)
	if m.Score != 0.5 {
		t.Errorf("expected score=0.5 (1 of 2 resolved), got %.4f", m.Score)
	}
	hasRequiresCap := false
	for _, c := range m.Corrections {
		if c.Parameter == "graph.requires_cap" {
			hasRequiresCap = true
		}
	}
	if !hasRequiresCap {
		t.Error("expected graph.requires_cap correction")
	}
}

// ---- MVP Path Diversity ----

func TestMetricMVPDiversity_Diverse(t *testing.T) {
	// Cross-coordinate diversity is weighted 0.7, within-coord 0.3.
	// Two coords with disjoint paths should score high.
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", MVPPath: []string{"x", "y", "z"}},
			}},
			{Name: "b", Items: []RequirementItem{
				{ID: "2", MVPPath: []string{"a", "b", "c"}},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricMVPPathDiversity(doc, cc)
	// cross-coord Jaccard distance = 1.0 (disjoint), combined = 1.0*0.7 = 0.7
	// score = 0.7/0.50 → clamped to 1.0
	if m.Score < 0.9 {
		t.Errorf("expected high score for cross-coord diverse paths, got %.4f", m.Score)
	}
}

func TestMetricMVPDiversity_Identical(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", MVPPath: []string{"x", "y", "z"}},
				{ID: "2", MVPPath: []string{"x", "y", "z"}},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricMVPPathDiversity(doc, cc)
	if m.Score > 0.1 {
		t.Errorf("expected low score for identical paths, got %.4f", m.Score)
	}
}

// ---- Phase Differentiation ----

func TestMetricPhaseDiff_Varied(t *testing.T) {
	doc := &RequirementsDoc{
		Phases: []PhaseRequirement{
			{Phase: 1, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.5}, {Name: "b", Delta: 0.1}}},
			{Phase: 2, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.1}, {Name: "b", Delta: 0.8}}},
			{Phase: 3, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.01}, {Name: "b", Delta: 0.3}}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricPhaseDifferentiation(doc, cc)
	if m.Score < 0.9 {
		t.Errorf("expected high score for varied phases, got %.4f", m.Score)
	}
}

func TestMetricPhaseDiff_Uniform(t *testing.T) {
	doc := &RequirementsDoc{
		Phases: []PhaseRequirement{
			{Phase: 1, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.3}}},
			{Phase: 2, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.3}}},
			{Phase: 3, Coordinates: []PhaseCoordinate{{Name: "a", Delta: 0.3}}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricPhaseDifferentiation(doc, cc)
	if m.Score > 0.1 {
		t.Errorf("expected low score for uniform phases, got %.4f", m.Score)
	}
}

// ---- Item Specificity ----

func TestMetricItemSpecificity_Concrete(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Title: "haiphen scan --target foo", AssetType: string(AssetCLICommand)},
				{ID: "2", Title: "GET /v1/reports", AssetType: string(AssetAPIEndpoint), DependsOn: []string{"1"}},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricItemSpecificity(doc, DefaultPlanConfig(), cc)
	if m.Score < 0.9 {
		t.Errorf("expected high score for concrete items, got %.4f", m.Score)
	}
}

func TestMetricItemSpecificity_Hollow(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Title: "endpoint", AssetType: string(AssetAPIEndpoint), Description: "request_body (object)"},
				{ID: "2", Title: "command", AssetType: string(AssetCLICommand)},
				{ID: "3", Title: "task", AssetType: string(AssetFeature)},
			}},
		},
	}
	cc := DefaultCongruenceConfig()
	m := metricItemSpecificity(doc, DefaultPlanConfig(), cc)
	if m.Score > 0.1 {
		t.Errorf("expected low score for hollow items, got %.4f", m.Score)
	}
}

// ---- Tensor Population ----

func TestMetricTensorPop_Ok(t *testing.T) {
	// 8×8×25 = 1600 cells. 48 nonzeros = 3% density = target.
	doc := &RequirementsDoc{
		Metadata:   RequirementsMetadata{TensorDimensions: [3]int{8, 8, 25}},
		Provenance: ProvenanceSummary{TensorNonzeros: 48},
	}
	cc := DefaultCongruenceConfig()
	m := metricTensorPopulation(doc, cc)
	if m.Score < 0.95 {
		t.Errorf("expected score≈1.0 at target density, got %.4f", m.Score)
	}
}

func TestMetricTensorPop_BelowTarget(t *testing.T) {
	// 8×8×25 = 1600 cells. 24 nonzeros = 1.5% density = half target.
	doc := &RequirementsDoc{
		Metadata:   RequirementsMetadata{TensorDimensions: [3]int{8, 8, 25}},
		Provenance: ProvenanceSummary{TensorNonzeros: 24},
	}
	cc := DefaultCongruenceConfig()
	m := metricTensorPopulation(doc, cc)
	if m.Score < 0.3 || m.Score > 0.7 {
		t.Errorf("expected score≈0.5 at half target density, got %.4f", m.Score)
	}
}

func TestMetricTensorPop_Zero(t *testing.T) {
	doc := &RequirementsDoc{
		Metadata:   RequirementsMetadata{TensorDimensions: [3]int{0, 0, 0}},
		Provenance: ProvenanceSummary{TensorNonzeros: 0},
	}
	cc := DefaultCongruenceConfig()
	m := metricTensorPopulation(doc, cc)
	if m.Score != 0.0 {
		t.Errorf("expected score=0.0, got %.4f", m.Score)
	}
}

// ---- ApplyCorrections ----

func TestApplyCorrections_Graduated(t *testing.T) {
	cfg := DefaultPlanConfig()
	schema := DefaultAggregationSchema()
	corrections := []ParameterCorrection{
		{Parameter: "registry.action_bonus_mult", Suggested: 0.5, Priority: 2},
	}
	ApplyCongruenceCorrections(&cfg, &schema, corrections, 0.30)

	// 0.3 + 0.30*(0.5-0.3) = 0.3 + 0.06 = 0.36
	expected := 0.36
	if math.Abs(cfg.ActionBonusMult-expected) > 0.01 {
		t.Errorf("expected ActionBonusMult≈%.2f, got %.4f", expected, cfg.ActionBonusMult)
	}
}

func TestApplyCorrections_BinaryFlip(t *testing.T) {
	cfg := DefaultPlanConfig()
	schema := DefaultAggregationSchema()
	corrections := []ParameterCorrection{
		{Parameter: "enrichment.enabled", Suggested: 1.0, Priority: 0},
	}
	ApplyCongruenceCorrections(&cfg, &schema, corrections, 0.30)
	if !cfg.Enrichment.Enabled {
		t.Error("expected enrichment.enabled to flip to true")
	}
}

func TestApplyCorrections_Priority(t *testing.T) {
	cfg := DefaultPlanConfig()
	schema := DefaultAggregationSchema()

	// P0 and P2 corrections
	corrections := []ParameterCorrection{
		{Parameter: "registry.action_bonus_mult", Suggested: 0.5, Priority: 2},
		{Parameter: "enrichment.enabled", Suggested: 1.0, Priority: 0},
	}
	ApplyCongruenceCorrections(&cfg, &schema, corrections, 0.30)

	// Both should be applied — enrichment first (P0), then action bonus (P2)
	if !cfg.Enrichment.Enabled {
		t.Error("expected enrichment flipped")
	}
	if math.Abs(cfg.ActionBonusMult-0.36) > 0.01 {
		t.Errorf("expected ActionBonusMult≈0.36, got %.4f", cfg.ActionBonusMult)
	}
}

// ---- EvaluateCongruence ----

func TestEvaluateCongruence_Healthy(t *testing.T) {
	doc := &RequirementsDoc{
		Metadata: RequirementsMetadata{TensorDimensions: [3]int{8, 8, 25}},
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Score: 0.9, Title: "cmd --flag", AssetType: string(AssetCLICommand),
					DependsOn: []string{"2"}, MVPPath: []string{"x", "y"}},
				{ID: "2", Score: 0.3, Title: "GET /v1/data", AssetType: string(AssetAPIEndpoint)},
			}},
			{Name: "b", Items: []RequirementItem{
				{ID: "3", Score: 0.7, Title: "deploy --env prod", AssetType: string(AssetCLICommand),
					MVPPath: []string{"a", "b", "c"}},
				{ID: "4", Score: 0.1, Title: "webhook handler", AssetType: string(AssetWebhookEvent),
					Description: "Processes incoming webhook payloads with field validation"},
			}},
		},
		Provenance: ProvenanceSummary{TensorNonzeros: 24},
	}

	cc := DefaultCongruenceConfig()
	cfg := DefaultPlanConfig()
	cfg.Enrichment.Enabled = true
	report := EvaluateCongruence(doc, nil, nil, cfg, DefaultAggregationSchema(), cc)

	if report.Overall < 0.5 {
		t.Errorf("expected decent overall score for healthy doc, got %.4f", report.Overall)
	}
	if len(report.Metrics) != 8 {
		t.Errorf("expected 8 metrics, got %d", len(report.Metrics))
	}
}

func TestEvaluateCongruence_AllGaps(t *testing.T) {
	doc := &RequirementsDoc{
		Metadata: RequirementsMetadata{TensorDimensions: [3]int{0, 0, 0}},
		Coordinates: []CoordinateRequirement{
			{Name: "a", Items: []RequirementItem{
				{ID: "1", Score: 0.5, Title: "x", DependsOn: []string{"missing"}},
				{ID: "2", Score: 0.5, Title: "y"},
			}},
			{Name: "b", Items: nil}, // empty
		},
		Provenance: ProvenanceSummary{TensorNonzeros: 0},
	}

	cc := DefaultCongruenceConfig()
	report := EvaluateCongruence(doc, nil, nil, DefaultPlanConfig(), DefaultAggregationSchema(), cc)

	if report.Converged {
		t.Error("expected NOT converged for all-gap doc")
	}
	if len(report.Corrections) == 0 {
		t.Error("expected corrections for all-gap doc")
	}
}

// ---- RunCongruenceLoop (synthetic) ----

func TestRunCongruenceLoop_Converges(t *testing.T) {
	// We can't run the full pipeline in unit tests without mission data,
	// so we test the loop mechanics with a very simple scenario.
	// The actual convergence is tested in E2E.
	cc := DefaultCongruenceConfig()
	cc.MaxIterations = 2

	// Build minimal mission services for a small pipeline run
	services := makeSyntheticMissionServices()
	cfg := DefaultPlanConfig()
	cfg.DiscoveryMode = ModeService // faster, no Tucker
	schema := DefaultAggregationSchema()

	doc, report, _, err := RunCongruenceLoop(services, "tech", cfg, schema, cc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if doc == nil {
		t.Fatal("expected non-nil doc")
	}
	if report == nil {
		t.Fatal("expected non-nil report")
	}
	if len(report.History) == 0 {
		t.Error("expected non-empty history")
	}
}

func TestRunCongruenceLoop_Stagnation(t *testing.T) {
	cc := DefaultCongruenceConfig()
	cc.MaxIterations = 5
	cc.MinImprovement = 100.0 // impossibly high — forces stagnation

	services := makeSyntheticMissionServices()
	cfg := DefaultPlanConfig()
	cfg.DiscoveryMode = ModeService
	schema := DefaultAggregationSchema()

	_, report, _, err := RunCongruenceLoop(services, "tech", cfg, schema, cc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should exit due to stagnation before max iterations
	if report.Iteration >= cc.MaxIterations {
		t.Errorf("expected early exit due to stagnation, ran %d iterations", report.Iteration)
	}
}

func TestRunCongruenceLoop_MonotonicImprovement(t *testing.T) {
	cc := DefaultCongruenceConfig()
	cc.MaxIterations = 3

	services := makeSyntheticMissionServices()
	cfg := DefaultPlanConfig()
	cfg.DiscoveryMode = ModeService
	schema := DefaultAggregationSchema()

	_, report, _, err := RunCongruenceLoop(services, "tech", cfg, schema, cc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Score should not decrease significantly between iterations
	for i := 1; i < len(report.History); i++ {
		if report.History[i] < report.History[i-1]-0.05 {
			t.Errorf("score decreased from %.4f to %.4f at iteration %d",
				report.History[i-1], report.History[i], i)
		}
	}
}

// ---- Helper: synthetic mission services for loop tests ----

func makeSyntheticMissionServices() []MissionService {
	return []MissionService{
		{
			Key:       "core",
			ServiceID: "haiphen_core",
			Tech: MissionLens{
				Name:     "Data Pipeline",
				Problem:  "Raw data is unstructured and scattered.",
				Solution: "Automated extraction and transformation pipeline.",
			},
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{
						Title:    "Process data pipeline",
						Problem:  "Data arrives in heterogeneous formats.",
						Solution: "Extract and transform raw data into structured outputs via automated pipeline.",
					},
					{
						Title:    "Generate reports",
						Problem:  "No periodic reporting infrastructure.",
						Solution: "Build periodic reports from processed data with PDF export.",
					},
				},
			},
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Local: MissionInstallTarget{
						Snippet:  "haiphen core process --target ./data",
						Features: []string{"Data extraction", "Schema validation"},
					},
				},
			},
			Integration: MissionIntegrationSet{
				Tech: MissionIntegration{
					API:           "curl -X POST https://api.haiphen.io/v1/process",
					WebhookEvents: []string{"data.ready", "pipeline.complete"},
				},
			},
		},
		{
			Key:       "auth",
			ServiceID: "haiphen_auth",
			Tech: MissionLens{
				Name:     "Auth Service",
				Problem:  "No centralized authentication.",
				Solution: "OAuth and API key management service.",
			},
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{
						Title:    "Authenticate users",
						Problem:  "Identity verification is manual.",
						Solution: "Verify identity via OAuth or API key with automatic token refresh.",
					},
				},
			},
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Local: MissionInstallTarget{
						Snippet: "haiphen auth login --provider oauth",
					},
				},
			},
			Integration: MissionIntegrationSet{
				Tech: MissionIntegration{
					API:           "curl -X POST https://api.haiphen.io/v1/auth",
					WebhookEvents: []string{"auth.login", "auth.revoke"},
				},
			},
		},
	}
}

// ---- Helpers tests ----

func TestJaccardDistance(t *testing.T) {
	d := jaccardDistance([]string{"a", "b", "c"}, []string{"a", "b", "c"})
	if d != 0 {
		t.Errorf("identical sets should have distance 0, got %.4f", d)
	}

	d2 := jaccardDistance([]string{"a", "b"}, []string{"c", "d"})
	if d2 != 1.0 {
		t.Errorf("disjoint sets should have distance 1, got %.4f", d2)
	}
}

func TestVariance(t *testing.T) {
	v := variance([]float64{1, 1, 1})
	if v != 0 {
		t.Errorf("expected 0 variance for identical values, got %.4f", v)
	}

	v2 := variance([]float64{0, 10})
	if v2 < 20 {
		t.Errorf("expected large variance for [0,10], got %.4f", v2)
	}
}
