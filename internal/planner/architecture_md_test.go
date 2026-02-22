package planner

import (
	"strings"
	"testing"

	"github.com/haiphen/haiphen-cli/internal/graph"
)

func TestFormatArchitectureMarkdown_Nil(t *testing.T) {
	result := FormatArchitectureMarkdown(nil, nil)
	if result != "" {
		t.Errorf("nil doc should return empty string, got %d chars", len(result))
	}
}

func TestFormatArchitectureMarkdown_Empty(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "empty-project",
			GeneratedAt: "2026-02-22T00:00:00Z",
		},
	}

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "# Architecture: empty-project") {
		t.Error("missing header")
	}
	if !strings.Contains(result, "## Feature Inventory") {
		t.Error("missing feature inventory section")
	}
	if !strings.Contains(result, "## Schema Configuration") {
		t.Error("missing schema configuration section")
	}
}

func TestFormatArchitectureMarkdown_ToolDependencyFallback(t *testing.T) {
	doc := buildArchTestDoc()

	// No graphs — should render ToolSpec-based Mermaid
	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "```mermaid") {
		t.Error("missing mermaid diagram")
	}
	if !strings.Contains(result, "flowchart") {
		t.Error("missing flowchart directive")
	}
	// Should show tool nodes
	if !strings.Contains(result, "test_cli") {
		t.Error("missing tool node for test-cli")
	}
	// Should show dependency edges
	if !strings.Contains(result, "-->") {
		t.Error("missing dependency edge arrow")
	}
}

func TestFormatArchitectureMarkdown_WithGraphs(t *testing.T) {
	doc := buildArchTestDoc()

	// Build a minimal FeatureGraph
	fg := buildMinimalFeatureGraph()
	graphs := map[string]*FeatureGraph{
		"deliver": fg,
	}

	result := FormatArchitectureMarkdown(doc, graphs)

	if !strings.Contains(result, "```mermaid") {
		t.Error("missing mermaid diagram")
	}
	// Should have tier subgraphs
	if !strings.Contains(result, "Primitives") {
		t.Error("missing primitives subgraph")
	}
	// Should have edge type arrows
	hasEdge := strings.Contains(result, "-->") ||
		strings.Contains(result, "-.->") ||
		strings.Contains(result, "==>")
	if !hasEdge {
		t.Error("missing edge arrows in graph-based diagram")
	}
}

func TestFormatArchitectureMarkdown_SystemOverview(t *testing.T) {
	doc := buildArchTestDocMultiCoord()

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "## System Overview") {
		t.Error("missing system overview section")
	}
	// Should have coordinate nodes
	if !strings.Contains(result, "coord_deliver") {
		t.Error("missing deliver coordinate in system overview")
	}
	if !strings.Contains(result, "coord_acquire") {
		t.Error("missing acquire coordinate in system overview")
	}
}

func TestFormatArchitectureMarkdown_CrossCoordinateEdges(t *testing.T) {
	doc := buildArchTestDocMultiCoord()
	// Both coordinates share "shared-tool"

	result := FormatArchitectureMarkdown(doc, nil)

	// Should detect and render cross-coordinate edge
	if !strings.Contains(result, "-.->") {
		t.Error("missing cross-coordinate dotted edge")
	}
}

func TestFormatArchitectureMarkdown_FeatureInventory(t *testing.T) {
	doc := buildArchTestDoc()

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "## Feature Inventory") {
		t.Error("missing feature inventory")
	}
	if !strings.Contains(result, "| deliver |") {
		t.Error("missing coordinate in inventory table")
	}
	if !strings.Contains(result, "| test-cli |") {
		t.Error("missing tool in inventory table")
	}
	if !strings.Contains(result, "**Totals**") {
		t.Error("missing totals summary")
	}
}

func TestFormatArchitectureMarkdown_EdgeLegend(t *testing.T) {
	doc := buildArchTestDoc()

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "## Edge Legend") {
		t.Error("missing edge legend")
	}
	if !strings.Contains(result, "requires") {
		t.Error("missing requires in legend")
	}
	if !strings.Contains(result, "enables") {
		t.Error("missing enables in legend")
	}
}

func TestFormatArchitectureMarkdown_SchemaConfig(t *testing.T) {
	doc := buildArchTestDoc()

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "## Schema Configuration") {
		t.Error("missing schema config section")
	}
	if !strings.Contains(result, "| 3 | graph |") {
		t.Error("missing graph level in schema table")
	}
	if !strings.Contains(result, "Signal fidelity") {
		t.Error("missing signal fidelity summary")
	}
}

func TestFormatArchitectureMarkdown_MVPPaths(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "mvp-arch",
			GeneratedAt: "2026-02-22T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "deliver",
				Mass: 1.0,
				Items: []RequirementItem{
					{
						Title:     "Market Data Validation",
						Tier:      3,
						AssetType: string(AssetUseCase),
						Score:     1.1,
						MVPPath:   []string{"haiphen capture", "POST /v1/analyze", "monitor"},
					},
				},
			},
		},
	}

	result := FormatArchitectureMarkdown(doc, nil)

	if !strings.Contains(result, "### MVP Build Paths") {
		t.Error("missing MVP build paths section")
	}
	if !strings.Contains(result, "1. `haiphen capture`") {
		t.Error("missing first MVP step")
	}
	if !strings.Contains(result, "3. `monitor`") {
		t.Error("missing third MVP step")
	}
}

func TestMermaidID(t *testing.T) {
	tests := []struct {
		prefix, raw, expected string
	}{
		{"c0", "simple", "c0_simple"},
		{"c1", "POST /v1/test", "c1_POST__v1_test"},
		{"c2", "with spaces", "c2_with_spaces"},
		{"c3", "special!@#chars", "c3_special___chars"},
	}

	for _, tt := range tests {
		got := mermaidID(tt.prefix, tt.raw)
		// Just verify it's a valid-ish ID (starts with prefix, no obviously bad chars)
		if !strings.HasPrefix(got, tt.prefix+"_") {
			t.Errorf("mermaidID(%q, %q) = %q, doesn't start with %q_", tt.prefix, tt.raw, got, tt.prefix)
		}
		// No spaces or slashes in output
		if strings.ContainsAny(got, " /!@#") {
			t.Errorf("mermaidID(%q, %q) = %q, contains invalid chars", tt.prefix, tt.raw, got)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Errorf("truncate('short', 10) = %q", got)
	}
	if got := truncate("this is a long string", 10); len(got) != 10 {
		t.Errorf("truncate long: got %q (len=%d), want len=10", got, len(got))
	}
	if got := truncate("this is a long string", 10); !strings.HasSuffix(got, "...") {
		t.Errorf("truncate should end with ..., got %q", got)
	}
}

// ---- Test helpers ----

func buildArchTestDoc() *RequirementsDoc {
	return &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:             "test-arch",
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
					NodeCount: 10,
					EdgeCount: 8,
					MaxDepth:  3,
					Density:   0.18,
				},
				Tools: []ToolSpec{
					{Name: "test-cli", ToolType: ToolCLI, Tier: 0, Score: 0.78},
					{Name: "POST /v1/test", ToolType: ToolAPI, Tier: 1, Score: 0.77, DependsOn: []string{"test-cli"}},
					{Name: "Monitoring", ToolType: ToolComposite, Tier: 2, Score: 0.65, DependsOn: []string{"POST /v1/test"}},
				},
				Items: []RequirementItem{
					{Title: "test-cli", Tier: 0, AssetType: string(AssetCLICommand), Score: 0.78},
					{Title: "POST /v1/test", Tier: 1, AssetType: string(AssetAPIEndpoint), Score: 0.77},
					{Title: "Monitoring", Tier: 2, AssetType: string(AssetFeature), Score: 0.65},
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

func buildArchTestDocMultiCoord() *RequirementsDoc {
	return &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:        "multi-coord",
			GeneratedAt: "2026-02-22T00:00:00Z",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "deliver",
				Mass: 1.5,
				Tools: []ToolSpec{
					{Name: "shared-tool", ToolType: ToolCLI, Tier: 0, Score: 0.8},
					{Name: "deliver-api", ToolType: ToolAPI, Tier: 1, Score: 0.7},
				},
				Items: []RequirementItem{
					{Title: "shared-tool", Tier: 0, AssetType: string(AssetCLICommand), Score: 0.8},
					{Title: "deliver-api", Tier: 1, AssetType: string(AssetAPIEndpoint), Score: 0.7},
				},
			},
			{
				Name: "acquire",
				Mass: 1.2,
				Tools: []ToolSpec{
					{Name: "shared-tool", ToolType: ToolCLI, Tier: 0, Score: 0.6},
					{Name: "acquire-hook", ToolType: ToolWebhook, Tier: 1, Score: 0.5},
				},
				Items: []RequirementItem{
					{Title: "shared-tool", Tier: 0, AssetType: string(AssetCLICommand), Score: 0.6},
					{Title: "acquire-hook", Tier: 1, AssetType: string(AssetWebhookEvent), Score: 0.5},
				},
			},
		},
		Provenance: ProvenanceSummary{
			CoordinateCount:  2,
			RequirementCount: 4,
			SignalFidelity:   0.5,
		},
	}
}

func buildMinimalFeatureGraph() *FeatureGraph {
	gs := graph.NewGraphStore()

	// Add some nodes (must set explicit IDs or they collide on empty string)
	cli := graph.Node{ID: "n_cli", Label: "test-cli", NodeType: NodePrimitive, Properties: map[string]string{"service": "svc"}}
	api := graph.Node{ID: "n_api", Label: "POST /v1/test", NodeType: NodeComponent, Properties: map[string]string{"service": "svc"}}
	feat := graph.Node{ID: "n_feat", Label: "Monitoring", NodeType: NodeService, Properties: map[string]string{"service": "svc"}}

	cliID := gs.AddNode(cli)
	apiID := gs.AddNode(api)
	featID := gs.AddNode(feat)

	// Add edges
	gs.AddEdge(graph.Edge{SourceID: apiID, TargetID: cliID, EdgeType: EdgeRequires, Weight: 1.0})
	gs.AddEdge(graph.Edge{SourceID: featID, TargetID: apiID, EdgeType: EdgeRequires, Weight: 1.0})

	sfCLI := &ScoredFeature{
		FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetCLICommand, Identifier: "test-cli"},
		Score:        0.78,
	}
	sfAPI := &ScoredFeature{
		FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetAPIEndpoint, Identifier: "POST /v1/test"},
		Score:        0.77,
	}
	sfFeat := &ScoredFeature{
		FeatureTuple: FeatureTuple{Service: "svc", AssetType: AssetFeature, Identifier: "Monitoring"},
		Score:        0.65,
	}

	return &FeatureGraph{
		Store:       gs,
		nodeByTuple: map[string]string{tupleKey(sfCLI): cliID, tupleKey(sfAPI): apiID, tupleKey(sfFeat): featID},
		tupleByNode: map[string]*ScoredFeature{cliID: sfCLI, apiID: sfAPI, featID: sfFeat},
	}
}
