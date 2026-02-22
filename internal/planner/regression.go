package planner

import (
	"fmt"
	"math"
)

// RegressionState tracks the state of the regression loop across iterations.
type RegressionState struct {
	Iteration     int       `json:"iteration"`
	PrevAction    float64   `json:"prev_action"`
	PrevRanks     [3]int    `json:"prev_ranks"`
	PrevNumCoords int       `json:"prev_num_coords"`
	ActionHistory []float64 `json:"action_history"`
	Converged     bool      `json:"converged"`
	Reason        string    `json:"reason"`
}

// RegressionConfig controls convergence thresholds for the regression loop.
type RegressionConfig struct {
	MaxIterations   int     `json:"max_iterations"`
	ActionTolerance float64 `json:"action_tolerance"`
	SigmaThreshold  float64 `json:"sigma_threshold"`
	RankStepSize    int     `json:"rank_step_size"`
}

// DefaultRegressionConfig returns sensible defaults.
func DefaultRegressionConfig() RegressionConfig {
	return RegressionConfig{
		MaxIterations:   10,
		ActionTolerance: 0.01,
		SigmaThreshold:  0.15,
		RankStepSize:    1,
	}
}

// CheckConvergence evaluates whether the regression loop has converged.
//
// Primary convergence (strict): all three conditions hold:
//  1. Action stability: relative change < actionTolerance
//  2. Uncertainty: max_sigma from feedback < sigmaThreshold
//  3. Coordinate count stable for last 2 iterations
//
// Fixed-point convergence (relaxed): if action and coordinates are stable for
// 3+ consecutive iterations, the system is at a fixed point. Sigma may be above
// threshold (e.g. when the feedback command doesn't accumulate Kalman state
// across CLI invocations), but the solution is nonetheless deterministic.
//
// feedbackReport is expected to have "action" (float64) and "max_sigma" (float64).
// numCoords is the current number of coordinates.
func CheckConvergence(state *RegressionState, feedbackReport map[string]any, rc RegressionConfig, numCoords int) bool {
	if state.Iteration < 1 {
		return false
	}

	// Extract current action from feedback
	action := 0.0
	if a, ok := feedbackReport["action"]; ok {
		switch v := a.(type) {
		case float64:
			action = v
		case int:
			action = float64(v)
		}
	}

	// Record action
	state.ActionHistory = append(state.ActionHistory, action)

	// Condition 1: Action stability
	denom := math.Max(math.Abs(state.PrevAction), 1e-10)
	actionDelta := math.Abs(action-state.PrevAction) / denom
	actionStable := actionDelta < rc.ActionTolerance

	// Condition 2: Uncertainty below threshold
	maxSigma := 1.0 // default: not converged
	if ms, ok := feedbackReport["max_sigma"]; ok {
		switch v := ms.(type) {
		case float64:
			maxSigma = v
		case int:
			maxSigma = float64(v)
		}
	}
	sigmaOK := maxSigma < rc.SigmaThreshold

	// Condition 3: Coordinate count stable
	coordStable := numCoords == state.PrevNumCoords

	// Update state for next iteration
	state.PrevAction = action
	state.PrevNumCoords = numCoords

	// Primary convergence: all criteria met
	if actionStable && sigmaOK && coordStable {
		state.Converged = true
		state.Reason = "all criteria met: action stable, sigma low, coordinates stable"
		return true
	}

	// Fixed-point convergence: action and coords stable for 3+ iterations
	// (sigma may plateau above threshold when feedback doesn't persist Kalman state)
	if actionStable && coordStable && len(state.ActionHistory) >= 3 {
		h := state.ActionHistory
		n := len(h)
		// Check last 3 actions are all within tolerance of each other
		allStable := true
		for i := n - 2; i >= n-3 && i >= 0; i-- {
			d := math.Max(math.Abs(h[i]), 1e-10)
			if math.Abs(h[n-1]-h[i])/d >= rc.ActionTolerance {
				allStable = false
				break
			}
		}
		if allStable {
			state.Converged = true
			state.Reason = fmt.Sprintf("fixed point: action stable for 3 iterations (sigma=%.4f, above threshold %.4f)", maxSigma, rc.SigmaThreshold)
			return true
		}
	}

	return false
}

// SuggestRankAdjustment proposes new Tucker ranks based on explained variance.
// For each mode:
//   - If variance at current rank < 0.80: increase rank
//   - If variance at current rank > 0.98 and rank > 2: decrease rank
//   - Clamp to [1, dim]
func SuggestRankAdjustment(current [3]int, spectra map[string][]float64, stepSize int, dims [3]int) [3]int {
	if stepSize <= 0 {
		stepSize = 1
	}

	next := current
	for i, key := range modeKeys {
		sv := spectra[key]
		if len(sv) == 0 {
			continue
		}

		ev := explainedVarianceAtRank(sv, current[i])

		if ev < 0.80 {
			next[i] = current[i] + stepSize
		} else if ev > 0.98 && current[i] > 2 {
			next[i] = current[i] - 1
		}

		// Clamp to [1, dim]
		if next[i] < 1 {
			next[i] = 1
		}
		if dims[i] > 0 && next[i] > dims[i] {
			next[i] = dims[i]
		}
	}

	return next
}
