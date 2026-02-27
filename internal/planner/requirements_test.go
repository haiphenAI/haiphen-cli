package planner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// ---- Schema tests ----

func TestDefaultAggregationSchema(t *testing.T) {
	s := DefaultAggregationSchema()
	if s.Name != "default" {
		t.Errorf("expected name 'default', got %q", s.Name)
	}
	if len(s.Levels) != 6 {
		t.Errorf("expected 6 levels, got %d", len(s.Levels))
	}

	// Graph level should have 80% prune threshold
	graphCfg := s.Levels[LevelGraph]
	if graphCfg.PruneThreshold != 0.80 {
		t.Errorf("graph prune threshold: expected 0.80, got %v", graphCfg.PruneThreshold)
	}
}

func TestFinanceAggregationSchema(t *testing.T) {
	s := FinanceAggregationSchema()
	if s.Name != "finance" {
		t.Errorf("expected name 'finance', got %q", s.Name)
	}

	// Finance should have tighter pruning
	graphCfg := s.Levels[LevelGraph]
	if graphCfg.PruneThreshold != 0.70 {
		t.Errorf("finance graph prune: expected 0.70, got %v", graphCfg.PruneThreshold)
	}
	if graphCfg.WeightFloor != 0.2 {
		t.Errorf("finance graph weight floor: expected 0.2, got %v", graphCfg.WeightFloor)
	}
}

func TestMinimalAggregationSchema(t *testing.T) {
	s := MinimalAggregationSchema()
	if s.Name != "minimal" {
		t.Errorf("expected name 'minimal', got %q", s.Name)
	}

	reqCfg := s.Levels[LevelRequirement]
	if reqCfg.MaxItems != 25 {
		t.Errorf("minimal max items: expected 25, got %d", reqCfg.MaxItems)
	}
}

func TestLookupSchema(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"default", "default"},
		{"finance", "finance"},
		{"Finance", "finance"},
		{"minimal", "minimal"},
		{"mvp", "minimal"},
		{"unknown", "default"},
		{"", "default"},
	}

	for _, tt := range tests {
		s := LookupSchema(tt.input)
		if s.Name != tt.expected {
			t.Errorf("LookupSchema(%q) = %q, want %q", tt.input, s.Name, tt.expected)
		}
	}
}

// ---- AggregationLevel tests ----

func TestAggregationLevel_String(t *testing.T) {
	tests := []struct {
		level    AggregationLevel
		expected string
	}{
		{LevelTriple, "triple"},
		{LevelTensor, "tensor"},
		{LevelCoordinate, "coordinate"},
		{LevelGraph, "graph"},
		{LevelTool, "tool"},
		{LevelRequirement, "requirement"},
		{AggregationLevel(99), "level_99"},
	}

	for _, tt := range tests {
		if got := tt.level.String(); got != tt.expected {
			t.Errorf("Level %d String() = %q, want %q", tt.level, got, tt.expected)
		}
	}
}

// ---- FeatureToToolSpec tests ----

func TestFeatureToToolSpec_CLI(t *testing.T) {
	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    "risk",
			AssetType:  AssetCLICommand,
			Identifier: "haiphen risk simulate --scenarios crash",
			Detail:     "haiphen risk simulate --scenarios crash",
			Verb:       "simulate",
		},
		Score: 0.85,
	}

	ts := FeatureToToolSpec(sf, nil)

	if ts.ToolType != ToolCLI {
		t.Errorf("expected ToolCLI, got %q", ts.ToolType)
	}
	if ts.Tier != 0 {
		t.Errorf("expected tier 0, got %d", ts.Tier)
	}
	if ts.Invocation != sf.Identifier {
		t.Errorf("invocation mismatch: got %q", ts.Invocation)
	}
	// Should parse --scenarios as a param
	foundParam := false
	for _, p := range ts.Inputs {
		if p.Name == "scenarios" {
			foundParam = true
		}
	}
	if !foundParam {
		t.Error("expected 'scenarios' param from CLI parsing")
	}
}

func TestFeatureToToolSpec_API(t *testing.T) {
	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    "risk",
			AssetType:  AssetAPIEndpoint,
			Identifier: "POST /v1/risk/simulate",
			Detail:     "curl -X POST https://api.haiphen.io/v1/risk/simulate",
			Verb:       "simulate",
		},
		Score: 0.75,
	}

	ts := FeatureToToolSpec(sf, nil)

	if ts.ToolType != ToolAPI {
		t.Errorf("expected ToolAPI, got %q", ts.ToolType)
	}
	if ts.Tier != 1 {
		t.Errorf("expected tier 1, got %d", ts.Tier)
	}
	if len(ts.Inputs) == 0 {
		t.Error("expected POST to have request_body input")
	}
	if len(ts.Outputs) == 0 {
		t.Error("expected API to have response output")
	}
}

func TestFeatureToToolSpec_Webhook(t *testing.T) {
	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    "risk",
			AssetType:  AssetWebhookEvent,
			Identifier: "risk.limit_breach",
			Detail:     "risk.limit_breach",
			Verb:       "risk",
		},
		Score: 0.60,
	}

	ts := FeatureToToolSpec(sf, nil)

	if ts.ToolType != ToolWebhook {
		t.Errorf("expected ToolWebhook, got %q", ts.ToolType)
	}
	if len(ts.Outputs) != 1 || ts.Outputs[0].Name != "event_payload" {
		t.Error("webhook should have event_payload output")
	}
}

func TestFeatureToToolSpec_WithGraph(t *testing.T) {
	// Build a graph with full tier chain: Feature(2) → API(1) → CLI(0)
	// Requires edges only connect adjacent tiers.
	cf := &CoordinateFeatures{
		Scored: []ScoredFeature{
			{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "parent-feat", Verb: "build"}, Score: 0.8},
			{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetAPIEndpoint, Identifier: "POST /v1/build", Verb: "build"}, Score: 0.6},
			{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "make build", Verb: "run"}, Score: 0.5},
		},
	}
	fg := BuildFeatureGraph(cf)

	// Feature (tier 2) should have requires edge to API (tier 1)
	sf := &cf.Scored[0]
	ts := FeatureToToolSpec(sf, fg)

	if len(ts.DependsOn) == 0 {
		t.Error("expected DependsOn to be populated from graph requires edges (Feature→API)")
	}
}

func TestFeatureToToolSpec_UseCase(t *testing.T) {
	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    "risk",
			AssetType:  AssetUseCase,
			Identifier: "Automated Risk Monitoring",
			Detail:     "Monitor positions in real-time and trigger alerts",
			Verb:       "monitor",
		},
		Score: 0.90,
	}

	ts := FeatureToToolSpec(sf, nil)

	if ts.ToolType != ToolComposite {
		t.Errorf("use_case should be ToolComposite, got %q", ts.ToolType)
	}
	if ts.Tier != 3 {
		t.Errorf("use_case should be tier 3, got %d", ts.Tier)
	}
}

// ---- ProvenanceChain tests ----

func TestBuildProvenanceChain_Full(t *testing.T) {
	// Create a minimal but complete pipeline state
	tensor := &Tensor3{
		Data:     []float64{0, 0, 0, 0, 0.5, 0, 0, 0},
		DimS:     2,
		DimA:     2,
		DimO:     2,
		Services: []string{"risk", "data"},
		Actions:  []string{"simulate", "fetch"},
		Objects:  []string{"portfolio", "market_data"},
	}

	dc := &DiscoveredCoordinate{
		CoordinateSpec: CoordinateSpec{
			Name:    "simulate",
			Mass:    1.5,
			Damping: 2.3,
		},
		LatentIndex:    0,
		ServiceWeights: []float64{0.8, 0.2},
		ActionLoadings: []float64{0.9, 0.1},
		SourceTriples: []SourceTriple{
			{Service: "risk", Action: "simulate", Input: "portfolio", Output: "results", Weight: 0.8},
		},
	}

	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{Service: "risk", AssetType: AssetCLICommand, Identifier: "haiphen risk simulate", Verb: "simulate"},
		Score:        0.85,
	}

	cf := &CoordinateFeatures{
		Scored: []ScoredFeature{*sf},
	}
	fg := BuildFeatureGraph(cf)

	ts := &ToolSpec{Name: "haiphen risk simulate", ToolType: ToolCLI}

	pc := BuildProvenanceChain(sf, "simulate", dc, tensor, fg, ts)

	if pc.Level != LevelRequirement {
		t.Errorf("expected LevelRequirement, got %v", pc.Level)
	}
	if pc.TripleRef == nil {
		t.Error("expected TripleRef to be set")
	}
	if pc.TripleRef != nil && pc.TripleRef.Service != "risk" {
		t.Errorf("TripleRef.Service = %q, want 'risk'", pc.TripleRef.Service)
	}
	if pc.CoordinateRef == nil {
		t.Error("expected CoordinateRef to be set")
	}
	if pc.CoordinateRef != nil && pc.CoordinateRef.Name != "simulate" {
		t.Errorf("CoordinateRef.Name = %q, want 'simulate'", pc.CoordinateRef.Name)
	}
	if pc.GraphRef == nil {
		t.Error("expected GraphRef to be set")
	}
	if pc.ToolRef == nil {
		t.Error("expected ToolRef to be set")
	}
	if pc.ToolRef != nil && pc.ToolRef.ToolType != ToolCLI {
		t.Errorf("ToolRef.ToolType = %q, want 'cli'", pc.ToolRef.ToolType)
	}
}

func TestBuildProvenanceChain_Partial(t *testing.T) {
	// No tensor, no graph — should still produce coordinate and triple refs
	dc := &DiscoveredCoordinate{
		CoordinateSpec: CoordinateSpec{Name: "deploy", Mass: 1.0, Damping: 2.0},
		LatentIndex:    1,
		ServiceWeights: []float64{0.3},
		ActionLoadings: []float64{0.7},
		SourceTriples: []SourceTriple{
			{Service: "infra", Action: "deploy", Output: "cluster", Weight: 0.6},
		},
	}

	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{Service: "infra", AssetType: AssetCloudDeploy, Identifier: "kubectl apply", Verb: "deploy"},
		Score:        0.5,
	}

	pc := BuildProvenanceChain(sf, "deploy", dc, nil, nil, nil)

	if pc.TripleRef == nil {
		t.Error("expected TripleRef even without tensor")
	}
	if pc.TensorRef != nil {
		t.Error("TensorRef should be nil when tensor is nil")
	}
	if pc.CoordinateRef == nil {
		t.Error("expected CoordinateRef")
	}
	if pc.GraphRef != nil {
		t.Error("GraphRef should be nil when fg is nil")
	}
	if pc.ToolRef != nil {
		t.Error("ToolRef should be nil when ts is nil")
	}
}

// ---- BuildRequirementsDoc tests ----

func TestBuildRequirementsDoc_Nil(t *testing.T) {
	doc := BuildRequirementsDoc(nil, DefaultAggregationSchema())
	if doc == nil {
		t.Fatal("expected non-nil doc for nil result")
	}
	if len(doc.Coordinates) != 0 {
		t.Error("expected 0 coordinates for nil result")
	}
}

func TestBuildRequirementsDoc_MinimalResult(t *testing.T) {
	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord1", Mass: 1.5, Damping: 2.3},
		},
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	if doc.Metadata.Name != "test" {
		t.Errorf("metadata name: expected 'test', got %q", doc.Metadata.Name)
	}
	if len(doc.Coordinates) != 1 {
		t.Fatalf("expected 1 coordinate, got %d", len(doc.Coordinates))
	}
	if doc.Coordinates[0].Name != "coord1" {
		t.Errorf("coord name: expected 'coord1', got %q", doc.Coordinates[0].Name)
	}
}

func TestBuildRequirementsDoc_WithFeatures(t *testing.T) {
	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "test"},
		Coordinates: []CoordinateSpec{
			{Name: "build", Mass: 1.5, Damping: 2.3},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{
				CoordinateSpec: CoordinateSpec{Name: "build", Mass: 1.5, Damping: 2.3},
				LatentIndex:    0,
				ServiceWeights: []float64{0.8},
				ActionLoadings: []float64{0.9},
				SourceTriples: []SourceTriple{
					{Service: "svc", Action: "build", Output: "artifact", Weight: 0.8},
				},
			},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"build": {
				CoordinateName: "build",
				DisplayName:    "build_system",
				Scored: []ScoredFeature{
					{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "make build", Detail: "make build", Verb: "build"}, Score: 0.9},
					{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "CI pipeline", Detail: "CI pipeline", Verb: "run"}, Score: 0.7},
					{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetUseCase, Identifier: "Automated Build", Detail: "Build on push", Verb: "build"}, Score: 0.5},
				},
				ByType: map[AssetType][]ScoredFeature{},
			},
		},
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	if len(doc.Coordinates) != 1 {
		t.Fatalf("expected 1 coordinate, got %d", len(doc.Coordinates))
	}

	cr := doc.Coordinates[0]
	if cr.DisplayName != "build_system" {
		t.Errorf("display name: expected 'build_system', got %q", cr.DisplayName)
	}
	if len(cr.Tools) == 0 {
		t.Error("expected tools to be populated")
	}
	if len(cr.Items) == 0 {
		t.Error("expected items to be populated")
	}

	// Verify provenance on first item
	if len(cr.Items) > 0 {
		item := cr.Items[0]
		if item.Provenance.CoordinateRef == nil {
			t.Error("first item should have CoordinateRef")
		}
	}

	// Check provenance summary
	if doc.Provenance.CoordinateCount != 1 {
		t.Errorf("provenance coord count: expected 1, got %d", doc.Provenance.CoordinateCount)
	}
	if doc.Provenance.RequirementCount == 0 {
		t.Error("provenance req count should be > 0")
	}
}

func TestBuildRequirementsDoc_WithGraphs(t *testing.T) {
	scored := []ScoredFeature{
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "cmd1", Detail: "cmd1", Verb: "run"}, Score: 0.9},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "feat1", Detail: "feat1", Verb: "build"}, Score: 0.7},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetUseCase, Identifier: "UC1", Detail: "Use case 1", Verb: "run"}, Score: 0.5},
	}

	cf := &CoordinateFeatures{
		CoordinateName: "coord1",
		DisplayName:    "test_coord",
		Scored:         scored,
		ByType:         map[AssetType][]ScoredFeature{},
	}
	fg := BuildFeatureGraph(cf)

	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "graph_test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord1", Mass: 1.5, Damping: 2.3},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{CoordinateSpec: CoordinateSpec{Name: "coord1"}, LatentIndex: 0},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{"coord1": cf},
		FeatureGraphs:      map[string]*FeatureGraph{"coord1": fg},
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	cr := doc.Coordinates[0]
	if cr.GraphMetrics == nil {
		t.Error("expected GraphMetrics to be populated")
	}
	if cr.GraphMetrics != nil && cr.GraphMetrics.NodeCount != 3 {
		t.Errorf("expected 3 graph nodes, got %d", cr.GraphMetrics.NodeCount)
	}

	// UC1 should have MVP path
	for _, item := range cr.Items {
		if item.AssetType == "use_case" && len(item.MVPPath) == 0 {
			t.Error("use_case item should have MVP path")
		}
	}

	// Graph provenance
	if doc.Provenance.GraphNodeCount == 0 {
		t.Error("provenance graph node count should be > 0")
	}
}

func TestBuildRequirementsDoc_SchemaPruning(t *testing.T) {
	scored := make([]ScoredFeature, 20)
	for i := 0; i < 20; i++ {
		scored[i] = ScoredFeature{
			FeatureTuple: FeatureTuple{
				Service:    "svc",
				AssetType:  AssetFeature,
				Identifier: fmt.Sprintf("feat_%d", i),
				Detail:     fmt.Sprintf("Feature %d", i),
				Verb:       "build",
			},
			Score: float64(20-i) * 0.05, // 1.0 down to 0.05
		}
	}

	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "prune_test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord1", Mass: 1.0, Damping: 2.0},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{CoordinateSpec: CoordinateSpec{Name: "coord1"}, LatentIndex: 0},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"coord1": {CoordinateName: "coord1", Scored: scored, ByType: map[AssetType][]ScoredFeature{}},
		},
	}

	// Default schema: 80% prune
	docDefault := BuildRequirementsDoc(result, DefaultAggregationSchema())
	defaultCount := len(docDefault.Coordinates[0].Items)

	// Minimal schema: 50% prune + max 25 items
	docMinimal := BuildRequirementsDoc(result, MinimalAggregationSchema())
	minimalCount := len(docMinimal.Coordinates[0].Items)

	if minimalCount >= defaultCount {
		t.Errorf("minimal schema should produce fewer items: minimal=%d, default=%d", minimalCount, defaultCount)
	}
}

// ---- InjectTrajectory tests ----

func TestInjectTrajectory(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Coordinates: []CoordinateRequirement{
			{Name: "build", Items: make([]RequirementItem, 5)},
			{Name: "deploy", Items: make([]RequirementItem, 3)},
		},
	}

	traj := TrajectoryData{
		Action:    21.45,
		Converged: true,
		Phases: []TrajPhase{
			{
				Phase: 1,
				Time:  []float64{0.0, 0.4},
				ActiveCoords: []struct {
					Name  string  `json:"name"`
					Start float64 `json:"start"`
					End   float64 `json:"end"`
					Delta float64 `json:"delta"`
				}{
					{Name: "build", Start: 0.0, End: 0.5, Delta: 0.5},
					{Name: "deploy", Start: 0.0, End: 0.3, Delta: 0.3},
				},
				Forces: map[string]float64{"build": 12.0, "deploy": 8.5},
			},
		},
	}

	InjectTrajectory(doc, traj)

	if doc.Metadata.TotalAction != 21.45 {
		t.Errorf("TotalAction: expected 21.45, got %v", doc.Metadata.TotalAction)
	}
	if len(doc.Phases) != 1 {
		t.Fatalf("expected 1 phase, got %d", len(doc.Phases))
	}

	phase := doc.Phases[0]
	if phase.TimeRange != [2]float64{0.0, 0.4} {
		t.Errorf("time range mismatch: %v", phase.TimeRange)
	}
	if len(phase.Coordinates) != 2 {
		t.Fatalf("expected 2 phase coords, got %d", len(phase.Coordinates))
	}

	buildPC := phase.Coordinates[0]
	if buildPC.ItemCount != 5 {
		t.Errorf("build item count: expected 5, got %d", buildPC.ItemCount)
	}
	if buildPC.Force != 12.0 {
		t.Errorf("build force: expected 12.0, got %v", buildPC.Force)
	}
}

func TestInjectTrajectory_NilDoc(t *testing.T) {
	// Should not panic
	InjectTrajectory(nil, TrajectoryData{})
}

// ---- VerifyProvenance tests ----

func TestVerifyProvenance_Complete(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{
				Items: []RequirementItem{
					{
						Provenance: ProvenanceChain{
							TripleRef:     &TripleRef{},
							CoordinateRef: &CoordinateRef{},
							GraphRef:      &GraphRef{},
							ToolRef:       &ToolRef{},
						},
					},
				},
			},
		},
	}

	complete, gaps := VerifyProvenance(doc)
	if complete != 1 || gaps != 0 {
		t.Errorf("expected 1 complete, 0 gaps; got %d complete, %d gaps", complete, gaps)
	}
}

func TestVerifyProvenance_WithGaps(t *testing.T) {
	doc := &RequirementsDoc{
		Coordinates: []CoordinateRequirement{
			{
				Items: []RequirementItem{
					{
						Provenance: ProvenanceChain{
							TripleRef:     &TripleRef{},
							CoordinateRef: &CoordinateRef{},
							// Missing GraphRef and ToolRef
						},
					},
					{
						Provenance: ProvenanceChain{
							TripleRef:     &TripleRef{},
							CoordinateRef: &CoordinateRef{},
							GraphRef:      &GraphRef{},
							ToolRef:       &ToolRef{},
						},
					},
				},
			},
		},
	}

	complete, gaps := VerifyProvenance(doc)
	if complete != 1 || gaps != 1 {
		t.Errorf("expected 1 complete, 1 gap; got %d complete, %d gaps", complete, gaps)
	}
}

// ---- SchemaLevels test ----

func TestSchemaLevels(t *testing.T) {
	levels := SchemaLevels(DefaultAggregationSchema())
	if len(levels) != 6 {
		t.Errorf("expected 6 levels, got %d", len(levels))
	}

	// Check first level
	if levels[0]["name"] != "triple" {
		t.Errorf("first level should be 'triple', got %v", levels[0]["name"])
	}
}

// ---- applySchemaFilter test ----

func TestApplySchemaFilter_WeightFloor(t *testing.T) {
	scored := []ScoredFeature{
		{FeatureTuple: FeatureTuple{Identifier: "a"}, Score: 0.9},
		{FeatureTuple: FeatureTuple{Identifier: "b"}, Score: 0.5},
		{FeatureTuple: FeatureTuple{Identifier: "c"}, Score: 0.1},
		{FeatureTuple: FeatureTuple{Identifier: "d"}, Score: 0.05},
	}

	graphCfg := LevelConfig{PruneThreshold: 1.0, WeightFloor: 0.1}
	toolCfg := LevelConfig{PruneThreshold: 1.0, WeightFloor: 0.0}

	filtered := applySchemaFilter(scored, graphCfg, toolCfg)
	if len(filtered) != 3 {
		t.Errorf("expected 3 items (floor=0.1 removes 0.05), got %d", len(filtered))
	}
}

func TestApplySchemaFilter_CumulativePrune(t *testing.T) {
	scored := []ScoredFeature{
		{FeatureTuple: FeatureTuple{Identifier: "a"}, Score: 5.0},
		{FeatureTuple: FeatureTuple{Identifier: "b"}, Score: 3.0},
		{FeatureTuple: FeatureTuple{Identifier: "c"}, Score: 1.5},
		{FeatureTuple: FeatureTuple{Identifier: "d"}, Score: 0.5},
	}

	// Total = 10.0. 80% = 8.0. a(5) + b(3) = 8.0 → keep 2
	graphCfg := LevelConfig{PruneThreshold: 0.80, WeightFloor: 0.0}
	toolCfg := LevelConfig{}

	filtered := applySchemaFilter(scored, graphCfg, toolCfg)
	if len(filtered) != 2 {
		t.Errorf("expected 2 items (80%% prune), got %d", len(filtered))
	}
}

// ---- JSON serialization test ----

func TestRequirementsDoc_JSONRoundTrip(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:          "test",
			SchemaVersion: "1.0",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "coord1",
				DisplayName: "test_coord",
				Mass:        1.5,
				Damping:     2.3,
				Tools: []ToolSpec{
					{Name: "cmd1", ToolType: ToolCLI, Tier: 0, Score: 0.9},
				},
				Items: []RequirementItem{
					{
						ID:        "coord1-0",
						Title:     "Build system",
						Tier:      0,
						AssetType: "cli_command",
						Score:     0.9,
						Provenance: ProvenanceChain{
							Level:     LevelRequirement,
							TripleRef: &TripleRef{Service: "svc", Action: "build", Object: "artifact", Weight: 0.8},
							CoordinateRef: &CoordinateRef{Name: "coord1", LatentIndex: 0, Mass: 1.5, Damping: 2.3},
							ToolRef: &ToolRef{ToolName: "cmd1", ToolType: ToolCLI},
						},
					},
				},
			},
		},
		Provenance: ProvenanceSummary{
			TripleCount:      10,
			CoordinateCount:  1,
			RequirementCount: 1,
		},
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var decoded RequirementsDoc
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if decoded.Metadata.Name != "test" {
		t.Errorf("round-trip name mismatch: %q", decoded.Metadata.Name)
	}
	if len(decoded.Coordinates) != 1 {
		t.Errorf("round-trip coords: expected 1, got %d", len(decoded.Coordinates))
	}
	if decoded.Provenance.TripleCount != 10 {
		t.Errorf("round-trip triple count: expected 10, got %d", decoded.Provenance.TripleCount)
	}
}

// ---- estimateSignalFidelity test ----

func TestEstimateSignalFidelity(t *testing.T) {
	// Zero triples → 0 fidelity
	if f := estimateSignalFidelity(0, 0, 0, 0, 0); f != 0.0 {
		t.Errorf("zero triples should give 0 fidelity, got %v", f)
	}

	// Reasonable values
	f := estimateSignalFidelity(100, 50, 5, 80, 60)
	if f <= 0 || f > 1.0 {
		t.Errorf("fidelity out of range: %v", f)
	}
}

func TestRequirementItem_AcceptanceCriteria(t *testing.T) {
	// Build a minimal result with use case metadata
	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord_0", Mass: 1.0, Damping: 2.0},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{
				CoordinateSpec: CoordinateSpec{Name: "coord_0", Mass: 1.0, Damping: 2.0},
				LatentIndex:    0,
				ServiceWeights: []float64{1.0},
				ActionLoadings: []float64{0.5},
			},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"coord_0": {
				CoordinateName: "coord_0",
				DisplayName:    "test_coord",
				Scored: []ScoredFeature{
					{
						FeatureTuple: FeatureTuple{
							Service:    "svc",
							AssetType:  AssetUseCase,
							Identifier: "Security Gate",
							Detail:     "Build a security gate",
							Verb:       "build",
						},
						Score: 1.0,
					},
				},
				ByType: map[AssetType][]ScoredFeature{},
			},
		},
		UseCaseMetadata: map[string]*UseCaseMeta{
			"svc|build|security_gate": {
				Service:  "svc",
				Title:    "Security Gate",
				Problem:  "Fund managers need automated security checks",
				Solution: "Build a security gate",
			},
		},
	}

	schema := DefaultAggregationSchema()
	doc := BuildRequirementsDoc(result, schema)

	// Find the use case item
	found := false
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if item.Title == "Security Gate" {
				found = true
				if item.AcceptanceCriteria != "Fund managers need automated security checks" {
					t.Errorf("AcceptanceCriteria: expected problem text, got %q", item.AcceptanceCriteria)
				}
			}
		}
	}
	if !found {
		t.Error("Security Gate item not found in requirements doc")
	}

	// Verify JSON serialization includes acceptance_criteria
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	jsonStr := string(data)
	if !stringContains(jsonStr, "acceptance_criteria") {
		t.Error("acceptance_criteria not in JSON output")
	}
}

func stringContains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// ---- deriveIOFromTensor tests ----

func TestDeriveIOFromTensor_PopulatesIO(t *testing.T) {
	// Build a tensor where service "svc" performs both acquire and persist actions
	tensor := &Tensor3{
		Data:     make([]float64, 1*3*2), // 1 service × 3 actions × 2 objects
		DimS:     1,
		DimA:     3,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "transform", "store"},
		Objects:  []string{"raw_data", "report"},
	}
	// svc fetches raw_data → input
	tensor.Data[0*3*2+0*2+0] = 1.0 // T[svc, fetch, raw_data]
	// svc stores report → output
	tensor.Data[0*3*2+2*2+1] = 1.0 // T[svc, store, report]
	// svc transforms raw_data → both
	tensor.Data[0*3*2+1*2+0] = 0.8 // T[svc, transform, raw_data]

	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service: "svc",
			Verb:    "transform",
		},
	}

	inputs, outputs := deriveIOFromTensor(sf, nil, tensor)

	if len(inputs) == 0 {
		t.Error("expected inputs to be populated (fetch/transform act on raw_data)")
	}
	if len(outputs) == 0 {
		t.Error("expected outputs to be populated (store acts on report)")
	}

	// raw_data should be an input (fetch is an input verb)
	hasRawData := false
	for _, p := range inputs {
		if p.Name == "raw_data" {
			hasRawData = true
		}
	}
	if !hasRawData {
		t.Error("expected raw_data in inputs")
	}

	// report should be an output (store is an output verb)
	hasReport := false
	for _, p := range outputs {
		if p.Name == "report" {
			hasReport = true
		}
	}
	if !hasReport {
		t.Error("expected report in outputs")
	}
}

func TestDeriveIOFromTensor_FallbackOnly(t *testing.T) {
	// FeatureToToolSpec for a composite feature returns empty I/O.
	// With tensor, FeatureToToolSpecWithTensor should derive I/O as fallback.
	tensor := &Tensor3{
		Data:     make([]float64, 1*2*1),
		DimS:     1,
		DimA:     2,
		DimO:     1,
		Services: []string{"risk"},
		Actions:  []string{"detect", "persist"},
		Objects:  []string{"anomaly_report"},
	}
	tensor.Data[0*2*1+0*1+0] = 1.0 // T[risk, detect, anomaly_report]
	tensor.Data[0*2*1+1*1+0] = 1.0 // T[risk, persist, anomaly_report]

	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    "risk",
			AssetType:  AssetFeature,
			Identifier: "Anomaly Detection",
			Detail:     "Detect anomalies in risk data",
			Verb:       "detect",
		},
		Score: 0.8,
	}

	// Without tensor: composite feature has no I/O
	tsBasic := FeatureToToolSpec(sf, nil)
	if len(tsBasic.Inputs) > 0 || len(tsBasic.Outputs) > 0 {
		t.Skip("base FeatureToToolSpec already populates I/O for this feature type")
	}

	// With tensor: should derive I/O
	tsWithTensor := FeatureToToolSpecWithTensor(sf, nil, nil, tensor)
	if len(tsWithTensor.Inputs) == 0 && len(tsWithTensor.Outputs) == 0 {
		t.Error("expected tensor fallback to populate at least inputs or outputs")
	}
}

// ---- Tier 2 Feature Decomposition tests ----

func TestRequirementItem_HasInputsOutputs(t *testing.T) {
	// Build a result with a feature that has tensor data — should get I/O threaded through
	tensor := &Tensor3{
		Data:     make([]float64, 1*2*2),
		DimS:     1,
		DimA:     2,
		DimO:     2,
		Services: []string{"analytics"},
		Actions:  []string{"detect", "store"},
		Objects:  []string{"anomaly_report", "raw_data"},
	}
	tensor.Data[0*2*2+0*2+0] = 1.0 // T[analytics, detect, anomaly_report]
	tensor.Data[0*2*2+1*2+1] = 1.0 // T[analytics, store, raw_data]

	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "io_test"},
		Tensor:      tensor,
		Coordinates: []CoordinateSpec{
			{Name: "coord_0", Mass: 1.0, Damping: 2.0},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{
				CoordinateSpec: CoordinateSpec{Name: "coord_0", Mass: 1.0, Damping: 2.0},
				LatentIndex:    0,
				ServiceWeights: []float64{1.0},
				ActionLoadings: []float64{0.5, 0.5},
			},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"coord_0": {
				CoordinateName: "coord_0",
				DisplayName:    "analytics_coord",
				Scored: []ScoredFeature{
					{
						FeatureTuple: FeatureTuple{
							Service:    "analytics",
							AssetType:  AssetFeature,
							Identifier: "Anomaly Detection",
							Detail:     "Detect anomalies in analytics data",
							Verb:       "detect",
						},
						Score: 0.8,
					},
				},
				ByType: map[AssetType][]ScoredFeature{},
			},
		},
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	// Find the feature item
	found := false
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if item.AssetType == string(AssetFeature) {
				found = true
				if len(item.Inputs) == 0 && len(item.Outputs) == 0 {
					t.Error("Tier 2 feature item should have Inputs or Outputs from tensor derivation")
				}
				// Verify no overlap: an object should not appear in both inputs AND outputs
				outNames := make(map[string]bool)
				for _, o := range item.Outputs {
					outNames[o.Name] = true
				}
				for _, in := range item.Inputs {
					if outNames[in.Name] {
						t.Errorf("input %q also appears in outputs — exclusive assignment failed", in.Name)
					}
				}
			}
		}
	}
	if !found {
		t.Error("feature item not found in requirements doc")
	}
}

func TestDeriveInvocationHint(t *testing.T) {
	tensor := &Tensor3{
		Data:     make([]float64, 1*3*1),
		DimS:     1,
		DimA:     3,
		DimO:     1,
		Services: []string{"monitoring"},
		Actions:  []string{"monitor", "check", "store"},
		Objects:  []string{"metrics"},
	}
	// "monitor" is the dominant verb
	tensor.Data[0*3*1+0*1+0] = 5.0 // T[monitoring, monitor, metrics]
	tensor.Data[0*3*1+1*1+0] = 1.0 // T[monitoring, check, metrics]
	tensor.Data[0*3*1+2*1+0] = 0.5 // T[monitoring, store, metrics]

	sf := &ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:   "monitoring",
			AssetType: AssetFeature,
			Verb:      "monitor",
		},
	}

	hint := deriveInvocationHint(sf, nil, tensor)
	if hint == "" {
		t.Error("expected invocation hint for 'monitor' verb, got empty")
	}
	if hint != "polling loop / event listener" {
		t.Errorf("expected 'polling loop / event listener', got %q", hint)
	}

	// Also test that FeatureToToolSpecWithTensor populates Invocation
	ts := FeatureToToolSpecWithTensor(sf, nil, nil, tensor)
	if ts.Invocation == "" {
		t.Error("FeatureToToolSpecWithTensor should populate Invocation for features")
	}
}

func TestDeriveFeatureAcceptance(t *testing.T) {
	scored := []ScoredFeature{
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "cli1", Detail: "cli", Verb: "run"}, Score: 0.9},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "feat1", Detail: "feat", Verb: "build"}, Score: 0.7},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetUseCase, Identifier: "UC1", Detail: "Use case", Verb: "run"}, Score: 0.5},
	}

	cf := &CoordinateFeatures{
		CoordinateName: "coord1",
		DisplayName:    "test_coord",
		Scored:         scored,
		ByType:         map[AssetType][]ScoredFeature{},
	}
	fg := BuildFeatureGraph(cf)

	ucMeta := map[string]*UseCaseMeta{
		"svc|run|uc1": {
			Service: "svc",
			Title:   "UC1",
			Problem: "Users need automated builds",
		},
	}

	// feat1 is Tier 2, UC1 is Tier 3 — validates edges go from UC1 → feat1
	feat := &scored[1]
	ac := deriveFeatureAcceptance(feat, fg, ucMeta)

	if ac == "" {
		t.Error("expected acceptance criteria from dependent use case")
	}
	if !strings.Contains(ac, "Enables:") {
		t.Errorf("expected 'Enables:' prefix, got %q", ac)
	}
}

func TestWriteItemInputsOutputs_RendersFeatures(t *testing.T) {
	item := RequirementItem{
		AssetType:  string(AssetFeature),
		Category:   "Security",
		Invocation: "analysis pipeline",
		Inputs: []ToolParam{
			{Name: "raw_data", Type: "object", Required: true},
		},
		Outputs: []ToolParam{
			{Name: "anomaly_report", Type: "object"},
		},
	}

	var b strings.Builder
	writeItemInputsOutputs(&b, item)
	result := b.String()

	if !strings.Contains(result, "Category: Security") {
		t.Error("expected Category in output")
	}
	if !strings.Contains(result, "Invocation: `analysis pipeline`") {
		t.Error("expected Invocation in output")
	}
	if !strings.Contains(result, "Inputs:") {
		t.Error("expected Inputs in output")
	}
	if !strings.Contains(result, "`raw_data`") {
		t.Error("expected raw_data param in output")
	}
	if !strings.Contains(result, "Outputs:") {
		t.Error("expected Outputs in output")
	}
	if !strings.Contains(result, "`anomaly_report`") {
		t.Error("expected anomaly_report param in output")
	}
}

func TestServiceMetadata_PopulatesCategory(t *testing.T) {
	services := []MissionService{
		{
			Key: "auth",
			Tech: MissionLens{
				Eyebrow: "Security",
				Problem: "Authentication is fragmented",
			},
		},
		{
			Key: "data",
			Tech: MissionLens{
				Eyebrow: "Analytics",
				Problem: "Data pipelines are slow",
			},
		},
	}

	meta := buildServiceMetadata(services, "tech")

	if meta["auth"].Eyebrow != "Security" {
		t.Errorf("expected auth Eyebrow 'Security', got %q", meta["auth"].Eyebrow)
	}
	if meta["data"].Problem != "Data pipelines are slow" {
		t.Errorf("expected data Problem, got %q", meta["data"].Problem)
	}

	// Now test it flows through to RequirementItem.Category in BuildRequirementsDoc
	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "meta_test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord_0", Mass: 1.0, Damping: 2.0},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{CoordinateSpec: CoordinateSpec{Name: "coord_0", Mass: 1.0, Damping: 2.0}, LatentIndex: 0},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"coord_0": {
				CoordinateName: "coord_0",
				DisplayName:    "auth_coord",
				Scored: []ScoredFeature{
					{
						FeatureTuple: FeatureTuple{
							Service:    "auth",
							AssetType:  AssetFeature,
							Identifier: "Token Validation",
							Detail:     "Validate auth tokens",
							Verb:       "validate",
						},
						Score: 0.8,
					},
				},
				ByType: map[AssetType][]ScoredFeature{},
			},
		},
		ServiceMetadata: meta,
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	foundCategory := false
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if item.Category == "Security" {
				foundCategory = true
			}
		}
	}
	if !foundCategory {
		t.Error("expected item.Category to be populated from ServiceMetadata")
	}
}

func TestBuildRequirementsDoc_Tier3Enrichment(t *testing.T) {
	scored := []ScoredFeature{
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "cmd1", Detail: "cmd1", Verb: "run"}, Score: 0.9},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "feat1", Detail: "feat1", Verb: "build"}, Score: 0.7},
		{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetUseCase, Identifier: "Full Pipeline", Detail: "Run full pipeline", Verb: "run"}, Score: 0.5},
	}

	cf := &CoordinateFeatures{
		CoordinateName: "coord1",
		DisplayName:    "test_coord",
		Scored:         scored,
		ByType:         map[AssetType][]ScoredFeature{},
	}
	fg := BuildFeatureGraph(cf)

	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "tier3_test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord1", Mass: 2.5, Damping: 1.8},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{CoordinateSpec: CoordinateSpec{Name: "coord1"}, LatentIndex: 0},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{"coord1": cf},
		FeatureGraphs:      map[string]*FeatureGraph{"coord1": fg},
		UseCaseMetadata: map[string]*UseCaseMeta{
			"svc|run|full_pipeline": {
				Service:  "svc",
				Title:    "Full Pipeline",
				Problem:  "Need end-to-end automation",
				Solution: "Build a multi-stage pipeline with CI/CD",
			},
		},
		Couplings: []CouplingSpec{
			{
				Type:          "spring",
				Coordinates:   []string{"coord1", "coord2"},
				Strength:      3.5,
				SharedObjects: []string{"config_schema", "auth_token"},
			},
		},
		Trajectory: &TrajectoryResult{
			Converged: true,
			Phases: []TrajPhase{
				{Phase: 1, Forces: map[string]float64{"coord1": 5.2}},
				{Phase: 2, Forces: map[string]float64{"coord1": 8.7}},
				{Phase: 3, Forces: map[string]float64{"coord1": 3.1}},
			},
		},
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	// Find the use case item
	var ucItem *RequirementItem
	for _, cr := range doc.Coordinates {
		for i, item := range cr.Items {
			if item.Title == "Full Pipeline" {
				ucItem = &cr.Items[i]
				break
			}
		}
	}
	if ucItem == nil {
		t.Fatal("use case item 'Full Pipeline' not found")
	}

	// Solution
	if ucItem.Solution != "Build a multi-stage pipeline with CI/CD" {
		t.Errorf("Solution: expected pipeline text, got %q", ucItem.Solution)
	}

	// MVPComposition — should have counts from the graph path (cli_command → tier 0, feature → tier 2)
	if ucItem.MVPComposition == nil {
		t.Error("MVPComposition should be populated")
	} else {
		total := 0
		for _, count := range ucItem.MVPComposition {
			total += count
		}
		if total == 0 {
			t.Error("MVPComposition total count should be > 0")
		}
	}

	// IntegrationObjects — from coupling shared objects
	if len(ucItem.IntegrationObjects) != 2 {
		t.Errorf("IntegrationObjects: expected 2, got %d", len(ucItem.IntegrationObjects))
	} else {
		// Should be sorted alphabetically
		if ucItem.IntegrationObjects[0] != "auth_token" || ucItem.IntegrationObjects[1] != "config_schema" {
			t.Errorf("IntegrationObjects: expected [auth_token, config_schema], got %v", ucItem.IntegrationObjects)
		}
	}

	// EffortSignal
	if ucItem.EffortSignal == nil {
		t.Fatal("EffortSignal should be populated")
	}
	if ucItem.EffortSignal.Mass != 2.5 {
		t.Errorf("EffortSignal.Mass: expected 2.5, got %.2f", ucItem.EffortSignal.Mass)
	}
	if ucItem.EffortSignal.Force != 8.7 {
		t.Errorf("EffortSignal.Force: expected 8.7 (peak), got %.1f", ucItem.EffortSignal.Force)
	}
}

func TestBuildRequirementsDoc_Tier3EmptyOptionals(t *testing.T) {
	result := &PlanResult{
		ProblemSpec: map[string]any{"name": "empty_test"},
		Coordinates: []CoordinateSpec{
			{Name: "coord1", Mass: 1.0, Damping: 1.0},
		},
		DiscoveredCoordinates: []DiscoveredCoordinate{
			{CoordinateSpec: CoordinateSpec{Name: "coord1"}, LatentIndex: 0},
		},
		CoordinateFeatures: map[string]*CoordinateFeatures{
			"coord1": {
				CoordinateName: "coord1",
				Scored: []ScoredFeature{
					{FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetUseCase, Identifier: "UC1", Detail: "Use case", Verb: "run"}, Score: 0.5},
				},
				ByType: map[AssetType][]ScoredFeature{},
			},
		},
		// No UseCaseMetadata, no Couplings, no Trajectory
	}

	doc := BuildRequirementsDoc(result, DefaultAggregationSchema())

	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if item.AssetType == string(AssetUseCase) {
				if item.Solution != "" {
					t.Error("Solution should be empty when no metadata")
				}
				if item.MVPComposition != nil {
					t.Error("MVPComposition should be nil when no graph")
				}
				if len(item.IntegrationObjects) != 0 {
					t.Error("IntegrationObjects should be empty when no couplings")
				}
				if item.EffortSignal == nil {
					t.Error("EffortSignal should still be populated (mass from coord)")
				} else if item.EffortSignal.Force != 0 {
					t.Error("EffortSignal.Force should be 0 when no trajectory")
				}
			}
		}
	}
}
