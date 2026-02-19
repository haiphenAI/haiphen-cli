// Package risk — Monte Carlo simulation engine for portfolio risk.
//
// Generates correlated price paths using Cholesky decomposition of a
// correlation matrix (from the correlation modeler). Supports Geometric
// Brownian Motion (GBM) and fat-tailed Student-t distributions.
// Configurable path count, time horizon, and reproducible seeds.
package risk

import (
	"errors"
	"math"
	"math/rand"
	"sort"
	"sync"
)

// ---------- Types ----------

// Distribution selects the innovation distribution for Monte Carlo paths.
type Distribution int

const (
	// DistGBM uses standard normal (Gaussian) innovations — classic GBM.
	DistGBM Distribution = iota
	// DistStudentT uses Student-t innovations for fat tails.
	DistStudentT
)

// Position represents a single portfolio holding.
type Position struct {
	Symbol         string
	Weight         float64 // portfolio weight (0..1)
	ExpectedReturn float64 // annualised (e.g. 0.08 = 8%)
	Volatility     float64 // annualised std deviation
	CurrentValue   float64 // notional USD value
	AssetClass     string  // e.g. "equity", "bond", "commodity" (for stress tests)
	Sector         string  // e.g. "tech", "energy" (for stress tests)
}

// SimConfig controls a Monte Carlo run.
type SimConfig struct {
	NumPaths     int          // number of simulation paths (default 10000)
	HorizonDays  int          // trading days to simulate (default 21)
	Distribution Distribution // innovation distribution
	DegreesOfFreedom float64  // for Student-t (default 5.0)
	Seed         int64        // RNG seed for reproducibility (0 = non-deterministic)
}

// DefaultSimConfig returns sensible defaults for a Monte Carlo run.
func DefaultSimConfig() SimConfig {
	return SimConfig{
		NumPaths:         10000,
		HorizonDays:      21,
		Distribution:     DistGBM,
		DegreesOfFreedom: 5.0,
		Seed:             0,
	}
}

// SimStatistics holds summary statistics of the terminal value distribution.
type SimStatistics struct {
	Mean     float64
	StdDev   float64
	Skewness float64
	Kurtosis float64 // excess kurtosis
	Min      float64
	Max      float64
	Median   float64
}

// SimulationResult is the output of a Monte Carlo run.
type SimulationResult struct {
	// TerminalValues holds the simulated portfolio value at horizon for each path.
	TerminalValues []float64
	// PortfolioReturns holds the per-path portfolio return (as a fraction).
	PortfolioReturns []float64
	// Statistics summarises the terminal value distribution.
	Statistics SimStatistics
	// Config records the configuration used.
	Config SimConfig
	// InitialValue is the sum of all position current values.
	InitialValue float64
}

// ---------- Errors ----------

var (
	ErrNoPositions       = errors.New("risk: no positions provided")
	ErrInvalidPaths      = errors.New("risk: NumPaths must be >= 1")
	ErrInvalidHorizon    = errors.New("risk: HorizonDays must be >= 1")
	ErrInvalidVolatility = errors.New("risk: all positions must have positive volatility")
	ErrCholeskyFailed    = errors.New("risk: Cholesky decomposition failed (matrix not positive definite)")
)

// ---------- Monte Carlo Engine ----------

// RunMonteCarlo simulates correlated price paths for a portfolio.
//
// It uses the correlation matrix from the correlation modeler (via Cholesky
// decomposition) to produce correlated Brownian increments, then evolves
// each position via GBM (or Student-t) to produce terminal values.
//
// If corrModel is nil, positions are assumed independent (identity correlation).
func RunMonteCarlo(positions []Position, cfg SimConfig, corrModel *CorrelationModel) (*SimulationResult, error) {
	n := len(positions)
	if n == 0 {
		return nil, ErrNoPositions
	}
	if cfg.NumPaths < 1 {
		return nil, ErrInvalidPaths
	}
	if cfg.HorizonDays < 1 {
		return nil, ErrInvalidHorizon
	}
	for i := range positions {
		if positions[i].Volatility <= 0 {
			return nil, ErrInvalidVolatility
		}
	}

	// Validate or default distribution params.
	if cfg.Distribution == DistStudentT && cfg.DegreesOfFreedom <= 2 {
		cfg.DegreesOfFreedom = 5.0
	}

	// Total portfolio value.
	totalValue := 0.0
	for _, p := range positions {
		totalValue += p.CurrentValue
	}
	if totalValue <= 0 {
		totalValue = 1.0 // avoid division by zero
	}

	// Cholesky factor L such that L * L^T = correlation matrix.
	L, err := choleskyFactor(n, corrModel)
	if err != nil {
		return nil, err
	}

	// Pre-compute per-asset drift and diffusion.
	dt := 1.0 / 252.0 // one trading day
	sqrtDt := math.Sqrt(dt)

	drifts := make([]float64, n)
	diffusions := make([]float64, n)
	for i := 0; i < n; i++ {
		mu := positions[i].ExpectedReturn
		sigma := positions[i].Volatility
		drifts[i] = (mu - 0.5*sigma*sigma) * dt
		diffusions[i] = sigma * sqrtDt
	}

	// Run simulations, parallelized across available cores.
	terminalValues := make([]float64, cfg.NumPaths)
	portfolioReturns := make([]float64, cfg.NumPaths)

	// Determine parallelism: chunk paths across goroutines.
	numWorkers := 4
	if cfg.NumPaths < numWorkers {
		numWorkers = cfg.NumPaths
	}
	chunkSize := cfg.NumPaths / numWorkers

	var wg sync.WaitGroup
	for w := 0; w < numWorkers; w++ {
		start := w * chunkSize
		end := start + chunkSize
		if w == numWorkers-1 {
			end = cfg.NumPaths // last worker takes remainder
		}

		wg.Add(1)
		go func(start, end int, workerSeed int64) {
			defer wg.Done()

			// Each worker gets its own RNG for thread safety.
			var rng *rand.Rand
			if cfg.Seed != 0 {
				rng = rand.New(rand.NewSource(cfg.Seed + workerSeed))
			} else {
				rng = rand.New(rand.NewSource(rand.Int63()))
			}

			// Scratch space for correlated normals (per day).
			zIndep := make([]float64, n)
			zCorr := make([]float64, n)

			for path := start; path < end; path++ {
				// Accumulate log returns per asset.
				logReturnSums := make([]float64, n)

				for d := 0; d < cfg.HorizonDays; d++ {
					// Generate independent innovations.
					for i := 0; i < n; i++ {
						z := rng.NormFloat64()
						if cfg.Distribution == DistStudentT {
							z = studentT(rng, cfg.DegreesOfFreedom)
						}
						zIndep[i] = z
					}

					// Correlate via Cholesky: zCorr = L * zIndep
					for i := 0; i < n; i++ {
						var s float64
						for j := 0; j <= i; j++ {
							s += L[i][j] * zIndep[j]
						}
						zCorr[i] = s
					}

					// Apply GBM step.
					for i := 0; i < n; i++ {
						logReturnSums[i] += drifts[i] + diffusions[i]*zCorr[i]
					}
				}

				// Terminal portfolio value.
				portfolioValue := 0.0
				for i := 0; i < n; i++ {
					assetTerminal := positions[i].CurrentValue * math.Exp(logReturnSums[i])
					portfolioValue += assetTerminal
				}

				terminalValues[path] = portfolioValue
				portfolioReturns[path] = (portfolioValue - totalValue) / totalValue
			}
		}(start, end, int64(w)*1000)
	}
	wg.Wait()

	// Compute statistics.
	stats := computeSimStats(terminalValues)

	return &SimulationResult{
		TerminalValues:   terminalValues,
		PortfolioReturns: portfolioReturns,
		Statistics:       stats,
		Config:           cfg,
		InitialValue:     totalValue,
	}, nil
}

// ---------- Cholesky decomposition ----------

// choleskyFactor returns the lower-triangular Cholesky factor of the
// correlation matrix. If corrModel is nil, returns the identity (no correlation).
func choleskyFactor(n int, corrModel *CorrelationModel) ([][]float64, error) {
	if corrModel == nil || len(corrModel.Matrix) != n {
		// Identity correlation.
		L := makeMatrix(n, n)
		for i := 0; i < n; i++ {
			L[i][i] = 1.0
		}
		return L, nil
	}

	C := corrModel.Matrix
	L := makeMatrix(n, n)

	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			var sum float64
			for k := 0; k < j; k++ {
				sum += L[i][k] * L[j][k]
			}
			if i == j {
				val := C[i][i] - sum
				if val < 0 {
					// Slightly negative due to numerical issues; clamp.
					if val > -1e-8 {
						val = 1e-12
					} else {
						return nil, ErrCholeskyFailed
					}
				}
				L[i][j] = math.Sqrt(val)
			} else {
				if L[j][j] < 1e-15 {
					L[i][j] = 0
				} else {
					L[i][j] = (C[i][j] - sum) / L[j][j]
				}
			}
		}
	}

	return L, nil
}

// ---------- Student-t sampling ----------

// studentT generates a sample from a Student-t distribution with nu degrees
// of freedom using the ratio of a normal to sqrt(chi-squared/nu).
func studentT(rng *rand.Rand, nu float64) float64 {
	// Z ~ N(0,1), V ~ chi-squared(nu) => Z / sqrt(V/nu) ~ t(nu)
	z := rng.NormFloat64()
	// chi-squared(nu) = sum of nu independent N(0,1)^2
	// For efficiency, use gamma distribution: chi2(nu) ~ Gamma(nu/2, 2)
	v := gammaVariate(rng, nu/2.0, 2.0)
	if v <= 0 {
		return z
	}
	return z / math.Sqrt(v/nu)
}

// gammaVariate generates a Gamma(alpha, beta) random variate using Marsaglia
// and Tsang's method for alpha >= 1, with Ahrens-Dieter for alpha < 1.
func gammaVariate(rng *rand.Rand, alpha, beta float64) float64 {
	if alpha < 1.0 {
		// Gamma(alpha) = Gamma(alpha+1) * U^(1/alpha) where U ~ Uniform(0,1)
		u := rng.Float64()
		return gammaVariate(rng, alpha+1.0, beta) * math.Pow(u, 1.0/alpha)
	}

	// Marsaglia and Tsang's method for alpha >= 1.
	d := alpha - 1.0/3.0
	c := 1.0 / math.Sqrt(9.0*d)

	for {
		var x, v float64
		for {
			x = rng.NormFloat64()
			v = 1.0 + c*x
			if v > 0 {
				break
			}
		}
		v = v * v * v
		u := rng.Float64()

		if u < 1.0-0.0331*(x*x)*(x*x) {
			return d * v * beta
		}
		if math.Log(u) < 0.5*x*x+d*(1.0-v+math.Log(v)) {
			return d * v * beta
		}
	}
}

// ---------- Statistics helpers ----------

func computeSimStats(values []float64) SimStatistics {
	n := len(values)
	if n == 0 {
		return SimStatistics{}
	}

	// Mean
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)

	// Variance, skewness, kurtosis in single pass
	var m2, m3, m4 float64
	minV := values[0]
	maxV := values[0]
	for _, v := range values {
		d := v - mean
		m2 += d * d
		m3 += d * d * d
		m4 += d * d * d * d
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}

	variance := m2 / float64(n-1)
	if n < 2 {
		variance = 0
	}
	stdDev := math.Sqrt(variance)

	var skew, kurt float64
	if stdDev > 1e-15 && n >= 3 {
		skew = (m3 / float64(n)) / (stdDev * stdDev * stdDev)
	}
	if stdDev > 1e-15 && n >= 4 {
		kurt = (m4/float64(n))/(variance*variance) - 3.0
	}

	// Median
	sorted := make([]float64, n)
	copy(sorted, values)
	sort.Float64s(sorted)
	var median float64
	if n%2 == 0 {
		median = (sorted[n/2-1] + sorted[n/2]) / 2.0
	} else {
		median = sorted[n/2]
	}

	return SimStatistics{
		Mean:     mean,
		StdDev:   stdDev,
		Skewness: skew,
		Kurtosis: kurt,
		Min:      minV,
		Max:      maxV,
		Median:   median,
	}
}
