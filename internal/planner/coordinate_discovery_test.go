package planner

import (
	"math"
	"testing"
)

func TestMarginalizeG(t *testing.T) {
	// G[2][2][2] — 2 service modes, 2 action modes, 2 object modes
	G := [][][]float64{
		{{1.0, 2.0}, {3.0, 4.0}},
		{{5.0, 6.0}, {7.0, 8.0}},
	}

	// Action mode 0: G[s][0][o]
	// G[0][0] = {1, 2}, G[1][0] = {5, 6}
	// svcWeights: [|1|+|2|, |5|+|6|] = [3, 11]
	// objWeights: [|1|+|5|, |2|+|6|] = [6, 8]
	svc, obj := marginalizeG(G, 0)

	if len(svc) != 2 || len(obj) != 2 {
		t.Fatalf("marginalizeG lengths: svc=%d, obj=%d, want 2,2", len(svc), len(obj))
	}
	if math.Abs(svc[0]-3.0) > 1e-10 {
		t.Errorf("svc[0] = %f, want 3.0", svc[0])
	}
	if math.Abs(svc[1]-11.0) > 1e-10 {
		t.Errorf("svc[1] = %f, want 11.0", svc[1])
	}
	if math.Abs(obj[0]-6.0) > 1e-10 {
		t.Errorf("obj[0] = %f, want 6.0", obj[0])
	}
	if math.Abs(obj[1]-8.0) > 1e-10 {
		t.Errorf("obj[1] = %f, want 8.0", obj[1])
	}

	// Action mode 1: G[s][1][o]
	// G[0][1] = {3, 4}, G[1][1] = {7, 8}
	// svcWeights: [7, 15]
	// objWeights: [10, 12]
	svc1, obj1 := marginalizeG(G, 1)
	if math.Abs(svc1[0]-7.0) > 1e-10 {
		t.Errorf("svc1[0] = %f, want 7.0", svc1[0])
	}
	if math.Abs(svc1[1]-15.0) > 1e-10 {
		t.Errorf("svc1[1] = %f, want 15.0", svc1[1])
	}
	if math.Abs(obj1[0]-10.0) > 1e-10 {
		t.Errorf("obj1[0] = %f, want 10.0", obj1[0])
	}
	if math.Abs(obj1[1]-12.0) > 1e-10 {
		t.Errorf("obj1[1] = %f, want 12.0", obj1[1])
	}
}

func TestMarginalizeG_OutOfBounds(t *testing.T) {
	G := [][][]float64{
		{{1.0, 2.0}},
	}
	svc, obj := marginalizeG(G, 5) // out of bounds
	if svc != nil || obj != nil {
		t.Error("expected nil for out-of-bounds action index")
	}

	svc2, obj2 := marginalizeG(nil, 0)
	if svc2 != nil || obj2 != nil {
		t.Error("expected nil for nil G")
	}
}

func TestProjectToRawWeights(t *testing.T) {
	// Identity-like U: raw weights should pass through
	U := [][]float64{
		{1.0, 0.0},
		{0.0, 1.0},
		{0.0, 0.0},
	}
	weights := []float64{3.0, 5.0}

	raw := projectToRawWeights(weights, U)
	if len(raw) != 3 {
		t.Fatalf("projectToRawWeights length = %d, want 3", len(raw))
	}
	if math.Abs(raw[0]-3.0) > 1e-10 {
		t.Errorf("raw[0] = %f, want 3.0", raw[0])
	}
	if math.Abs(raw[1]-5.0) > 1e-10 {
		t.Errorf("raw[1] = %f, want 5.0", raw[1])
	}
	if math.Abs(raw[2]) > 1e-10 {
		t.Errorf("raw[2] = %f, want 0.0", raw[2])
	}
}

func TestProjectToRawWeights_Mixed(t *testing.T) {
	U := [][]float64{
		{0.5, 0.5},
		{1.0, 0.0},
	}
	weights := []float64{2.0, 4.0}

	raw := projectToRawWeights(weights, U)
	// raw[0] = |0.5|*2 + |0.5|*4 = 3.0
	// raw[1] = |1.0|*2 + |0.0|*4 = 2.0
	if math.Abs(raw[0]-3.0) > 1e-10 {
		t.Errorf("raw[0] = %f, want 3.0", raw[0])
	}
	if math.Abs(raw[1]-2.0) > 1e-10 {
		t.Errorf("raw[1] = %f, want 2.0", raw[1])
	}
}

func TestProjectToRawWeights_Empty(t *testing.T) {
	if raw := projectToRawWeights(nil, [][]float64{{1}}); raw != nil {
		t.Error("expected nil for nil weights")
	}
	if raw := projectToRawWeights([]float64{1}, nil); raw != nil {
		t.Error("expected nil for nil U")
	}
}

func TestTopLoadings(t *testing.T) {
	vec := []float64{0.1, -0.9, 0.5, 0.3}
	names := []string{"alpha", "beta", "gamma", "delta"}

	top := topLoadings(vec, names, 2)
	if len(top) != 2 {
		t.Fatalf("topLoadings length = %d, want 2", len(top))
	}
	// Sorted by |val|: beta (0.9), gamma (0.5), delta (0.3), alpha (0.1)
	if top[0] != "beta" {
		t.Errorf("top[0] = %s, want beta", top[0])
	}
	if top[1] != "gamma" {
		t.Errorf("top[1] = %s, want gamma", top[1])
	}
}

func TestTopLoadings_MoreThanAvailable(t *testing.T) {
	vec := []float64{0.5, 0.3}
	names := []string{"a", "b"}

	top := topLoadings(vec, names, 5)
	if len(top) != 2 {
		t.Errorf("topLoadings length = %d, want 2 (clamped)", len(top))
	}
}

func TestTopLoadings_Empty(t *testing.T) {
	top := topLoadings(nil, nil, 3)
	if len(top) != 0 {
		t.Errorf("topLoadings(nil) = %v, want empty", top)
	}
}

func TestEntropyFromWeights(t *testing.T) {
	tests := []struct {
		name    string
		weights []float64
		want    float64
		tol     float64
	}{
		{
			name:    "uniform",
			weights: []float64{1.0, 1.0, 1.0, 1.0},
			want:    1.0,
			tol:     1e-10,
		},
		{
			name:    "concentrated",
			weights: []float64{1.0, 0.0, 0.0, 0.0},
			want:    0.0,
			tol:     1e-10,
		},
		{
			name:    "empty",
			weights: []float64{},
			want:    0.0,
			tol:     1e-10,
		},
		{
			name:    "single",
			weights: []float64{5.0},
			want:    0.0,
			tol:     1e-10,
		},
		{
			name:    "all_zero",
			weights: []float64{0.0, 0.0, 0.0},
			want:    0.0,
			tol:     1e-10,
		},
		{
			name:    "two_equal",
			weights: []float64{3.0, 3.0},
			want:    1.0,
			tol:     1e-10,
		},
		{
			name:    "partial",
			weights: []float64{3.0, 1.0},
			want:    0.8113, // H = -(0.75*ln(0.75) + 0.25*ln(0.25)) / ln(2)
			tol:     0.001,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := entropyFromWeights(tc.weights)
			if math.Abs(got-tc.want) > tc.tol {
				t.Errorf("entropyFromWeights(%v) = %f, want %f (±%f)", tc.weights, got, tc.want, tc.tol)
			}
		})
	}
}

func TestBuildDiscoveredCouplings(t *testing.T) {
	// G[2][2][2] with non-trivial cross-mode structure
	G := [][][]float64{
		{{1.0, 0.5}, {0.8, 0.3}},
		{{0.2, 0.9}, {0.7, 0.1}},
	}

	discovered := []DiscoveredCoordinate{
		{
			CoordinateSpec: CoordinateSpec{Name: "mode_0"},
			LatentIndex:    0,
		},
		{
			CoordinateSpec: CoordinateSpec{Name: "mode_1"},
			LatentIndex:    1,
		},
	}

	tucker := &TuckerResult{G: G}

	couplings := buildDiscoveredCouplings(discovered, tucker)

	// coupling(0,1) = sum_{s,o} |G[s][0][o] * G[s][1][o]|
	// s=0: |1.0*0.8| + |0.5*0.3| = 0.8 + 0.15 = 0.95
	// s=1: |0.2*0.7| + |0.9*0.1| = 0.14 + 0.09 = 0.23
	// total = 1.18 > 0.1, so it should appear
	if len(couplings) != 1 {
		t.Fatalf("buildDiscoveredCouplings: got %d couplings, want 1", len(couplings))
	}

	c := couplings[0]
	if c.Type != "synergy" {
		t.Errorf("type = %s, want synergy", c.Type)
	}
	if len(c.Coordinates) != 2 || c.Coordinates[0] != "mode_0" || c.Coordinates[1] != "mode_1" {
		t.Errorf("coordinates = %v, want [mode_0, mode_1]", c.Coordinates)
	}
	if c.Strength <= 0 {
		t.Errorf("strength = %f, want > 0", c.Strength)
	}
}

func TestBuildDiscoveredCouplings_BelowThreshold(t *testing.T) {
	// Very small G values — coupling should be below 0.1 threshold
	G := [][][]float64{
		{{0.01, 0.0}, {0.0, 0.01}},
	}

	discovered := []DiscoveredCoordinate{
		{CoordinateSpec: CoordinateSpec{Name: "a"}, LatentIndex: 0},
		{CoordinateSpec: CoordinateSpec{Name: "b"}, LatentIndex: 1},
	}

	couplings := buildDiscoveredCouplings(discovered, &TuckerResult{G: G})
	if len(couplings) != 0 {
		t.Errorf("expected 0 couplings below threshold, got %d", len(couplings))
	}
}

func TestDiscoverCoordinates_WithSyntheticTucker(t *testing.T) {
	triples := makeTestTriples()

	// Build a synthetic Tucker result that matches the triple set dimensions
	tucker := &TuckerResult{
		RankS: 2,
		RankA: 2,
		RankO: 2,
		US: [][]float64{
			{0.8, 0.2},  // graph
			{0.3, 0.7},  // risk (or causal, depending on sort)
			{0.5, 0.5},  // third service
		},
		UA: [][]float64{
			{0.9, 0.1},  // first action
			{0.1, 0.8},  // second action
			{0.4, 0.6},  // third action
			{0.7, 0.3},  // fourth action
			{0.2, 0.9},  // fifth action
		},
		UO: [][]float64{
			{0.6, 0.4},
			{0.3, 0.7},
			{0.8, 0.2},
			{0.1, 0.9},
			{0.5, 0.5},
		},
		G: [][][]float64{
			{{1.0, 0.5}, {0.3, 0.8}},
			{{0.4, 0.9}, {0.7, 0.2}},
		},
		ExplainedVariance: 0.85,
		CoordinateLabels:  []string{"data_processing", "analysis"},
		SingularValues: map[string][]float64{
			"s": {3.0, 1.5},
			"a": {4.0, 2.0},
			"o": {3.5, 1.8},
		},
	}

	config := DefaultPlanConfig()
	discovered := DiscoverCoordinates(tucker, triples, config)

	if len(discovered) != 2 {
		t.Fatalf("DiscoverCoordinates: got %d, want 2 (rank_a=2)", len(discovered))
	}

	for i, d := range discovered {
		t.Logf("Coord %d: name=%s mass=%.2f damping=%.2f tags=%v",
			i, d.Name, d.Mass, d.Damping, d.Tags)

		if d.Name == "" {
			t.Errorf("coord %d has empty name", i)
		}
		if d.Mass < 0.5 || d.Mass > 3.0 {
			t.Errorf("coord %d mass=%.2f out of [0.5, 3.0]", i, d.Mass)
		}
		if d.Damping < 1.0 || d.Damping > 5.0 {
			t.Errorf("coord %d damping=%.2f out of [1.0, 5.0]", i, d.Damping)
		}
		if len(d.ActionLoadings) == 0 {
			t.Errorf("coord %d has no action loadings", i)
		}
		if len(d.ServiceWeights) == 0 {
			t.Errorf("coord %d has no service weights", i)
		}
		if d.LatentIndex != i {
			t.Errorf("coord %d latent_index=%d, want %d", i, d.LatentIndex, i)
		}
	}
}
