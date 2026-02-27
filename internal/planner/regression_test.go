package planner

import "testing"

func TestCheckConvergence_AllMet(t *testing.T) {
	state := &RegressionState{
		Iteration:     2,
		PrevAction:    1.0,
		PrevNumCoords: 3,
	}
	feedback := map[string]any{
		"action":    1.005,   // delta = 0.5% < 1% tolerance
		"max_sigma": 0.10,   // < 0.15 threshold
	}
	rc := DefaultRegressionConfig()

	converged := CheckConvergence(state, feedback, rc, 3) // same coord count
	if !converged {
		t.Error("expected convergence: all criteria met")
	}
	if !state.Converged {
		t.Error("state.Converged should be true")
	}
	if state.Reason == "" {
		t.Error("state.Reason should be set")
	}
}

func TestCheckConvergence_ActionUnstable(t *testing.T) {
	state := &RegressionState{
		Iteration:     2,
		PrevAction:    1.0,
		PrevNumCoords: 3,
	}
	feedback := map[string]any{
		"action":    1.5,    // delta = 50% > 1%
		"max_sigma": 0.10,
	}
	rc := DefaultRegressionConfig()

	converged := CheckConvergence(state, feedback, rc, 3)
	if converged {
		t.Error("expected no convergence: action unstable")
	}
}

func TestCheckConvergence_HighSigma(t *testing.T) {
	state := &RegressionState{
		Iteration:     2,
		PrevAction:    1.0,
		PrevNumCoords: 3,
	}
	feedback := map[string]any{
		"action":    1.005,
		"max_sigma": 0.50,  // > 0.15 threshold
	}
	rc := DefaultRegressionConfig()

	converged := CheckConvergence(state, feedback, rc, 3)
	if converged {
		t.Error("expected no convergence: sigma too high")
	}
}

func TestCheckConvergence_CoordCountChanged(t *testing.T) {
	state := &RegressionState{
		Iteration:     2,
		PrevAction:    1.0,
		PrevNumCoords: 3,
	}
	feedback := map[string]any{
		"action":    1.005,
		"max_sigma": 0.10,
	}
	rc := DefaultRegressionConfig()

	converged := CheckConvergence(state, feedback, rc, 4) // changed from 3 to 4
	if converged {
		t.Error("expected no convergence: coord count changed")
	}
}

func TestCheckConvergence_FirstIteration(t *testing.T) {
	state := &RegressionState{Iteration: 0}
	feedback := map[string]any{
		"action":    1.0,
		"max_sigma": 0.01,
	}
	rc := DefaultRegressionConfig()

	converged := CheckConvergence(state, feedback, rc, 3)
	if converged {
		t.Error("expected no convergence on first iteration")
	}
}

func TestSuggestRankAdjustment_LowVariance(t *testing.T) {
	// Spectrum where rank=1 explains very little
	spectra := map[string][]float64{
		"services": {3.0, 2.5, 2.0, 1.5, 1.0},
		"actions":  {4.0, 3.0, 2.0, 1.0},
		"objects":  {5.0, 4.0, 3.0, 2.0, 1.0, 0.5},
	}
	current := [3]int{1, 1, 1}
	dims := [3]int{5, 4, 6}

	next := SuggestRankAdjustment(current, spectra, 1, dims)

	// All ranks should increase since rank=1 explains < 80% for gradual spectra
	for i, key := range modeKeys {
		ev := explainedVarianceAtRank(spectra[key], current[i])
		if ev < 0.80 && next[i] <= current[i] {
			t.Errorf("mode %s: variance=%.4f < 0.80 but rank didn't increase (%d → %d)",
				key, ev, current[i], next[i])
		}
	}
}

func TestSuggestRankAdjustment_HighVariance(t *testing.T) {
	// Spectrum where first value dominates heavily
	spectra := map[string][]float64{
		"services": {10.0, 0.1, 0.01},
		"actions":  {10.0, 0.1, 0.01},
		"objects":  {10.0, 0.1, 0.01},
	}
	current := [3]int{3, 3, 3}
	dims := [3]int{3, 3, 3}

	next := SuggestRankAdjustment(current, spectra, 1, dims)

	// All modes should decrease since rank=3 explains > 98% and rank > 2
	for i, key := range modeKeys {
		ev := explainedVarianceAtRank(spectra[key], current[i])
		if ev > 0.98 && current[i] > 2 && next[i] >= current[i] {
			t.Errorf("mode %s: variance=%.4f > 0.98 but rank didn't decrease (%d → %d)",
				key, ev, current[i], next[i])
		}
	}
}

func TestSuggestRankAdjustment_Clamping(t *testing.T) {
	spectra := map[string][]float64{
		"services": {3.0, 2.5, 2.0},
		"actions":  {4.0, 3.0},
		"objects":  {10.0, 0.01},
	}

	// Test upper clamping: try to increase beyond dim
	current := [3]int{3, 2, 2}
	dims := [3]int{3, 2, 2}

	next := SuggestRankAdjustment(current, spectra, 1, dims)
	for i := range modeKeys {
		if next[i] > dims[i] {
			t.Errorf("mode %d: rank %d exceeds dim %d", i, next[i], dims[i])
		}
		if next[i] < 1 {
			t.Errorf("mode %d: rank %d below 1", i, next[i])
		}
	}
}

func TestSuggestRankAdjustment_EmptySpectra(t *testing.T) {
	spectra := map[string][]float64{}
	current := [3]int{2, 2, 2}
	dims := [3]int{5, 5, 5}

	next := SuggestRankAdjustment(current, spectra, 1, dims)

	// Should stay unchanged
	for i := range modeKeys {
		if next[i] != current[i] {
			t.Errorf("mode %d: rank changed from %d to %d with empty spectra", i, current[i], next[i])
		}
	}
}
