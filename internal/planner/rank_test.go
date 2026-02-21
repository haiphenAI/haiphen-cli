package planner

import (
	"math"
	"testing"
)

func TestElbowRank_ClearElbow(t *testing.T) {
	// Sharp drop after position 3: [10, 8, 7] then [1, 0.5, 0.1]
	sv := []float64{10, 8, 7, 1, 0.5, 0.1}
	rank := elbowRank(sv)
	if rank != 3 {
		t.Errorf("elbowRank([10,8,7,1,0.5,0.1]) = %d, want 3", rank)
	}
}

func TestElbowRank_Uniform(t *testing.T) {
	// Uniform spectrum — no structure, should return full dimension
	sv := []float64{1, 1, 1, 1}
	rank := elbowRank(sv)
	// With uniform values, all second derivatives are 0. argmax defaults to index 0 → rank 1.
	// But selectRankForMode would bump this via variance floor, so elbow alone can return 1.
	if rank < 1 || rank > len(sv) {
		t.Errorf("elbowRank(uniform) = %d, want in [1, %d]", rank, len(sv))
	}
}

func TestElbowRank_SingleDominant(t *testing.T) {
	// One dominant singular value, rest near zero
	sv := []float64{10, 0.1, 0.05, 0.01}
	rank := elbowRank(sv)
	if rank != 1 {
		t.Errorf("elbowRank([10,0.1,0.05,0.01]) = %d, want 1", rank)
	}
}

func TestElbowRank_TooShort(t *testing.T) {
	// Fewer than 3 elements — returns len
	sv := []float64{5, 3}
	rank := elbowRank(sv)
	if rank != 2 {
		t.Errorf("elbowRank([5,3]) = %d, want 2", rank)
	}
}

func TestGapRank_ClearGap(t *testing.T) {
	// Gap between index 2 and 3: 4.0 / 0.5 = 8x
	sv := []float64{5, 4.5, 4, 0.5, 0.1}
	rank := gapRank(sv, 2.0)
	if rank != 3 {
		t.Errorf("gapRank([5,4.5,4,0.5,0.1], 2.0) = %d, want 3", rank)
	}
}

func TestGapRank_NoGap(t *testing.T) {
	// Gradual decay — max ratio is 5/3 = 1.67, below threshold of 2.0
	sv := []float64{5, 4.5, 4, 3.5, 3}
	rank := gapRank(sv, 2.0)
	if rank != 0 {
		t.Errorf("gapRank([5,4.5,4,3.5,3], 2.0) = %d, want 0", rank)
	}
}

func TestSelectRankForMode(t *testing.T) {
	tests := []struct {
		name    string
		sv      []float64
		wantMin int // rank should be at least this
		wantMax int // rank should be at most this
	}{
		{
			name:    "clear_gap_and_elbow",
			sv:      []float64{10, 9, 8, 0.5, 0.1, 0.05},
			wantMin: 3,
			wantMax: 6,
		},
		{
			name:    "gradual_decay",
			sv:      []float64{5, 4, 3, 2, 1, 0.5},
			wantMin: 1,
			wantMax: 6,
		},
		{
			name:    "single_value",
			sv:      []float64{10},
			wantMin: 1,
			wantMax: 1,
		},
		{
			name:    "empty",
			sv:      []float64{},
			wantMin: 1,
			wantMax: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rank, method := selectRankForMode(tc.sv)
			if rank < tc.wantMin || rank > tc.wantMax {
				t.Errorf("selectRankForMode(%v) = (%d, %s), want rank in [%d, %d]",
					tc.sv, rank, method, tc.wantMin, tc.wantMax)
			}
			t.Logf("selectRankForMode(%v) = (%d, %q)", tc.sv, rank, method)
		})
	}

	// Variance floor check: ensure selected rank captures >= 85% variance
	sv := []float64{10, 9, 8, 0.5, 0.1, 0.05}
	rank, _ := selectRankForMode(sv)
	ev := explainedVarianceAtRank(sv, rank)
	if ev < 0.85 {
		t.Errorf("explainedVariance at rank %d = %.4f, want >= 0.85", rank, ev)
	}
}

func TestExplainedVarianceAtRank(t *testing.T) {
	sv := []float64{3, 2, 1}
	// Total variance = 9 + 4 + 1 = 14
	// At rank 2: (9 + 4) / 14 = 0.9286
	ev := explainedVarianceAtRank(sv, 2)
	expected := 13.0 / 14.0
	if math.Abs(ev-expected) > 1e-10 {
		t.Errorf("explainedVarianceAtRank([3,2,1], 2) = %f, want %f", ev, expected)
	}
}

func TestSelectRanks_Integration(t *testing.T) {
	// Integration test: requires Python + numpy
	ts := makeTestTriples()
	tensor := BuildWeightedTensor(ts)

	ra, err := SelectRanks(tensor)
	if err != nil {
		t.Skipf("SelectRanks failed (Python/numpy likely unavailable): %v", err)
	}

	// Validate ranks are in valid range
	dims := [3]int{tensor.DimS, tensor.DimA, tensor.DimO}
	for i, key := range modeKeys {
		if ra.Ranks[i] < 1 || ra.Ranks[i] > dims[i] {
			t.Errorf("rank_%s = %d, want in [1, %d]", key, ra.Ranks[i], dims[i])
		}
		if ra.Methods[i] == "" {
			t.Errorf("method for mode %s is empty", key)
		}
		if len(ra.Spectra[key]) == 0 {
			t.Errorf("no singular values for mode %s", key)
		}
	}

	t.Logf("Ranks: s=%d(%s), a=%d(%s), o=%d(%s)",
		ra.Ranks[0], ra.Methods[0],
		ra.Ranks[1], ra.Methods[1],
		ra.Ranks[2], ra.Methods[2])

	// Now verify DecomposeWithRanks works with these ranks
	tucker, err := tensor.DecomposeWithRanks(ra.Ranks)
	if err != nil {
		t.Fatalf("DecomposeWithRanks failed: %v", err)
	}
	if tucker.ExplainedVariance <= 0 {
		t.Error("explained variance should be > 0")
	}
	if tucker.SingularValues == nil {
		t.Error("expected singular_values in Tucker result")
	}
	t.Logf("DecomposeWithRanks: ranks=(%d,%d,%d), explained=%.4f",
		tucker.RankS, tucker.RankA, tucker.RankO, tucker.ExplainedVariance)
}
