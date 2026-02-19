// Package risk — Value-at-Risk and Conditional VaR computation.
//
// Supports three methods: parametric (variance-covariance), historical
// simulation, and Monte Carlo. Also provides marginal VaR (for pre-trade
// risk checks) and component VaR (for risk attribution).
package risk

import (
	"errors"
	"math"
	"sort"
)

// ---------- Types ----------

// VaRMethod selects the VaR computation approach.
type VaRMethod int

const (
	VaRParametric  VaRMethod = iota // Variance-covariance (normal assumption)
	VaRHistorical                   // Historical simulation
	VaRMonteCarlo                   // Monte Carlo simulation
)

func (m VaRMethod) String() string {
	switch m {
	case VaRParametric:
		return "parametric"
	case VaRHistorical:
		return "historical"
	case VaRMonteCarlo:
		return "monte_carlo"
	default:
		return "unknown"
	}
}

// VaRConfig controls VaR computation.
type VaRConfig struct {
	Confidence  float64   // e.g. 0.95, 0.99
	Method      VaRMethod
	HorizonDays int       // risk horizon in trading days (default 1)
	// Monte Carlo specific
	MCPaths int   // simulation paths for MC VaR
	MCSeed  int64 // seed for reproducibility
}

// DefaultVaRConfig returns sensible defaults: 95% parametric 1-day VaR.
func DefaultVaRConfig() VaRConfig {
	return VaRConfig{
		Confidence:  0.95,
		Method:      VaRParametric,
		HorizonDays: 1,
		MCPaths:     10000,
		MCSeed:      0,
	}
}

// VaRReport is the complete output of a VaR computation.
type VaRReport struct {
	// VaR is the Value-at-Risk as a dollar amount (positive = loss).
	VaR float64
	// VaRPct is VaR as a fraction of portfolio value.
	VaRPct float64
	// CVaR (Expected Shortfall) as a dollar amount.
	CVaR float64
	// CVaRPct is CVaR as a fraction of portfolio value.
	CVaRPct float64
	// MarginalVaR maps symbol -> dollar VaR contribution of adding one unit.
	MarginalVaR map[string]float64
	// ComponentVaR maps symbol -> dollar VaR attributed to that position.
	ComponentVaR map[string]float64
	// Confidence level used.
	Confidence float64
	// Method used.
	Method VaRMethod
	// HorizonDays.
	HorizonDays int
	// PortfolioValue is the total portfolio value.
	PortfolioValue float64
}

// ---------- Errors ----------

var (
	ErrInvalidConfidence = errors.New("risk: confidence must be in (0, 1)")
	ErrNoReturns         = errors.New("risk: no return data provided")
)

// ---------- VaR Engine ----------

// ComputeVaR computes Value-at-Risk and related metrics for a portfolio.
//
// For parametric VaR, returns data is used to estimate portfolio volatility
// directly. For historical VaR, P&L is computed from returns. For Monte Carlo,
// positions are simulated with RunMonteCarlo.
//
// The returns parameter is a slice of ReturnSeries (one per position), used
// for parametric and historical methods. For Monte Carlo, it is optional.
func ComputeVaR(positions []Position, returns []ReturnSeries, cfg VaRConfig, corrModel *CorrelationModel) (*VaRReport, error) {
	if len(positions) == 0 {
		return nil, ErrNoPositions
	}
	if cfg.Confidence <= 0 || cfg.Confidence >= 1 {
		return nil, ErrInvalidConfidence
	}
	if cfg.HorizonDays < 1 {
		cfg.HorizonDays = 1
	}

	totalValue := 0.0
	for _, p := range positions {
		totalValue += p.CurrentValue
	}
	if totalValue <= 0 {
		totalValue = 1.0
	}

	var varDollar, cvarDollar float64
	var pnls []float64 // simulated or historical P&Ls

	switch cfg.Method {
	case VaRParametric:
		if len(returns) == 0 {
			return nil, ErrNoReturns
		}
		varDollar, cvarDollar = parametricVaR(positions, returns, cfg, corrModel)
	case VaRHistorical:
		if len(returns) == 0 {
			return nil, ErrNoReturns
		}
		pnls = historicalPnL(positions, returns)
		varDollar, cvarDollar = pnlVaR(pnls, cfg.Confidence, cfg.HorizonDays)
	case VaRMonteCarlo:
		mcCfg := SimConfig{
			NumPaths:    cfg.MCPaths,
			HorizonDays: cfg.HorizonDays,
			Distribution: DistGBM,
			Seed:         cfg.MCSeed,
		}
		if mcCfg.NumPaths < 1 {
			mcCfg.NumPaths = 10000
		}
		mcResult, err := RunMonteCarlo(positions, mcCfg, corrModel)
		if err != nil {
			return nil, err
		}
		pnls = make([]float64, len(mcResult.PortfolioReturns))
		for i, r := range mcResult.PortfolioReturns {
			pnls[i] = r * totalValue
		}
		varDollar, cvarDollar = pnlVaR(pnls, cfg.Confidence, 1) // horizon already in simulation
	}

	// Marginal VaR: approximate by bumping each position by 1% and recomputing.
	marginalVaR := computeMarginalVaR(positions, returns, cfg, corrModel, totalValue)

	// Component VaR: weight_i * marginalVaR_i (Euler decomposition).
	componentVaR := computeComponentVaR(positions, marginalVaR, totalValue)

	return &VaRReport{
		VaR:            varDollar,
		VaRPct:         varDollar / totalValue,
		CVaR:           cvarDollar,
		CVaRPct:        cvarDollar / totalValue,
		MarginalVaR:    marginalVaR,
		ComponentVaR:   componentVaR,
		Confidence:     cfg.Confidence,
		Method:         cfg.Method,
		HorizonDays:    cfg.HorizonDays,
		PortfolioValue: totalValue,
	}, nil
}

// ---------- Parametric VaR ----------

// parametricVaR uses variance-covariance approach with normal assumption.
// VaR = z_alpha * sigma_portfolio * sqrt(horizon)
func parametricVaR(positions []Position, returns []ReturnSeries, cfg VaRConfig, corrModel *CorrelationModel) (varDollar, cvarDollar float64) {
	n := len(positions)
	totalValue := 0.0
	for _, p := range positions {
		totalValue += p.CurrentValue
	}

	// Compute portfolio variance from correlation/covariance.
	weights := make([]float64, n)
	vols := make([]float64, n)
	for i, p := range positions {
		weights[i] = p.CurrentValue / totalValue
		// Use position volatility if provided, else estimate from returns.
		if p.Volatility > 0 {
			vols[i] = p.Volatility
		} else if i < len(returns) {
			vols[i] = estimateVol(returns[i].Returns)
		} else {
			vols[i] = 0.20 // fallback
		}
	}

	// Get correlation matrix.
	corrMat := makeIdentity(n)
	if corrModel != nil && len(corrModel.Matrix) == n {
		corrMat = corrModel.Matrix
	}

	// Portfolio variance (annualised): sigma_p^2 = w^T * Sigma * w
	// where Sigma[i][j] = vol_i * vol_j * corr[i][j]
	var portfolioVar float64
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			portfolioVar += weights[i] * weights[j] * vols[i] * vols[j] * corrMat[i][j]
		}
	}

	portfolioVol := math.Sqrt(portfolioVar)

	// Scale to horizon.
	horizonFactor := math.Sqrt(float64(cfg.HorizonDays) / 252.0)
	scaledVol := portfolioVol * horizonFactor

	// z-score for confidence level.
	zAlpha := normalQuantile(cfg.Confidence)

	varDollar = zAlpha * scaledVol * totalValue

	// CVaR for normal distribution: CVaR = sigma * phi(z_alpha) / (1 - alpha)
	// where phi is the standard normal PDF.
	phi := normalPDF(zAlpha)
	cvarDollar = (phi / (1 - cfg.Confidence)) * scaledVol * totalValue

	return varDollar, cvarDollar
}

// ---------- Historical VaR ----------

// historicalPnL computes daily P&L for the portfolio from returns data.
func historicalPnL(positions []Position, returns []ReturnSeries) []float64 {
	if len(returns) == 0 {
		return nil
	}

	T := len(returns[0].Returns)
	for _, r := range returns {
		if len(r.Returns) < T {
			T = len(r.Returns)
		}
	}

	pnls := make([]float64, T)
	for t := 0; t < T; t++ {
		var dayPnL float64
		for i, pos := range positions {
			if i < len(returns) {
				dayPnL += pos.CurrentValue * returns[i].Returns[t]
			}
		}
		pnls[t] = dayPnL
	}
	return pnls
}

// pnlVaR computes VaR and CVaR from a P&L series.
func pnlVaR(pnls []float64, confidence float64, horizonDays int) (varDollar, cvarDollar float64) {
	if len(pnls) == 0 {
		return 0, 0
	}

	sorted := make([]float64, len(pnls))
	copy(sorted, pnls)
	sort.Float64s(sorted)

	// VaR: loss at the (1-confidence) percentile of P&L.
	idx := int(math.Floor(float64(len(sorted)) * (1 - confidence)))
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	varDollar = -sorted[idx] // negative P&L = positive VaR

	// CVaR: mean of all losses beyond VaR.
	if idx > 0 {
		var sum float64
		for i := 0; i < idx; i++ {
			sum += sorted[i]
		}
		cvarDollar = -sum / float64(idx)
	} else {
		cvarDollar = varDollar
	}

	// Scale by horizon (square root of time).
	if horizonDays > 1 {
		factor := math.Sqrt(float64(horizonDays))
		varDollar *= factor
		cvarDollar *= factor
	}

	return varDollar, cvarDollar
}

// ---------- Marginal VaR ----------

// computeMarginalVaR estimates marginal VaR via perturbation:
// increase each position by 1% of portfolio value, recompute VaR, take the difference.
func computeMarginalVaR(positions []Position, returns []ReturnSeries, cfg VaRConfig, corrModel *CorrelationModel, totalValue float64) map[string]float64 {
	if cfg.Method != VaRParametric || len(returns) == 0 {
		// For non-parametric, use a simple approach: component weight * total VaR.
		result := make(map[string]float64, len(positions))
		for _, p := range positions {
			result[p.Symbol] = p.Volatility * normalQuantile(cfg.Confidence) * math.Sqrt(float64(cfg.HorizonDays)/252.0) * p.CurrentValue
		}
		return result
	}

	// Base VaR.
	baseVar, _ := parametricVaR(positions, returns, cfg, corrModel)

	bump := totalValue * 0.01 // 1% of portfolio
	result := make(map[string]float64, len(positions))

	for idx, pos := range positions {
		// Bump position.
		bumped := make([]Position, len(positions))
		copy(bumped, positions)
		bumped[idx] = pos
		bumped[idx].CurrentValue += bump

		bumpedVar, _ := parametricVaR(bumped, returns, cfg, corrModel)
		result[pos.Symbol] = (bumpedVar - baseVar) / bump * totalValue
	}

	return result
}

// ---------- Component VaR ----------

// computeComponentVaR uses Euler decomposition: ComponentVaR_i = w_i * MarginalVaR_i.
// Component VaRs should sum to approximately total VaR.
func computeComponentVaR(positions []Position, marginalVaR map[string]float64, totalValue float64) map[string]float64 {
	result := make(map[string]float64, len(positions))
	for _, p := range positions {
		w := p.CurrentValue / totalValue
		mvar, ok := marginalVaR[p.Symbol]
		if ok {
			result[p.Symbol] = w * mvar
		}
	}
	return result
}

// ---------- Math helpers ----------

// makeIdentity returns an n x n identity matrix.
func makeIdentity(n int) [][]float64 {
	m := makeMatrix(n, n)
	for i := 0; i < n; i++ {
		m[i][i] = 1.0
	}
	return m
}

// estimateVol estimates annualised volatility from a returns series.
func estimateVol(returns []float64) float64 {
	if len(returns) < 2 {
		return 0.20
	}
	var sum float64
	for _, r := range returns {
		sum += r
	}
	mean := sum / float64(len(returns))

	var sumSq float64
	for _, r := range returns {
		d := r - mean
		sumSq += d * d
	}
	dailyVol := math.Sqrt(sumSq / float64(len(returns)-1))
	return dailyVol * math.Sqrt(252.0) // annualise
}

// normalQuantile returns the z-score for a given cumulative probability p
// using the Beasley-Springer-Moro approximation.
func normalQuantile(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}
	if p == 0.5 {
		return 0
	}

	// Rational approximation (Abramowitz and Stegun 26.2.23).
	var z float64
	if p < 0.5 {
		z = -rationalApprox(math.Sqrt(-2.0 * math.Log(p)))
	} else {
		z = rationalApprox(math.Sqrt(-2.0 * math.Log(1.0-p)))
	}
	return z
}

func rationalApprox(t float64) float64 {
	// Coefficients for Abramowitz & Stegun approximation.
	c0 := 2.515517
	c1 := 0.802853
	c2 := 0.010328
	d1 := 1.432788
	d2 := 0.189269
	d3 := 0.001308

	return t - (c0+c1*t+c2*t*t)/(1.0+d1*t+d2*t*t+d3*t*t*t)
}

// normalPDF returns the standard normal probability density function at x.
func normalPDF(x float64) float64 {
	return math.Exp(-0.5*x*x) / math.Sqrt(2.0*math.Pi)
}
