package planner

import (
	"encoding/json"
	"testing"
)

func TestBuildTensor(t *testing.T) {
	ts := makeTestTriples()
	tensor := BuildTensor(ts)

	if tensor.DimS != len(ts.Services) {
		t.Errorf("DimS = %d, want %d", tensor.DimS, len(ts.Services))
	}
	if tensor.DimA != len(ts.Actions) {
		t.Errorf("DimA = %d, want %d", tensor.DimA, len(ts.Actions))
	}
	if tensor.DimO != len(ts.Objects) {
		t.Errorf("DimO = %d, want %d", tensor.DimO, len(ts.Objects))
	}

	expectedLen := tensor.DimS * tensor.DimA * tensor.DimO
	if len(tensor.Data) != expectedLen {
		t.Errorf("Data len = %d, want %d", len(tensor.Data), expectedLen)
	}

	// Density should be > 0 (we have triples filling the tensor)
	density := tensor.Density()
	if density <= 0 {
		t.Error("expected non-zero density")
	}
	if density >= 1.0 {
		t.Error("expected density < 1.0 for a sparse tensor")
	}
}

func TestTensorJSON(t *testing.T) {
	ts := makeTestTriples()
	tensor := BuildTensor(ts)

	data, err := tensor.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("JSON unmarshal error: %v", err)
	}

	if _, ok := parsed["data"]; !ok {
		t.Error("missing 'data' in JSON")
	}
	if _, ok := parsed["dim_s"]; !ok {
		t.Error("missing 'dim_s' in JSON")
	}
	if _, ok := parsed["services"]; !ok {
		t.Error("missing 'services' in JSON")
	}
}

func TestTensorDensity(t *testing.T) {
	tensor := &Tensor3{
		Data: []float64{0, 1, 0, 1, 0, 0},
		DimS: 1, DimA: 2, DimO: 3,
	}
	d := tensor.Density()
	expected := 2.0 / 6.0
	if d != expected {
		t.Errorf("density = %f, want %f", d, expected)
	}
}

func TestTensorDecomposeOrSkip(t *testing.T) {
	ts := makeTestTriples()
	tensor := BuildTensor(ts)

	// DecomposeOrSkip should not panic even if Python is unavailable
	result := tensor.DecomposeOrSkip()
	// result may be nil if Python/numpy not available — that's OK
	if result != nil {
		if result.RankS <= 0 || result.RankA <= 0 || result.RankO <= 0 {
			t.Error("decomposition returned zero ranks")
		}
		if result.ExplainedVariance <= 0 {
			t.Error("explained variance should be > 0")
		}
		t.Logf("Tucker decomposition succeeded: ranks=(%d,%d,%d), explained=%.4f, labels=%v",
			result.RankS, result.RankA, result.RankO, result.ExplainedVariance, result.CoordinateLabels)
	} else {
		t.Log("Tucker decomposition skipped (Python/numpy not available)")
	}
}
