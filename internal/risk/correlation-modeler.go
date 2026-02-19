// Package risk provides zero-dependency financial risk analytics.
package risk

import (
	"errors"
	"math"
)

// ---------- Data types ----------

// ReturnSeries holds a named asset's daily return history.
type ReturnSeries struct {
	Asset   string
	Returns []float64
}

// CorrelationModel is the output of every estimator in this package.
type CorrelationModel struct {
	Matrix          [][]float64 // N x N correlation matrix
	Method          string      // "ewma" | "dcc-garch"
	Regime          string      // "normal" | "transition" | "crisis"
	HalfLife        int         // effective half-life in observations
	Eigenvalues     []float64   // sorted descending
	ConditionNumber float64     // max eigenvalue / min eigenvalue
}

// EWMAConfig controls the EWMA estimator.
type EWMAConfig struct {
	Lambda float64 // decay factor, default 0.94
}

// DefaultEWMAConfig returns the RiskMetrics default.
func DefaultEWMAConfig() EWMAConfig {
	return EWMAConfig{Lambda: 0.94}
}

// DCCConfig controls the DCC-GARCH estimator.
type DCCConfig struct {
	Alpha float64 // DCC alpha (short-run persistence), default 0.05
	Beta  float64 // DCC beta  (long-run persistence), default 0.93
	// GARCH(1,1) parameters for each univariate volatility
	GARCHOmega float64 // constant, default 0.000005
	GARCHAlpha float64 // innovation weight, default 0.05
	GARCHBeta  float64 // persistence, default 0.93
}

// DefaultDCCConfig returns conservative defaults.
func DefaultDCCConfig() DCCConfig {
	return DCCConfig{
		Alpha:      0.05,
		Beta:       0.93,
		GARCHOmega: 0.000005,
		GARCHAlpha: 0.05,
		GARCHBeta:  0.93,
	}
}

// ---------- Errors ----------

var (
	ErrNoAssets          = errors.New("risk: no assets provided")
	ErrMismatchedLengths = errors.New("risk: return series have different lengths")
	ErrTooFewObs         = errors.New("risk: fewer than 2 observations")
)

// ---------- EWMA estimator ----------

// EWMACorrelation estimates a correlation matrix using exponentially weighted
// moving average covariances (RiskMetrics style).  The returned matrix is
// guaranteed positive semi-definite.
func EWMACorrelation(series []ReturnSeries, cfg EWMAConfig) (*CorrelationModel, error) {
	n := len(series)
	if n == 0 {
		return nil, ErrNoAssets
	}
	T := len(series[0].Returns)
	for i := 1; i < n; i++ {
		if len(series[i].Returns) != T {
			return nil, ErrMismatchedLengths
		}
	}
	if T < 2 {
		return nil, ErrTooFewObs
	}

	lambda := cfg.Lambda
	if lambda <= 0 || lambda >= 1 {
		lambda = 0.94
	}

	// Build N x T returns matrix for convenience.
	ret := make([][]float64, n)
	for i := range ret {
		ret[i] = series[i].Returns
	}

	// Initialise covariance matrix S from first observation outer product.
	S := makeMatrix(n, n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			S[i][j] = ret[i][0] * ret[j][0]
		}
	}

	// Iterate EWMA: S_t = lambda * S_{t-1} + (1-lambda) * r_t * r_t^T
	for t := 1; t < T; t++ {
		for i := 0; i < n; i++ {
			for j := i; j < n; j++ {
				v := lambda*S[i][j] + (1-lambda)*ret[i][t]*ret[j][t]
				S[i][j] = v
				S[j][i] = v
			}
		}
	}

	// Normalise covariance → correlation.
	corr := covToCorr(S, n)

	// Ensure PSD.
	corr = ensurePSD(corr, n)

	// Eigenvalues for diagnostics.
	evals := eigenvalues(corr, n)

	regime := detectRegime(corr, n)

	halfLife := int(math.Round(-math.Log(2) / math.Log(lambda)))

	cond := 0.0
	minEV := evals[len(evals)-1]
	maxEV := evals[0]
	if minEV > 1e-15 {
		cond = maxEV / minEV
	} else {
		cond = math.Inf(1)
	}

	return &CorrelationModel{
		Matrix:          corr,
		Method:          "ewma",
		Regime:          regime,
		HalfLife:        halfLife,
		Eigenvalues:     evals,
		ConditionNumber: cond,
	}, nil
}

// ---------- DCC-GARCH estimator ----------

// DCCGARCHCorrelation estimates a time-varying correlation matrix using a
// simplified DCC-GARCH(1,1) model.  Univariate GARCH(1,1) is applied to each
// asset, then the standardised residuals are fed into the DCC recursion.
func DCCGARCHCorrelation(series []ReturnSeries, cfg DCCConfig) (*CorrelationModel, error) {
	n := len(series)
	if n == 0 {
		return nil, ErrNoAssets
	}
	T := len(series[0].Returns)
	for i := 1; i < n; i++ {
		if len(series[i].Returns) != T {
			return nil, ErrMismatchedLengths
		}
	}
	if T < 2 {
		return nil, ErrTooFewObs
	}

	alpha := cfg.Alpha
	beta := cfg.Beta
	gOmega := cfg.GARCHOmega
	gAlpha := cfg.GARCHAlpha
	gBeta := cfg.GARCHBeta

	// Step 1: univariate GARCH(1,1) for each asset → conditional vols → standardised residuals.
	eps := make([][]float64, n) // standardised residuals (T observations each)
	for i := 0; i < n; i++ {
		r := series[i].Returns
		h := make([]float64, T) // conditional variance
		e := make([]float64, T) // standardised residual

		// Initialise h[0] to sample variance.
		var sumSq float64
		for t := 0; t < T; t++ {
			sumSq += r[t] * r[t]
		}
		h[0] = sumSq / float64(T)
		if h[0] < 1e-20 {
			h[0] = 1e-20
		}
		e[0] = r[0] / math.Sqrt(h[0])

		for t := 1; t < T; t++ {
			h[t] = gOmega + gAlpha*r[t-1]*r[t-1] + gBeta*h[t-1]
			if h[t] < 1e-20 {
				h[t] = 1e-20
			}
			e[t] = r[t] / math.Sqrt(h[t])
		}
		eps[i] = e
	}

	// Step 2: unconditional correlation of standardised residuals (Qbar).
	Qbar := makeMatrix(n, n)
	for i := 0; i < n; i++ {
		for j := i; j < n; j++ {
			var s float64
			for t := 0; t < T; t++ {
				s += eps[i][t] * eps[j][t]
			}
			s /= float64(T)
			Qbar[i][j] = s
			Qbar[j][i] = s
		}
	}

	// Step 3: DCC recursion: Q_t = (1 - alpha - beta)*Qbar + alpha * eps_{t-1}*eps_{t-1}^T + beta * Q_{t-1}
	Q := cloneMatrix(Qbar, n)

	for t := 1; t < T; t++ {
		for i := 0; i < n; i++ {
			for j := i; j < n; j++ {
				v := (1-alpha-beta)*Qbar[i][j] +
					alpha*eps[i][t-1]*eps[j][t-1] +
					beta*Q[i][j]
				Q[i][j] = v
				Q[j][i] = v
			}
		}
	}

	// Step 4: normalise Q → correlation R.
	corr := covToCorr(Q, n)

	// Ensure PSD.
	corr = ensurePSD(corr, n)

	evals := eigenvalues(corr, n)

	regime := detectRegime(corr, n)

	// Effective half-life from beta (persistence).
	hl := 0
	if beta > 0 && beta < 1 {
		hl = int(math.Round(-math.Log(2) / math.Log(beta)))
	}

	cond := 0.0
	minEV := evals[len(evals)-1]
	maxEV := evals[0]
	if minEV > 1e-15 {
		cond = maxEV / minEV
	} else {
		cond = math.Inf(1)
	}

	return &CorrelationModel{
		Matrix:          corr,
		Method:          "dcc-garch",
		Regime:          regime,
		HalfLife:        hl,
		Eigenvalues:     evals,
		ConditionNumber: cond,
	}, nil
}

// ---------- Regime detection ----------

// detectRegime classifies the correlation matrix by its mean off-diagonal
// correlation level.
func detectRegime(corr [][]float64, n int) string {
	if n <= 1 {
		return "normal"
	}
	var sum float64
	var count int
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			sum += math.Abs(corr[i][j])
			count++
		}
	}
	mean := sum / float64(count)
	switch {
	case mean >= 0.7:
		return "crisis"
	case mean <= 0.3:
		return "normal"
	default:
		return "transition"
	}
}

// ---------- Linear-algebra helpers (zero-dependency) ----------

func makeMatrix(rows, cols int) [][]float64 {
	m := make([][]float64, rows)
	data := make([]float64, rows*cols)
	for i := range m {
		m[i] = data[i*cols : (i+1)*cols]
	}
	return m
}

func cloneMatrix(src [][]float64, n int) [][]float64 {
	dst := makeMatrix(n, n)
	for i := 0; i < n; i++ {
		copy(dst[i], src[i])
	}
	return dst
}

// covToCorr normalises a covariance/pseudo-covariance matrix to a correlation
// matrix.  Diagonal entries become 1.0.
func covToCorr(S [][]float64, n int) [][]float64 {
	corr := makeMatrix(n, n)
	vols := make([]float64, n)
	for i := 0; i < n; i++ {
		vols[i] = math.Sqrt(math.Abs(S[i][i]))
		if vols[i] < 1e-15 {
			vols[i] = 1e-15
		}
	}
	for i := 0; i < n; i++ {
		corr[i][i] = 1.0
		for j := i + 1; j < n; j++ {
			c := S[i][j] / (vols[i] * vols[j])
			// Clamp to [-1, 1].
			if c > 1 {
				c = 1
			} else if c < -1 {
				c = -1
			}
			corr[i][j] = c
			corr[j][i] = c
		}
	}
	return corr
}

// eigenvalues computes eigenvalues of a symmetric matrix using the Jacobi
// eigenvalue algorithm.  Returns eigenvalues sorted descending.
func eigenvalues(A [][]float64, n int) []float64 {
	if n == 0 {
		return nil
	}
	if n == 1 {
		return []float64{A[0][0]}
	}

	// Work on a copy.
	M := cloneMatrix(A, n)

	const maxIter = 200

	for iter := 0; iter < maxIter; iter++ {
		// Find largest off-diagonal element.
		p, q := 0, 1
		maxVal := math.Abs(M[0][1])
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if math.Abs(M[i][j]) > maxVal {
					maxVal = math.Abs(M[i][j])
					p, q = i, j
				}
			}
		}
		if maxVal < 1e-12 {
			break
		}

		// Compute rotation.
		theta := 0.5 * math.Atan2(2*M[p][q], M[p][p]-M[q][q])
		c := math.Cos(theta)
		s := math.Sin(theta)

		// Apply Jacobi rotation.
		// Save rows p and q.
		rp := make([]float64, n)
		rq := make([]float64, n)
		copy(rp, M[p])
		copy(rq, M[q])

		for i := 0; i < n; i++ {
			M[p][i] = c*rp[i] + s*rq[i]
			M[q][i] = -s*rp[i] + c*rq[i]
		}
		// Now update columns p and q.
		for i := 0; i < n; i++ {
			rp[i] = M[i][p]
			rq[i] = M[i][q]
		}
		for i := 0; i < n; i++ {
			M[i][p] = c*rp[i] + s*rq[i]
			M[i][q] = -s*rp[i] + c*rq[i]
		}
	}

	evals := make([]float64, n)
	for i := 0; i < n; i++ {
		evals[i] = M[i][i]
	}

	// Sort descending.
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if evals[j] > evals[i] {
				evals[i], evals[j] = evals[j], evals[i]
			}
		}
	}
	return evals
}

// ensurePSD makes a symmetric matrix positive semi-definite using a simplified
// Higham nearest-PSD correction: compute eigenvalues, set any negative ones to
// a small positive value, and reconstruct.
func ensurePSD(A [][]float64, n int) [][]float64 {
	if n <= 1 {
		return A
	}

	// Check if already PSD.
	evals := eigenvalues(A, n)
	allNonNeg := true
	for _, ev := range evals {
		if ev < -1e-10 {
			allNonNeg = false
			break
		}
	}
	if allNonNeg {
		return A
	}

	// Full Jacobi decomposition to get eigenvectors and eigenvalues.
	M := cloneMatrix(A, n)
	V := makeMatrix(n, n) // eigenvectors as columns
	for i := 0; i < n; i++ {
		V[i][i] = 1.0
	}

	const maxIter = 300
	for iter := 0; iter < maxIter; iter++ {
		p, q := 0, 1
		maxVal := math.Abs(M[0][1])
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if math.Abs(M[i][j]) > maxVal {
					maxVal = math.Abs(M[i][j])
					p, q = i, j
				}
			}
		}
		if maxVal < 1e-12 {
			break
		}

		theta := 0.5 * math.Atan2(2*M[p][q], M[p][p]-M[q][q])
		c := math.Cos(theta)
		s := math.Sin(theta)

		// Rotate M.
		rp := make([]float64, n)
		rq := make([]float64, n)
		copy(rp, M[p])
		copy(rq, M[q])
		for i := 0; i < n; i++ {
			M[p][i] = c*rp[i] + s*rq[i]
			M[q][i] = -s*rp[i] + c*rq[i]
		}
		for i := 0; i < n; i++ {
			rp[i] = M[i][p]
			rq[i] = M[i][q]
		}
		for i := 0; i < n; i++ {
			M[i][p] = c*rp[i] + s*rq[i]
			M[i][q] = -s*rp[i] + c*rq[i]
		}

		// Accumulate eigenvectors.
		for i := 0; i < n; i++ {
			vp := V[i][p]
			vq := V[i][q]
			V[i][p] = c*vp + s*vq
			V[i][q] = -s*vp + c*vq
		}
	}

	// Clamp negative eigenvalues.
	const epsilon = 1e-8
	for i := 0; i < n; i++ {
		if M[i][i] < epsilon {
			M[i][i] = epsilon
		}
	}

	// Reconstruct: A' = V * D * V^T
	result := makeMatrix(n, n)
	for i := 0; i < n; i++ {
		for j := i; j < n; j++ {
			var s float64
			for k := 0; k < n; k++ {
				s += V[i][k] * M[k][k] * V[j][k]
			}
			result[i][j] = s
			result[j][i] = s
		}
	}

	// Re-normalise diagonal to 1 (correlation matrix).
	for i := 0; i < n; i++ {
		d := math.Sqrt(result[i][i])
		if d < 1e-15 {
			d = 1e-15
		}
		for j := 0; j < n; j++ {
			result[i][j] /= d
		}
		for j := 0; j < n; j++ {
			result[j][i] /= d
		}
		// After both passes the diagonal should be ~1, but force it.
	}
	for i := 0; i < n; i++ {
		result[i][i] = 1.0
	}

	return result
}

// IsPSD returns true if all eigenvalues of a symmetric matrix are >= -tol.
func IsPSD(m [][]float64, tol float64) bool {
	n := len(m)
	if n == 0 {
		return true
	}
	evals := eigenvalues(m, n)
	for _, ev := range evals {
		if ev < -tol {
			return false
		}
	}
	return true
}
