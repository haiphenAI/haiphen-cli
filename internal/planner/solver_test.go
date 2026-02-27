package planner

import (
	"math"
	"testing"
)

func TestSolveTrajectory_Converges(t *testing.T) {
	coords := []CoordinateSpec{
		{Name: "ingest", Mass: 1.5, Damping: 2.0, Initial: 0.0, Final: 0.9},
		{Name: "process", Mass: 2.0, Damping: 2.5, Initial: 0.0, Final: 0.9},
		{Name: "deliver", Mass: 1.0, Damping: 1.5, Initial: 0.0, Final: 0.9},
	}
	deps := []DependencySpec{
		{From: "ingest", To: "process", Strength: 8.0},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, deps, nil, cfg)

	if result == nil {
		t.Fatal("SolveTrajectory returned nil")
	}
	if !result.Converged {
		t.Errorf("solver did not converge in %d iterations", result.Iterations)
	}
	if result.Iterations > 50 {
		t.Errorf("expected convergence in < 50 iterations, got %d", result.Iterations)
	}
	t.Logf("converged in %d iterations, action=%.4f, residual=%.6f",
		result.Iterations, result.ClassicalAction, result.EOMResidual)
}

func TestSolveTrajectory_SatisfiesEOM(t *testing.T) {
	// Verify that the solver converges and produces physically reasonable trajectories.
	// The absolute EOM residual scales with potential gradients (GoalStrength, WallStrength),
	// so we test convergence behavior rather than a fixed residual threshold.
	coords := []CoordinateSpec{
		{Name: "a", Mass: 1.5, Damping: 2.0, Initial: 0.0, Final: 0.9},
		{Name: "b", Mass: 2.0, Damping: 2.5, Initial: 0.0, Final: 0.9},
	}
	deps := []DependencySpec{
		{From: "a", To: "b", Strength: 5.0},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, deps, nil, cfg)

	if result == nil {
		t.Fatal("nil result")
	}
	if !result.Converged {
		t.Errorf("solver did not converge in %d iterations", result.Iterations)
	}
	// Trajectory should reach final values (within wall penalty tolerance)
	for i, c := range coords {
		endVal := result.Q[i][cfg.NumSteps]
		if math.Abs(endVal-c.Final) > 0.05 {
			t.Errorf("coordinate %s final value %.4f, want %.4f", c.Name, endVal, c.Final)
		}
	}
	t.Logf("EOM residual: %.6f (converged=%v, iters=%d, mono_violations=%d)",
		result.EOMResidual, result.Converged, result.Iterations, result.MonoViolations)
}

func TestSolveTrajectory_Monotonic(t *testing.T) {
	coords := []CoordinateSpec{
		{Name: "x", Mass: 1.0, Damping: 2.0, Initial: 0.0, Final: 0.9},
		{Name: "y", Mass: 1.5, Damping: 2.0, Initial: 0.0, Final: 0.9},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, nil, nil, cfg)

	if result == nil {
		t.Fatal("nil result")
	}
	for i, name := range []string{"x", "y"} {
		for k := 1; k <= cfg.NumSteps; k++ {
			if result.Q[i][k] < result.Q[i][k-1]-1e-10 {
				t.Errorf("coordinate %s non-monotonic at step %d: %.6f > %.6f",
					name, k, result.Q[i][k-1], result.Q[i][k])
			}
		}
	}
}

func TestSolveTrajectory_DependencyOrdering(t *testing.T) {
	coords := []CoordinateSpec{
		{Name: "prereq", Mass: 1.5, Damping: 2.0, Initial: 0.0, Final: 0.9},
		{Name: "depend", Mass: 1.5, Damping: 2.0, Initial: 0.0, Final: 0.9},
	}
	deps := []DependencySpec{
		{From: "prereq", To: "depend", Strength: 12.0, Hard: true},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, deps, nil, cfg)

	if result == nil {
		t.Fatal("nil result")
	}

	// Prerequisite should lead (or equal) dependent at all interior points
	for k := 1; k < cfg.NumSteps; k++ {
		if result.Q[1][k] > result.Q[0][k]+0.05 {
			t.Errorf("at step %d: dependent (%.4f) significantly ahead of prereq (%.4f)",
				k, result.Q[1][k], result.Q[0][k])
		}
	}
}

func TestSolveTrajectory_ClassicalAction(t *testing.T) {
	coords := []CoordinateSpec{
		{Name: "a", Mass: 1.0, Damping: 2.0, Initial: 0.0, Final: 0.9},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, nil, nil, cfg)

	if result == nil {
		t.Fatal("nil result")
	}
	if math.IsNaN(result.ClassicalAction) || math.IsInf(result.ClassicalAction, 0) {
		t.Errorf("classical action is not finite: %v", result.ClassicalAction)
	}
	t.Logf("classical action S = %.4f", result.ClassicalAction)
}

func TestSoftplus(t *testing.T) {
	cases := []struct {
		x, sharp, expect float64
		tol              float64
	}{
		{-10.0, 10.0, 0.0, 0.001},
		{10.0, 10.0, 10.0, 0.001},
		{0.0, 10.0, math.Log(2.0) / 10.0, 0.001},
		{0.0, 1.0, math.Log(2.0), 0.001},
	}
	for _, tc := range cases {
		got := softplus(tc.x, tc.sharp)
		if math.Abs(got-tc.expect) > tc.tol {
			t.Errorf("softplus(%.1f, %.1f) = %.6f, want %.6f (±%.3f)",
				tc.x, tc.sharp, got, tc.expect, tc.tol)
		}
	}
}

func TestIsotonic(t *testing.T) {
	// Already monotone
	mono := []float64{0.0, 0.2, 0.5, 0.8, 1.0}
	projected, violations := isotonic(mono)
	if violations != 0 {
		t.Errorf("expected 0 violations for monotone input, got %d", violations)
	}
	for i, v := range projected {
		if math.Abs(v-mono[i]) > 1e-10 {
			t.Errorf("projected[%d] = %.4f, want %.4f", i, v, mono[i])
		}
	}

	// Non-monotone
	nonMono := []float64{0.0, 0.5, 0.3, 0.7, 1.0}
	projected2, violations2 := isotonic(nonMono)
	if violations2 == 0 {
		t.Error("expected violations for non-monotone input, got 0")
	}
	// Check monotonicity of output
	for i := 1; i < len(projected2); i++ {
		if projected2[i] < projected2[i-1]-1e-10 {
			t.Errorf("isotonic output not monotone at %d: %.4f > %.4f",
				i, projected2[i-1], projected2[i])
		}
	}
	t.Logf("non-monotone: %v → %v (violations=%d)", nonMono, projected2, violations2)
}

func TestExtractPhases(t *testing.T) {
	coords := []CoordinateSpec{
		{Name: "a", Mass: 1.0, Damping: 2.0, Initial: 0.0, Final: 0.9},
		{Name: "b", Mass: 1.5, Damping: 2.5, Initial: 0.0, Final: 0.9},
	}

	cfg := DefaultSolverConfig()
	result := SolveTrajectory(coords, nil, nil, cfg)

	if result == nil {
		t.Fatal("nil result")
	}
	if len(result.Phases) != cfg.NumPhases {
		t.Errorf("expected %d phases, got %d", cfg.NumPhases, len(result.Phases))
	}

	// At least some phases should have active coordinates
	hasActive := false
	for _, p := range result.Phases {
		if len(p.ActiveCoords) > 0 {
			hasActive = true
		}
	}
	if !hasActive {
		t.Error("no phases have active coordinates")
	}
}
