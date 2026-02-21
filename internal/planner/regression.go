package planner

import "math"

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
// Three conditions must all hold:
//  1. Action stability: relative change < actionTolerance
//  2. Uncertainty: max_sigma from feedback < sigmaThreshold
//  3. Coordinate count stable for last 2 iterations
//
// feedbackReport is expected to have a "max_sigma" key with a float64 value.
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

	converged := actionStable && sigmaOK && coordStable

	// Update state for next iteration
	state.PrevAction = action
	state.PrevNumCoords = numCoords

	if converged {
		state.Converged = true
		state.Reason = "all criteria met: action stable, sigma low, coordinates stable"
	}

	return converged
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
