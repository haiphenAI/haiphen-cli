package planner

import "math"

// RankAnalysis holds the result of SVD-based rank selection.
type RankAnalysis struct {
	Ranks   [3]int               // [rank_s, rank_a, rank_o]
	Spectra map[string][]float64 // "s", "a", "o" → singular values
	Methods [3]string            // method per mode: "gap", "elbow", "variance_floor"
}

// modeKeys maps mode index to spectrum key.
var modeKeys = [3]string{"services", "actions", "objects"}

// elbowRank finds the elbow point using the second-derivative method.
// Returns the number of components to keep (1-based).
func elbowRank(sv []float64) int {
	n := len(sv)
	if n < 3 {
		return n
	}

	// Normalize by first singular value
	if sv[0] <= 0 {
		return n
	}
	norm := make([]float64, n)
	for i, v := range sv {
		norm[i] = v / sv[0]
	}

	// First differences: d[i] = norm[i] - norm[i+1]
	d := make([]float64, n-1)
	for i := 0; i < n-1; i++ {
		d[i] = norm[i] - norm[i+1]
	}

	// Second differences: dd[i] = d[i] - d[i+1]
	dd := make([]float64, n-2)
	for i := 0; i < n-2; i++ {
		dd[i] = d[i] - d[i+1]
	}

	// Elbow = argmax(dd) + 1 (1-based rank)
	maxIdx := 0
	maxVal := dd[0]
	for i := 1; i < len(dd); i++ {
		if dd[i] > maxVal {
			maxVal = dd[i]
			maxIdx = i
		}
	}

	rank := maxIdx + 1
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return rank
}

// gapRank finds the rank at the largest relative gap in singular values.
// Returns the number of components before the gap, or 0 if no gap exceeds minGap.
func gapRank(sv []float64, minGap float64) int {
	n := len(sv)
	if n < 2 {
		return 0
	}

	maxRatio := 0.0
	maxIdx := -1
	for i := 0; i < n-1; i++ {
		if sv[i+1] <= 0 {
			// Infinite gap — everything after is zero
			return i + 1
		}
		ratio := sv[i] / sv[i+1]
		if ratio > maxRatio {
			maxRatio = ratio
			maxIdx = i
		}
	}

	if maxRatio >= minGap && maxIdx >= 0 {
		return maxIdx + 1
	}
	return 0
}

// selectRankForMode combines gap and elbow detection with a variance floor.
// Returns the selected rank for a single mode's singular value spectrum.
func selectRankForMode(sv []float64) (int, string) {
	n := len(sv)
	if n == 0 {
		return 1, "default"
	}
	if n < 3 {
		return n, "small_dim"
	}

	gRank := gapRank(sv, 2.0)
	eRank := elbowRank(sv)

	var rank int
	var method string

	switch {
	case gRank > 0 && eRank > 0:
		// Both found — take the larger to avoid under-fitting
		if gRank >= eRank {
			rank = gRank
			method = "gap"
		} else {
			rank = eRank
			method = "elbow"
		}
	case gRank > 0:
		rank = gRank
		method = "gap"
	case eRank > 0:
		rank = eRank
		method = "elbow"
	default:
		rank = n
		method = "full"
	}

	// Variance floor: ensure >= 85% cumulative explained variance
	totalVar := 0.0
	for _, v := range sv {
		totalVar += v * v
	}
	if totalVar > 0 {
		cumVar := 0.0
		for i := 0; i < rank; i++ {
			cumVar += sv[i] * sv[i]
		}
		if cumVar/totalVar < 0.85 {
			// Increase rank until floor is met
			for rank < n {
				rank++
				cumVar += sv[rank-1] * sv[rank-1]
				if cumVar/totalVar >= 0.85 {
					method = "variance_floor"
					break
				}
			}
		}
	}

	// Clamp
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return rank, method
}

// SelectRanks analyzes the SVD spectra of a tensor and selects ranks per mode.
func SelectRanks(t *Tensor3) (*RankAnalysis, error) {
	spectrum, err := t.Analyze()
	if err != nil {
		return nil, err
	}

	ra := &RankAnalysis{
		Spectra: spectrum.SingularValues,
	}

	for i, key := range modeKeys {
		sv := spectrum.SingularValues[key]
		rank, method := selectRankForMode(sv)
		ra.Ranks[i] = rank
		ra.Methods[i] = method
	}

	return ra, nil
}

// SelectRanksOrSkip runs rank selection, returning nil if Python is unavailable.
func SelectRanksOrSkip(t *Tensor3) *RankAnalysis {
	ra, err := SelectRanks(t)
	if err != nil {
		return nil
	}
	return ra
}

// explainedVarianceAtRank returns the fraction of total variance explained by
// the first r singular values.
func explainedVarianceAtRank(sv []float64, r int) float64 {
	if len(sv) == 0 || r <= 0 {
		return 0
	}
	totalVar := 0.0
	for _, v := range sv {
		totalVar += v * v
	}
	if totalVar == 0 {
		return 0
	}
	cumVar := 0.0
	lim := r
	if lim > len(sv) {
		lim = len(sv)
	}
	for i := 0; i < lim; i++ {
		cumVar += sv[i] * sv[i]
	}
	return math.Min(cumVar/totalVar, 1.0)
}
