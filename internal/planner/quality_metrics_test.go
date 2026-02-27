package planner

import (
	"math"
	"testing"
)

func TestFrobeniusRelativeError_Identical(t *testing.T) {
	a := []float64{1, 2, 3, 4}
	err := frobeniusRelativeError(a, a)
	if err != 0 {
		t.Errorf("identical arrays should have 0 error, got %.4f", err)
	}
}

func TestFrobeniusRelativeError_Different(t *testing.T) {
	a := []float64{1, 0, 0, 0}
	b := []float64{0, 0, 0, 0}
	err := frobeniusRelativeError(a, b)
	if math.Abs(err-1.0) > 1e-10 {
		t.Errorf("completely different should have error 1.0, got %.4f", err)
	}
}

func TestFrobeniusRelativeError_Partial(t *testing.T) {
	a := []float64{1, 1, 0, 0}
	b := []float64{1, 0, 0, 0}
	err := frobeniusRelativeError(a, b)
	// ||diff|| = 1, ||a|| = sqrt(2), error = 1/sqrt(2) ≈ 0.707
	expected := 1.0 / math.Sqrt(2.0)
	if math.Abs(err-expected) > 1e-4 {
		t.Errorf("partial error = %.4f, want %.4f", err, expected)
	}
}

func TestSilhouetteScore_TwoPerfectClusters(t *testing.T) {
	clusters := []VerbCluster{
		{Members: []string{"a", "b"}},
		{Members: []string{"c", "d"}},
	}
	// Within-cluster distance = 0, between-cluster distance = 1
	distFn := func(a, b string) float64 {
		sameCluster := (a == "a" || a == "b") && (b == "a" || b == "b")
		sameCluster = sameCluster || ((a == "c" || a == "d") && (b == "c" || b == "d"))
		if sameCluster {
			return 0.0
		}
		return 1.0
	}

	score := silhouetteScore(clusters, distFn)
	if score != 1.0 {
		t.Errorf("perfect clusters should have silhouette 1.0, got %.4f", score)
	}
}

func TestSilhouetteScore_SingleCluster(t *testing.T) {
	clusters := []VerbCluster{
		{Members: []string{"a", "b", "c"}},
	}
	score := silhouetteScore(clusters, func(a, b string) float64 { return 0.5 })
	if score != 0 {
		t.Errorf("single cluster should have silhouette 0, got %.4f", score)
	}
}

func TestReconstructDense_NilTucker(t *testing.T) {
	result := ReconstructDense(nil, 2, 2, 2)
	if result != nil {
		t.Error("nil tucker should return nil")
	}
}

func TestReconstructDense_Identity(t *testing.T) {
	// Build a simple 2x2x2 Tucker where reconstruction should be close to original
	tucker := &TuckerResult{
		RankS: 2, RankA: 2, RankO: 2,
		US: [][]float64{{1, 0}, {0, 1}},
		UA: [][]float64{{1, 0}, {0, 1}},
		UO: [][]float64{{1, 0}, {0, 1}},
		G:  [][][]float64{{{1, 0}, {0, 0}}, {{0, 0}, {0, 1}}},
	}
	result := ReconstructDense(tucker, 2, 2, 2)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	// With identity factors and diagonal core, T̂[0,0,0] = G[0,0,0] = 1
	if math.Abs(result.Data[0]-1.0) > 1e-10 {
		t.Errorf("T̂[0,0,0] = %.4f, want 1.0", result.Data[0])
	}
	// T̂[1,1,1] = G[1,1,1] = 1
	idx := 1*2*2 + 1*2 + 1
	if math.Abs(result.Data[idx]-1.0) > 1e-10 {
		t.Errorf("T̂[1,1,1] = %.4f, want 1.0", result.Data[idx])
	}
}

func TestComputeQualityMetrics_NilTensor(t *testing.T) {
	report := ComputeQualityMetrics(nil, nil, nil, nil, nil, nil, nil)
	if report == nil {
		t.Fatal("expected non-nil report")
	}
	if report.ReconstructionError != 0 {
		t.Errorf("nil tensor should have 0 reconstruction error, got %.4f", report.ReconstructionError)
	}
}

func TestComputeQualityMetrics_TripleDiversity(t *testing.T) {
	// Uniform distribution of 4 actions → diversity = 1.0
	triples := &TripleSet{
		Triples: []Triple{
			{Action: "a"}, {Action: "b"}, {Action: "c"}, {Action: "d"},
		},
	}
	triples.computeDimensions()

	tensor := &Tensor3{Data: make([]float64, 4), DimS: 1, DimA: 4, DimO: 1}

	report := ComputeQualityMetrics(tensor, nil, triples, nil, nil, nil, nil)
	if math.Abs(report.TripleDiversity-1.0) > 0.01 {
		t.Errorf("uniform 4-action diversity = %.4f, want ~1.0", report.TripleDiversity)
	}

	// Single action → diversity = 0.0
	singleTriples := &TripleSet{
		Triples: []Triple{{Action: "a"}, {Action: "a"}, {Action: "a"}},
	}
	singleTriples.computeDimensions()

	report2 := ComputeQualityMetrics(tensor, nil, singleTriples, nil, nil, nil, nil)
	if report2.TripleDiversity != 0 {
		t.Errorf("single action diversity = %.4f, want 0.0", report2.TripleDiversity)
	}
}

func TestComputeQualityMetrics_EigenGapRatios(t *testing.T) {
	spectra := &SpectrumResult{
		SingularValues: map[string][]float64{
			"s": {5.0, 2.0, 0.5},
			"a": {3.0, 1.0, 0.1},
		},
	}
	tensor := &Tensor3{Data: make([]float64, 4), DimS: 1, DimA: 1, DimO: 1}

	report := ComputeQualityMetrics(tensor, nil, nil, nil, nil, nil, spectra)

	if _, ok := report.EigenGapRatios["s"]; !ok {
		t.Error("expected eigen gap ratio for mode 's'")
	}
	if _, ok := report.EigenGapRatios["a"]; !ok {
		t.Error("expected eigen gap ratio for mode 'a'")
	}
}

func TestComputeQualityMetrics_EffectiveRank(t *testing.T) {
	// All equal singular values → effective rank = n
	spectra := &SpectrumResult{
		SingularValues: map[string][]float64{
			"s": {1.0, 1.0, 1.0},
		},
	}
	tensor := &Tensor3{Data: make([]float64, 4), DimS: 1, DimA: 1, DimO: 1}

	report := ComputeQualityMetrics(tensor, nil, nil, nil, nil, nil, spectra)
	// ER = (3)^2 / 3 = 3.0
	if math.Abs(report.EffectiveRank-3.0) > 0.01 {
		t.Errorf("equal SVs effective rank = %.4f, want 3.0", report.EffectiveRank)
	}

	// One dominant singular value → effective rank ≈ 1
	spectra2 := &SpectrumResult{
		SingularValues: map[string][]float64{
			"s": {10.0, 0.01, 0.01},
		},
	}
	report2 := ComputeQualityMetrics(tensor, nil, nil, nil, nil, nil, spectra2)
	if report2.EffectiveRank > 1.1 {
		t.Errorf("dominant SV effective rank = %.4f, want ~1.0", report2.EffectiveRank)
	}
}
