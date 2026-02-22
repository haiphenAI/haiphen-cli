package planner

import (
	"math"
	"testing"

	"github.com/haiphen/haiphen-cli/internal/graph"
)

// helpers to build test fixtures

func makeScored(svc string, at AssetType, id, verb string, score float64) ScoredFeature {
	return ScoredFeature{
		FeatureTuple: FeatureTuple{
			Service:    svc,
			AssetType:  at,
			Identifier: id,
			Detail:     id,
			Verb:       verb,
		},
		Score:         score,
		ServiceWeight: score * 0.7,
		ActionBonus:   score * 0.3,
	}
}

func makeCoordFeatures(scored ...ScoredFeature) *CoordinateFeatures {
	cf := &CoordinateFeatures{
		CoordinateName: "test_coord",
		DisplayName:    "test_coord",
		Scored:         scored,
		ByType:         make(map[AssetType][]ScoredFeature),
	}
	for _, sf := range scored {
		cf.ByType[sf.AssetType] = append(cf.ByType[sf.AssetType], sf)
	}
	return cf
}

// ---- Tests ----

func TestBuildFeatureGraph_BasicConstruction(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.9),
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.8),
		makeScored("svcA", AssetFeature, "feat1", "build", 0.7),
		makeScored("svcA", AssetUseCase, "uc1", "deliver", 0.6),
	)

	fg := BuildFeatureGraph(cf)

	if fg.Store.NodeCount() != 4 {
		t.Fatalf("expected 4 nodes, got %d", fg.Store.NodeCount())
	}

	// Check node types
	primitives := fg.Store.GetNodesByType(NodePrimitive)
	components := fg.Store.GetNodesByType(NodeComponent)
	services := fg.Store.GetNodesByType(NodeService)
	products := fg.Store.GetNodesByType(NodeProduct)

	if len(primitives) != 1 {
		t.Errorf("expected 1 primitive, got %d", len(primitives))
	}
	if len(components) != 1 {
		t.Errorf("expected 1 component, got %d", len(components))
	}
	if len(services) != 1 {
		t.Errorf("expected 1 service, got %d", len(services))
	}
	if len(products) != 1 {
		t.Errorf("expected 1 product, got %d", len(products))
	}

	// Check tuple index
	if _, ok := fg.nodeByTuple["cli_command|cli1"]; !ok {
		t.Error("missing nodeByTuple entry for cli_command|cli1")
	}
}

func TestBuildFeatureGraph_EmptyInput(t *testing.T) {
	fg := BuildFeatureGraph(nil)
	if fg.Store.NodeCount() != 0 {
		t.Fatalf("expected 0 nodes for nil input, got %d", fg.Store.NodeCount())
	}

	fg2 := BuildFeatureGraph(&CoordinateFeatures{})
	if fg2.Store.NodeCount() != 0 {
		t.Fatalf("expected 0 nodes for empty input, got %d", fg2.Store.NodeCount())
	}
}

func TestInferEdges_Requires(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.9),
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.8),
	)

	fg := BuildFeatureGraph(cf)

	// api (tier 1) should require cli (tier 0)
	edges := fg.Store.EdgesFrom(fg.nodeByTuple["api_endpoint|api1"])
	found := false
	for _, e := range edges {
		if e.EdgeType == EdgeRequires && e.TargetID == fg.nodeByTuple["cli_command|cli1"] {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected requires edge from api_endpoint to cli_command")
	}
}

func TestInferEdges_Enables(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.5),
		makeScored("svcB", AssetAPIEndpoint, "api1", "deploy", 0.5),
	)

	fg := BuildFeatureGraph(cf)

	// Cross-service shared verb "deploy", adjacent tiers → enables
	cliID := fg.nodeByTuple["cli_command|cli1"]
	apiID := fg.nodeByTuple["api_endpoint|api1"]

	// Lower tier (cli, tier 0) enables higher (api, tier 1)
	edges := fg.Store.EdgesFrom(cliID)
	found := false
	for _, e := range edges {
		if e.EdgeType == EdgeEnables && e.TargetID == apiID {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected enables edge from cli_command (svcA) to api_endpoint (svcB) via shared verb 'deploy'")
	}
}

func TestInferEdges_Extends(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.8),
		makeScored("svcA", AssetAPIEndpoint, "api2", "post", 0.7),
	)

	fg := BuildFeatureGraph(cf)

	// Same service, same tier (1) → extends
	api1 := fg.nodeByTuple["api_endpoint|api1"]
	api2 := fg.nodeByTuple["api_endpoint|api2"]

	edges := fg.Store.EdgesFrom(api1)
	found := false
	for _, e := range edges {
		if e.EdgeType == EdgeExtends && e.TargetID == api2 {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected extends edge between tier-1 siblings in same service")
	}
}

func TestInferEdges_Validates(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetUseCase, "uc1", "deliver", 0.9),
		makeScored("svcA", AssetFeature, "feat1", "build", 0.7),
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.5),
	)

	fg := BuildFeatureGraph(cf)

	ucID := fg.nodeByTuple["use_case|uc1"]
	edges := fg.Store.EdgesFrom(ucID)

	validateCount := 0
	for _, e := range edges {
		if e.EdgeType == EdgeValidates {
			validateCount++
		}
	}

	// uc1 should validate feat1 and cli1 (2 lower-tier nodes)
	if validateCount != 2 {
		t.Errorf("expected 2 validates edges from use_case, got %d", validateCount)
	}
}

func TestInferEdges_RequiresCap(t *testing.T) {
	// Create 5 primitives + 1 component in same service
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "a", 0.9),
		makeScored("svcA", AssetCLICommand, "cli2", "b", 0.8),
		makeScored("svcA", AssetCLICommand, "cli3", "c", 0.7),
		makeScored("svcA", AssetCLICommand, "cli4", "d", 0.6),
		makeScored("svcA", AssetCLICommand, "cli5", "e", 0.5),
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.4),
	)

	fg := BuildFeatureGraph(cf)

	apiID := fg.nodeByTuple["api_endpoint|api1"]
	edges := fg.Store.EdgesFrom(apiID)

	requiresCount := 0
	for _, e := range edges {
		if e.EdgeType == EdgeRequires {
			requiresCount++
		}
	}

	// Should only connect to top-3 scored primitives, not all 5
	if requiresCount != 3 {
		t.Errorf("expected 3 requires edges (capped), got %d", requiresCount)
	}
}

func TestComputeMetrics_FullTower(t *testing.T) {
	// Build a 4-tier single-service tower: primitive → component → service → product
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.9),
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.8),
		makeScored("svcA", AssetFeature, "feat1", "build", 0.7),
		makeScored("svcA", AssetUseCase, "uc1", "deliver", 0.6),
	)

	fg := BuildFeatureGraph(cf)
	m := fg.ComputeMetrics()

	if m.NodeCount != 4 {
		t.Errorf("expected 4 nodes, got %d", m.NodeCount)
	}
	if m.MaxDepth != 3 {
		t.Errorf("expected MaxDepth=3 for 4-tier tower, got %d", m.MaxDepth)
	}
	if m.PrimitiveCount != 1 {
		t.Errorf("expected 1 primitive, got %d", m.PrimitiveCount)
	}
	if m.ProductCount != 1 {
		t.Errorf("expected 1 product, got %d", m.ProductCount)
	}
	if m.EdgeCount == 0 {
		t.Error("expected edges, got 0")
	}
	if m.Density <= 0 {
		t.Error("expected positive density")
	}
}

func TestComputeMetrics_Empty(t *testing.T) {
	fg := BuildFeatureGraph(nil)
	m := fg.ComputeMetrics()

	if m.NodeCount != 0 {
		t.Errorf("expected 0 nodes, got %d", m.NodeCount)
	}
	if m.EdgeCount != 0 {
		t.Errorf("expected 0 edges, got %d", m.EdgeCount)
	}
	if m.MaxDepth != 0 {
		t.Errorf("expected 0 depth, got %d", m.MaxDepth)
	}
	if m.Density != 0 {
		t.Errorf("expected 0 density, got %f", m.Density)
	}
}

func TestModulateMassDamping(t *testing.T) {
	coord := CoordinateSpec{
		Name:    "test",
		Mass:    1.0,
		Damping: 2.0,
	}

	metrics := GraphMetrics{
		NodeCount: 10,
		MaxDepth:  3,   // normalizedDepth = 1.0
		Density:   0.5, // normalizedDensity = 0.5
	}

	ModulateMassDamping(&coord, metrics)

	// mass *= (1.0 + 0.3 * 1.0) = 1.3
	expectedMass := 1.3
	if math.Abs(coord.Mass-expectedMass) > 0.001 {
		t.Errorf("expected mass=%.4f, got %.4f", expectedMass, coord.Mass)
	}

	// damping *= (1.0 + 0.4 * 0.5) = 2.4
	expectedDamping := 2.4
	if math.Abs(coord.Damping-expectedDamping) > 0.001 {
		t.Errorf("expected damping=%.4f, got %.4f", expectedDamping, coord.Damping)
	}
}

func TestModulateMassDamping_Clamping(t *testing.T) {
	coord := CoordinateSpec{
		Name:    "test",
		Mass:    2.8,
		Damping: 4.8,
	}

	metrics := GraphMetrics{
		NodeCount: 10,
		MaxDepth:  3,
		Density:   1.0,
	}

	ModulateMassDamping(&coord, metrics)

	// mass = 2.8 * 1.3 = 3.64 → clamped to 3.0
	if coord.Mass != 3.0 {
		t.Errorf("expected mass clamped to 3.0, got %.4f", coord.Mass)
	}

	// damping = 4.8 * 1.4 = 6.72 → clamped to 5.0
	if coord.Damping != 5.0 {
		t.Errorf("expected damping clamped to 5.0, got %.4f", coord.Damping)
	}
}

func TestModulateMassDamping_NoOp(t *testing.T) {
	coord := CoordinateSpec{
		Name:    "test",
		Mass:    1.5,
		Damping: 2.5,
	}

	// Empty metrics → no-op
	ModulateMassDamping(&coord, GraphMetrics{})

	if coord.Mass != 1.5 {
		t.Errorf("expected mass unchanged, got %.4f", coord.Mass)
	}
	if coord.Damping != 2.5 {
		t.Errorf("expected damping unchanged, got %.4f", coord.Damping)
	}
}

func TestMVPPath(t *testing.T) {
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.9),
		makeScored("svcA", AssetAPIEndpoint, "api1", "fetch", 0.8),
		makeScored("svcA", AssetFeature, "feat1", "build", 0.7),
		makeScored("svcA", AssetUseCase, "uc1", "deliver", 0.6),
	)

	fg := BuildFeatureGraph(cf)
	ucID := fg.nodeByTuple["use_case|uc1"]

	path := fg.MVPPath(ucID)
	if len(path) == 0 {
		t.Fatal("expected non-empty MVP path from product node")
	}

	// First node should be a primitive (lowest tier)
	if path[0].NodeType != NodePrimitive {
		t.Errorf("expected first node in MVP path to be primitive, got %s", path[0].NodeType)
	}

	// Path should contain at least the CLI command
	foundCLI := false
	for _, n := range path {
		if n.Label == "cli1" {
			foundCLI = true
			break
		}
	}
	if !foundCLI {
		t.Error("expected MVP path to include cli1 primitive")
	}
}

func TestMVPPath_InvalidNode(t *testing.T) {
	fg := BuildFeatureGraph(nil)
	path := fg.MVPPath("nonexistent")
	if path != nil {
		t.Errorf("expected nil for nonexistent node, got %v", path)
	}
}

func TestExtensionPaths(t *testing.T) {
	// Two services with shared verb "deploy" → enables edge
	cf := makeCoordFeatures(
		makeScored("svcA", AssetCLICommand, "cli1", "deploy", 0.5),
		makeScored("svcB", AssetAPIEndpoint, "api1", "deploy", 0.5),
	)

	fg := BuildFeatureGraph(cf)
	cliID := fg.nodeByTuple["cli_command|cli1"]

	ext := fg.ExtensionPaths(cliID)
	if len(ext) == 0 {
		t.Fatal("expected extension paths through enables edge")
	}

	foundAPI := false
	for _, n := range ext {
		if n.Label == "api1" {
			foundAPI = true
			break
		}
	}
	if !foundAPI {
		t.Error("expected extension path to include api1")
	}
}

func TestNodeTypeTier(t *testing.T) {
	cases := []struct {
		nt   graph.NodeType
		tier int
	}{
		{NodePrimitive, 0},
		{NodeComponent, 1},
		{NodeService, 2},
		{NodeProduct, 3},
		{graph.NodeType("unknown"), -1},
	}

	for _, tc := range cases {
		got := nodeTypeTier(tc.nt)
		if got != tc.tier {
			t.Errorf("nodeTypeTier(%q) = %d, want %d", tc.nt, got, tc.tier)
		}
	}
}
