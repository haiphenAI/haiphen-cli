package planner

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFormatRequirementsMarkdown_Nil(t *testing.T) {
	result := FormatRequirementsMarkdown(nil)
	if result != "" {
		t.Errorf("nil doc should return empty string, got %d chars", len(result))
	}
}

func TestFormatRequirementsMarkdown_Empty(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:          "test-project",
			GeneratedAt:   "2026-02-22T00:00:00Z",
			SchemaVersion: "1.0",
		},
	}

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "# Requirements: test-project") {
		t.Error("missing header")
	}
	if !strings.Contains(result, "Schema: default v1.0") {
		t.Error("missing schema info")
	}
	if !strings.Contains(result, "## Pipeline Summary") {
		t.Error("missing pipeline summary")
	}
	if !strings.Contains(result, "## Provenance Audit") {
		t.Error("missing provenance audit")
	}
}

func TestFormatRequirementsMarkdown_WithItems(t *testing.T) {
	doc := buildTestDoc()

	result := FormatRequirementsMarkdown(doc)

	// Should have tier grouping
	if !strings.Contains(result, "#### Tier 0") {
		t.Error("missing tier 0 section")
	}
	if !strings.Contains(result, "#### Tier 1") {
		t.Error("missing tier 1 section")
	}
	// Should have checkbox items
	if !strings.Contains(result, "- [ ] **test-cli**") {
		t.Error("missing CLI item checkbox")
	}
	if !strings.Contains(result, "- [ ] **POST /v1/test**") {
		t.Error("missing API item checkbox")
	}
}

func TestFormatRequirementsMarkdown_ToolTable(t *testing.T) {
	doc := buildTestDoc()

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "### Tool Specifications") {
		t.Error("missing tool specifications section")
	}
	if !strings.Contains(result, "| Tool | Type | Tier | Score | Depends On |") {
		t.Error("missing tool table header")
	}
	if !strings.Contains(result, "| `test-cli` |") {
		t.Error("missing tool row for test-cli")
	}
}

func TestFormatRequirementsMarkdown_Provenance(t *testing.T) {
	doc := buildTestDoc()

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "Provenance:") {
		t.Error("missing inline provenance")
	}
	// Should contain triple ref info
	if !strings.Contains(result, "svc/act/obj") {
		t.Error("missing triple ref in provenance")
	}
}

func TestFormatRequirementsMarkdown_MVPPath(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "mvp-test",
			GeneratedAt: "2026-02-22T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "deliver",
				DisplayName: "deliver",
				Mass:        1.0,
				Damping:     1.0,
				Items: []RequirementItem{
					{
						ID:        "deliver-0",
						Title:     "Market Data Feed Validation",
						AssetType: string(AssetUseCase),
						Tier:      3,
						Score:     1.11,
						MVPPath:   []string{"haiphen network capture", "POST /v1/network/analyze", "Multi-venue monitoring"},
					},
				},
			},
		},
	}

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "MVP build path:") {
		t.Error("missing MVP build path header")
	}
	if !strings.Contains(result, "1. `haiphen network capture`") {
		t.Error("missing first MVP step")
	}
	if !strings.Contains(result, "3. `Multi-venue monitoring`") {
		t.Error("missing third MVP step")
	}
}

func TestFormatRequirementsMarkdown_Dependencies(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "dep-test",
			GeneratedAt: "2026-02-22T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "acquire",
				Mass: 1.0,
				Items: []RequirementItem{
					{
						ID:        "acquire-0",
						Title:     "POST /v1/data/ingest",
						AssetType: string(AssetAPIEndpoint),
						Tier:      1,
						Score:     0.8,
						DependsOn: []string{"haiphen data pull", "setup-db"},
					},
				},
			},
		},
	}

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "Depends on: haiphen data pull, setup-db") {
		t.Error("missing depends on line")
	}
}

func TestFormatRequirementsMarkdown_Phases(t *testing.T) {
	doc := buildTestDoc()
	doc.Phases = []PhaseRequirement{
		{
			Phase:     1,
			TimeRange: [2]float64{0.0, 0.4},
			Coordinates: []PhaseCoordinate{
				{Name: "deliver", Start: 0.0, End: 0.4, Delta: 0.4, Force: 11.4, ItemCount: 27},
			},
		},
		{
			Phase:     2,
			TimeRange: [2]float64{0.4, 0.8},
			Coordinates: []PhaseCoordinate{
				{Name: "deliver", Start: 0.4, End: 0.63, Delta: 0.23, Force: 6.3, ItemCount: 15},
			},
		},
	}

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "## Development Phases") {
		t.Error("missing phases section")
	}
	if !strings.Contains(result, "### Phase 1") {
		t.Error("missing phase 1")
	}
	if !strings.Contains(result, "### Phase 2") {
		t.Error("missing phase 2")
	}
	if !strings.Contains(result, "| deliver | 0% | 40% | +40% | 11.4 | 27 |") {
		t.Error("missing phase 1 coordinate row")
	}
}

func TestFormatRequirementsMarkdown_NoPhases(t *testing.T) {
	doc := buildTestDoc()
	// No phases set

	result := FormatRequirementsMarkdown(doc)

	if strings.Contains(result, "## Development Phases") {
		t.Error("phases section should be absent when no phases")
	}
}

func TestFormatCoordinateMarkdown_Standalone(t *testing.T) {
	doc := buildTestDoc()

	result := FormatCoordinateMarkdown(doc, 0)

	if !strings.Contains(result, "# Workstream: deliver") {
		t.Error("missing standalone workstream header")
	}
	if !strings.Contains(result, "Part of: test-project") {
		t.Error("missing part-of reference")
	}
	if !strings.Contains(result, "## Context") {
		t.Error("missing context section")
	}
	if !strings.Contains(result, "Mass: 1.50") {
		t.Error("missing mass in context")
	}
	if !strings.Contains(result, "### Tool Specifications") {
		t.Error("missing tool specifications in standalone")
	}
	if !strings.Contains(result, "### Requirements") {
		t.Error("missing requirements in standalone")
	}
	if !strings.Contains(result, "## Provenance") {
		t.Error("missing detailed provenance section")
	}
}

func TestFormatCoordinateMarkdown_OutOfBounds(t *testing.T) {
	doc := buildTestDoc()

	// Negative index
	if result := FormatCoordinateMarkdown(doc, -1); result != "" {
		t.Error("negative index should return empty string")
	}

	// Beyond bounds
	if result := FormatCoordinateMarkdown(doc, 99); result != "" {
		t.Error("out-of-bounds index should return empty string")
	}

	// Nil doc
	if result := FormatCoordinateMarkdown(nil, 0); result != "" {
		t.Error("nil doc should return empty string")
	}
}

func TestFormatRequirementsMarkdown_JSONRoundTrip(t *testing.T) {
	doc := buildTestDoc()

	// Serialize to JSON and back
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var doc2 RequirementsDoc
	if err := json.Unmarshal(data, &doc2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// Render from round-tripped doc — should not panic
	result := FormatRequirementsMarkdown(&doc2)

	if !strings.Contains(result, "# Requirements: test-project") {
		t.Error("round-tripped doc missing header")
	}
	if !strings.Contains(result, "deliver") {
		t.Error("round-tripped doc missing coordinate name")
	}
}

// ---- Test helper ----

func buildTestDoc() *RequirementsDoc {
	return &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:             "test-project",
			GeneratedAt:      "2026-02-22T00:00:00Z",
			SchemaVersion:    "1.0",
			TensorDimensions: [3]int{8, 6, 25},
			TensorDensity:    0.021,
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "deliver",
				DisplayName: "deliver",
				Mass:        1.50,
				Damping:     1.20,
				GraphMetrics: &GraphMetrics{
					NodeCount: 20,
					EdgeCount: 15,
					MaxDepth:  3,
					Density:   0.42,
				},
				Tools: []ToolSpec{
					{
						Name:     "test-cli",
						ToolType: ToolCLI,
						Tier:     0,
						Score:    0.78,
					},
					{
						Name:      "POST /v1/test",
						ToolType:  ToolAPI,
						Tier:      1,
						Score:     0.77,
						DependsOn: []string{"test-cli"},
					},
				},
				Items: []RequirementItem{
					{
						ID:        "deliver-0",
						Title:     "test-cli",
						AssetType: string(AssetCLICommand),
						Tier:      0,
						Score:     0.78,
						Provenance: ProvenanceChain{
							Level: LevelRequirement,
							TripleRef: &TripleRef{
								Service: "svc",
								Action:  "act",
								Object:  "obj",
								Weight:  1.71,
							},
							TensorRef: &TensorRef{
								ServiceIdx: 4,
								ActionIdx:  2,
								ObjectIdx:  15,
								Value:      1.0,
							},
							CoordinateRef: &CoordinateRef{
								Name:          "deliver",
								ServiceWeight: 0.71,
							},
							GraphRef: &GraphRef{
								NodeID:   "n1",
								NodeType: "primitive",
								Tier:     0,
								Score:    0.78,
							},
							ToolRef: &ToolRef{
								ToolName: "test-cli",
								ToolType: ToolCLI,
							},
						},
					},
					{
						ID:        "deliver-1",
						Title:     "POST /v1/test",
						AssetType: string(AssetAPIEndpoint),
						Tier:      1,
						Score:     0.77,
						DependsOn: []string{"test-cli"},
						Provenance: ProvenanceChain{
							Level: LevelRequirement,
							TripleRef: &TripleRef{
								Service: "svc",
								Action:  "act",
								Object:  "obj",
								Weight:  1.50,
							},
							CoordinateRef: &CoordinateRef{
								Name:          "deliver",
								ServiceWeight: 0.71,
							},
						},
					},
				},
			},
		},
		Provenance: ProvenanceSummary{
			TripleCount:      23,
			TensorNonzeros:   25,
			CoordinateCount:  5,
			GraphNodeCount:   96,
			ToolCount:        68,
			RequirementCount: 68,
			SignalFidelity:   0.708,
		},
	}
}

func TestRequirementsMarkdown_AcceptanceCriteria(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:          "test",
			GeneratedAt:   "2026-02-22T00:00:00Z",
			SchemaVersion: "1.0",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "coord_0",
				DisplayName: "test_coord",
				Mass:        1.0,
				Damping:     2.0,
				Items: []RequirementItem{
					{
						ID:                 "coord_0-0",
						Title:              "Security Gate",
						Description:        "Build a security gate",
						Tier:               3,
						AssetType:          "use_case",
						Score:              1.0,
						AcceptanceCriteria: "Fund managers need automated security checks before deployment",
					},
				},
			},
		},
		Provenance: ProvenanceSummary{CoordinateCount: 1, RequirementCount: 1},
	}

	md := FormatRequirementsMarkdown(doc)

	if !strings.Contains(md, "**Acceptance**: Fund managers need automated security checks before deployment") {
		t.Error("acceptance criteria not rendered in markdown")
	}

	// Also test per-coordinate standalone
	coordMD := FormatCoordinateMarkdown(doc, 0)
	if !strings.Contains(coordMD, "**Acceptance**: Fund managers need automated security checks before deployment") {
		t.Error("acceptance criteria not rendered in standalone coordinate markdown")
	}
}

func TestWriteRequirementItems_Tier3Fields(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "tier3-test",
			GeneratedAt: "2026-02-26T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "detect",
				DisplayName: "detect",
				Mass:        2.0,
				Damping:     1.5,
				Items: []RequirementItem{
					{
						ID:        "detect-0",
						Title:     "Anomaly Detection Pipeline",
						AssetType: string(AssetUseCase),
						Tier:      3,
						Score:     0.85,
						Solution:  "Deploy ML-based anomaly detector with streaming ingest",
						MVPPath:   []string{"setup-db", "POST /v1/ingest", "Feature Extraction"},
						MVPComposition: map[string]int{
							"cli/deploy":  1,
							"api/webhook": 1,
							"feature":     1,
						},
						IntegrationObjects: []string{"event_stream", "model_config"},
						EffortSignal:       &EffortSignal{Mass: 2.00, Force: 7.3},
						AcceptanceCriteria: "Must detect anomalies within 500ms latency",
					},
				},
			},
		},
		Provenance: ProvenanceSummary{CoordinateCount: 1, RequirementCount: 1},
	}

	md := FormatRequirementsMarkdown(doc)

	if !strings.Contains(md, "**Solution**: Deploy ML-based anomaly detector") {
		t.Error("missing Solution in markdown")
	}
	if !strings.Contains(md, "MVP scope:") {
		t.Error("missing MVP scope in markdown")
	}
	// Sorted: "1 api/webhook, 1 cli/deploy, 1 feature"
	if !strings.Contains(md, "1 api/webhook") {
		t.Error("missing api/webhook in MVP scope")
	}
	if !strings.Contains(md, "Integration contracts: `event_stream`, `model_config`") {
		t.Error("missing integration contracts in markdown")
	}
	if !strings.Contains(md, "Effort: mass=2.00, peak force=7.3") {
		t.Error("missing effort signal in markdown")
	}
	if !strings.Contains(md, "**Acceptance**: Must detect anomalies") {
		t.Error("missing acceptance criteria in markdown")
	}

	// Also verify standalone coordinate rendering
	coordMD := FormatCoordinateMarkdown(doc, 0)
	if !strings.Contains(coordMD, "**Solution**: Deploy ML-based") {
		t.Error("missing Solution in standalone coordinate markdown")
	}
	if !strings.Contains(coordMD, "Effort: mass=2.00") {
		t.Error("missing effort in standalone coordinate markdown")
	}
}

// ---- Stage 1: Verification Criteria Tests ----

func TestDeriveVerificationCriteria_CLICommand(t *testing.T) {
	item := &RequirementItem{
		AssetType:  string(AssetCLICommand),
		Title:      "haiphen data pull",
		Invocation: "haiphen data pull --source=yahoo",
		Inputs:     []ToolParam{{Name: "source", Type: "string", Required: true}},
		Outputs:    []ToolParam{{Name: "data_feed", Type: "object"}},
	}
	ts := &ToolSpec{Invocation: "haiphen data pull --source=yahoo"}
	result := deriveVerificationCriteria(item, ts, nil)

	if result == "" {
		t.Fatal("expected non-empty verification criteria for CLI command")
	}
	if !strings.Contains(result, "Given") {
		t.Error("missing Given in verification criteria")
	}
	if !strings.Contains(result, "haiphen data pull --source=yahoo") {
		t.Error("missing invocation in verification criteria")
	}
	if !strings.Contains(result, "data_feed") {
		t.Error("missing output name in verification criteria")
	}
}

func TestDeriveVerificationCriteria_UseCase(t *testing.T) {
	item := &RequirementItem{
		AssetType:          string(AssetUseCase),
		Title:              "Market Data Validation",
		AcceptanceCriteria: "Real-time data feeds are validated",
		Solution:           "ML-based anomaly detector",
		IntegrationObjects: []string{"event_stream", "model_config"},
	}
	result := deriveVerificationCriteria(item, nil, nil)

	if result == "" {
		t.Fatal("expected non-empty verification criteria for use case with integration objects")
	}
	if !strings.Contains(result, "event_stream") {
		t.Error("missing integration object in verification criteria")
	}
	if !strings.Contains(result, "model_config") {
		t.Error("missing second integration object in verification criteria")
	}
	if !strings.Contains(result, "ML-based anomaly detector") {
		t.Error("missing solution in verification criteria")
	}
}

func TestDeriveVerificationCriteria_Empty(t *testing.T) {
	// Item with no data should return empty
	item := &RequirementItem{
		AssetType: string(AssetUseCase),
		Title:     "Bare item",
	}
	result := deriveVerificationCriteria(item, nil, nil)
	if result != "" {
		t.Errorf("expected empty verification criteria for bare item, got %q", result)
	}

	// Feature with no inputs or acceptance criteria
	item2 := &RequirementItem{
		AssetType: string(AssetFeature),
		Title:     "Generic feature",
	}
	result2 := deriveVerificationCriteria(item2, nil, nil)
	if result2 != "" {
		t.Errorf("expected empty verification criteria for bare feature, got %q", result2)
	}
}

func TestRequirementsMarkdown_VerificationCriteria(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "verify-test",
			GeneratedAt: "2026-02-27T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "acquire",
				Mass: 1.0,
				Items: []RequirementItem{
					{
						ID:                   "acquire-0",
						Title:                "haiphen data pull",
						AssetType:            string(AssetCLICommand),
						Tier:                 0,
						Score:                0.8,
						VerificationCriteria: "Given source, when `haiphen data pull` executed, then data_feed produced, exit 0",
					},
				},
			},
		},
		Provenance: ProvenanceSummary{CoordinateCount: 1, RequirementCount: 1},
	}

	md := FormatRequirementsMarkdown(doc)
	if !strings.Contains(md, "**Verify**: Given source") {
		t.Error("verification criteria not rendered in markdown")
	}
}

func TestRequirementsMarkdown_NoVerification(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "no-verify-test",
			GeneratedAt: "2026-02-27T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "detect",
				Mass: 1.0,
				Items: []RequirementItem{
					{
						ID:        "detect-0",
						Title:     "Generic item",
						AssetType: string(AssetFeature),
						Tier:      2,
						Score:     0.5,
						// No VerificationCriteria set
					},
				},
			},
		},
		Provenance: ProvenanceSummary{CoordinateCount: 1, RequirementCount: 1},
	}

	md := FormatRequirementsMarkdown(doc)
	if strings.Contains(md, "**Verify**:") {
		t.Error("should not render **Verify**: line when no verification criteria")
	}
}

// ---- Stage 2: Delegation Brief Tests ----

func TestFormatDelegationBrief_Structure(t *testing.T) {
	doc := buildTestDoc()
	doc.Couplings = []CouplingSpec{
		{
			Type:          "synergy",
			Coordinates:   []string{"deliver", "acquire"},
			Strength:      7.5,
			SharedObjects: []string{"data_feed", "config"},
		},
	}

	result := FormatDelegationBrief(doc, 0, doc.Couplings)

	if !strings.Contains(result, "# Delegation Brief: deliver") {
		t.Error("missing delegation brief header")
	}
	if !strings.Contains(result, "## Context") {
		t.Error("missing Context section")
	}
	if !strings.Contains(result, "## Scope") {
		t.Error("missing Scope section")
	}
	if !strings.Contains(result, "## Interface Contracts") {
		t.Error("missing Interface Contracts section")
	}
	if !strings.Contains(result, "## Done Criteria") {
		t.Error("missing Done Criteria section")
	}
}

func TestFormatDelegationBrief_SharedObjects(t *testing.T) {
	doc := buildTestDoc()
	couplings := []CouplingSpec{
		{
			Coordinates:   []string{"deliver", "acquire"},
			Strength:      5.0,
			SharedObjects: []string{"event_stream", "model_config"},
		},
	}

	result := FormatDelegationBrief(doc, 0, couplings)

	if !strings.Contains(result, "event_stream") {
		t.Error("missing shared object 'event_stream' in contracts")
	}
	if !strings.Contains(result, "model_config") {
		t.Error("missing shared object 'model_config' in contracts")
	}
	if !strings.Contains(result, "Shared with acquire") {
		t.Error("missing other coordinate name in contracts")
	}
}

func TestFormatDelegationBrief_NoCouplings(t *testing.T) {
	doc := buildTestDoc()

	result := FormatDelegationBrief(doc, 0, nil)

	// Should still have Context, Scope, Done Criteria — just no Interface Contracts
	if !strings.Contains(result, "## Context") {
		t.Error("missing Context section without couplings")
	}
	if !strings.Contains(result, "## Scope") {
		t.Error("missing Scope section without couplings")
	}
	if !strings.Contains(result, "## Done Criteria") {
		t.Error("missing Done Criteria section without couplings")
	}
	if strings.Contains(result, "## Interface Contracts") {
		t.Error("should not have Interface Contracts with no couplings")
	}
}

func TestFormatDelegationBrief_VerificationInDoneCriteria(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "delegation-verify-test",
			GeneratedAt: "2026-02-27T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name:        "detect",
				DisplayName: "detect",
				Mass:        2.0,
				Damping:     1.5,
				Items: []RequirementItem{
					{
						ID:                   "detect-0",
						Title:                "haiphen detect scan",
						AssetType:            string(AssetCLICommand),
						Tier:                 0,
						Score:                0.9,
						VerificationCriteria: "Given valid env, when `haiphen detect scan` executed, then scan_report produced, exit 0",
					},
					{
						ID:        "detect-1",
						Title:     "POST /v1/detect",
						AssetType: string(AssetAPIEndpoint),
						Tier:      1,
						Score:     0.7,
						// No verification criteria
					},
				},
			},
		},
		Provenance: ProvenanceSummary{CoordinateCount: 1, RequirementCount: 2},
	}

	result := FormatDelegationBrief(doc, 0, nil)

	// Done Criteria should include the CLI command's verification criteria
	if !strings.Contains(result, "- [ ] Given valid env") {
		t.Error("verification criteria not in Done Criteria")
	}
	// But NOT the API item (which has no verification criteria)
	doneSection := result[strings.Index(result, "## Done Criteria"):]
	if strings.Contains(doneSection, "POST /v1/detect") {
		t.Error("item without verification should not appear in Done Criteria")
	}
}

func TestDelegationSchema_Lookup(t *testing.T) {
	schema := LookupSchema("delegation")
	if schema.Name != "delegation" {
		t.Errorf("expected delegation schema, got %q", schema.Name)
	}
	// Verify the pruning config
	reqCfg := schema.Levels[LevelRequirement]
	if reqCfg.MaxItems != 30 {
		t.Errorf("expected MaxItems=30, got %d", reqCfg.MaxItems)
	}
	if reqCfg.PruneThreshold != 0.60 {
		t.Errorf("expected PruneThreshold=0.60, got %f", reqCfg.PruneThreshold)
	}
}

// ---- Stage 3: Phase Enrichment Tests ----

func TestClassifyPhase_FourPhases(t *testing.T) {
	forces := map[string]float64{"detect": 5.0, "acquire": 3.0}
	doc := buildTestDoc()

	// Phase 0 of 4 → explore
	pt, g := classifyPhase(0, 4, forces, doc)
	if pt != "explore" {
		t.Errorf("phase 0/4: expected explore, got %q", pt)
	}
	if g == "" {
		t.Error("phase 0/4: expected non-empty guidance")
	}

	// Phase 1 of 4 → plan (1 <= 4/3 = 1)
	pt, g = classifyPhase(1, 4, forces, doc)
	if pt != "plan" {
		t.Errorf("phase 1/4: expected plan, got %q", pt)
	}

	// Phase 2 of 4 → implement
	pt, _ = classifyPhase(2, 4, forces, doc)
	if pt != "implement" {
		t.Errorf("phase 2/4: expected implement, got %q", pt)
	}

	// Phase 3 of 4 → verify
	pt, g = classifyPhase(3, 4, forces, doc)
	if pt != "verify" {
		t.Errorf("phase 3/4: expected verify, got %q", pt)
	}
	if g == "" {
		t.Error("phase 3/4: expected non-empty guidance")
	}
}

func TestClassifyPhase_SinglePhase(t *testing.T) {
	pt, _ := classifyPhase(0, 1, nil, nil)
	if pt != "implement" {
		t.Errorf("single phase: expected implement, got %q", pt)
	}
}

func TestClassifyPhase_TwoPhases(t *testing.T) {
	forces := map[string]float64{"detect": 5.0}

	pt0, _ := classifyPhase(0, 2, forces, nil)
	if pt0 != "explore" {
		t.Errorf("phase 0/2: expected explore, got %q", pt0)
	}

	pt1, _ := classifyPhase(1, 2, forces, nil)
	if pt1 != "verify" {
		t.Errorf("phase 1/2: expected verify, got %q", pt1)
	}
}

func TestWritePhases_CognitiveMode(t *testing.T) {
	doc := buildTestDoc()
	doc.Phases = []PhaseRequirement{
		{
			Phase:     0,
			TimeRange: [2]float64{0.0, 0.3},
			PhaseType: "explore",
			Guidance:  "Investigate detect, acquire.",
			Coordinates: []PhaseCoordinate{
				{Name: "deliver", Start: 0.0, End: 0.3, Delta: 0.3, Force: 8.0, ItemCount: 10},
			},
		},
	}

	result := FormatRequirementsMarkdown(doc)

	if !strings.Contains(result, "**Mode**: Explore") {
		t.Error("missing cognitive mode in phase rendering")
	}
	if !strings.Contains(result, "> Investigate detect, acquire.") {
		t.Error("missing guidance blockquote in phase rendering")
	}
}
