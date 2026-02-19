package risk

import (
	"math"
	"math/rand"
	"testing"
)

// ---------- Monte Carlo Engine tests ----------

func TestMonteCarloEngine_Basic(t *testing.T) {
	positions := []Position{
		{Symbol: "AAPL", Weight: 0.4, ExpectedReturn: 0.10, Volatility: 0.25, CurrentValue: 40000},
		{Symbol: "MSFT", Weight: 0.3, ExpectedReturn: 0.08, Volatility: 0.20, CurrentValue: 30000},
		{Symbol: "GOOG", Weight: 0.3, ExpectedReturn: 0.12, Volatility: 0.30, CurrentValue: 30000},
	}
	cfg := SimConfig{
		NumPaths:    5000,
		HorizonDays: 21,
		Distribution: DistGBM,
		Seed:         42,
	}

	result, err := RunMonteCarlo(positions, cfg, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.TerminalValues) != cfg.NumPaths {
		t.Errorf("expected %d terminal values, got %d", cfg.NumPaths, len(result.TerminalValues))
	}
	if len(result.PortfolioReturns) != cfg.NumPaths {
		t.Errorf("expected %d portfolio returns, got %d", cfg.NumPaths, len(result.PortfolioReturns))
	}

	// Initial value should be sum of positions.
	expectedInitial := 100000.0
	if !approxEqual(result.InitialValue, expectedInitial, 0.01) {
		t.Errorf("InitialValue = %f, want %f", result.InitialValue, expectedInitial)
	}

	// Mean terminal value should be near initial value (21 day horizon, drift is small).
	if result.Statistics.Mean < 90000 || result.Statistics.Mean > 115000 {
		t.Errorf("mean terminal value = %f, unreasonable range", result.Statistics.Mean)
	}

	// Std dev should be positive.
	if result.Statistics.StdDev <= 0 {
		t.Error("StdDev should be positive")
	}

	// Min should be less than max.
	if result.Statistics.Min >= result.Statistics.Max {
		t.Error("Min should be less than Max")
	}
}

func TestMonteCarloEngine_Reproducibility(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, ExpectedReturn: 0.08, Volatility: 0.20, CurrentValue: 50000},
		{Symbol: "B", Weight: 0.5, ExpectedReturn: 0.06, Volatility: 0.15, CurrentValue: 50000},
	}
	cfg := SimConfig{
		NumPaths:    1000,
		HorizonDays: 10,
		Distribution: DistGBM,
		Seed:         12345,
	}

	r1, err := RunMonteCarlo(positions, cfg, nil)
	if err != nil {
		t.Fatalf("run 1 error: %v", err)
	}
	r2, err := RunMonteCarlo(positions, cfg, nil)
	if err != nil {
		t.Fatalf("run 2 error: %v", err)
	}

	// Same seed should produce identical results.
	for i := 0; i < len(r1.TerminalValues); i++ {
		if r1.TerminalValues[i] != r2.TerminalValues[i] {
			t.Errorf("path %d differs: %f vs %f", i, r1.TerminalValues[i], r2.TerminalValues[i])
			break
		}
	}
}

func TestMonteCarloEngine_WithCorrelationModel(t *testing.T) {
	// Create 3 correlated assets.
	series := generateCorrelatedReturns(3, 300, 0.6, 99)
	corrModel, err := EWMACorrelation(series, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("EWMA error: %v", err)
	}

	positions := []Position{
		{Symbol: "A", Weight: 0.4, ExpectedReturn: 0.10, Volatility: 0.25, CurrentValue: 40000},
		{Symbol: "B", Weight: 0.3, ExpectedReturn: 0.08, Volatility: 0.20, CurrentValue: 30000},
		{Symbol: "C", Weight: 0.3, ExpectedReturn: 0.12, Volatility: 0.30, CurrentValue: 30000},
	}
	cfg := SimConfig{
		NumPaths:    5000,
		HorizonDays: 21,
		Distribution: DistGBM,
		Seed:         42,
	}

	result, err := RunMonteCarlo(positions, cfg, corrModel)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should still produce valid results.
	if len(result.TerminalValues) != 5000 {
		t.Errorf("expected 5000 paths, got %d", len(result.TerminalValues))
	}
	if result.Statistics.StdDev <= 0 {
		t.Error("StdDev should be positive with correlated model")
	}
}

func TestMonteCarloEngine_StudentT_FatterTails(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, ExpectedReturn: 0.08, Volatility: 0.20, CurrentValue: 50000},
		{Symbol: "B", Weight: 0.5, ExpectedReturn: 0.06, Volatility: 0.15, CurrentValue: 50000},
	}

	cfgGBM := SimConfig{
		NumPaths:    10000,
		HorizonDays: 21,
		Distribution: DistGBM,
		Seed:         42,
	}
	cfgT := SimConfig{
		NumPaths:         10000,
		HorizonDays:      21,
		Distribution:     DistStudentT,
		DegreesOfFreedom: 4.0,
		Seed:             42,
	}

	resultGBM, err := RunMonteCarlo(positions, cfgGBM, nil)
	if err != nil {
		t.Fatalf("GBM error: %v", err)
	}
	resultT, err := RunMonteCarlo(positions, cfgT, nil)
	if err != nil {
		t.Fatalf("Student-t error: %v", err)
	}

	// Student-t should have higher kurtosis (fatter tails) than GBM.
	if resultT.Statistics.Kurtosis <= resultGBM.Statistics.Kurtosis {
		t.Logf("GBM kurtosis: %f, Student-t kurtosis: %f", resultGBM.Statistics.Kurtosis, resultT.Statistics.Kurtosis)
		// This is a statistical test; allow some tolerance.
		// With 10K paths and df=4, Student-t should reliably show higher kurtosis.
		t.Errorf("Student-t distribution should show fatter tails (higher kurtosis) than GBM")
	}
}

func TestMonteCarloEngine_GBM_AnalyticalMatch(t *testing.T) {
	// For a single asset with known parameters, the GBM terminal value should
	// have E[S_T] = S_0 * exp(mu * T). With 10K paths this should be within 2%.
	pos := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 100000},
	}
	cfg := SimConfig{
		NumPaths:    10000,
		HorizonDays: 252, // 1 year
		Distribution: DistGBM,
		Seed:         7,
	}

	result, err := RunMonteCarlo(pos, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	// E[S_T] = S_0 * exp(mu * T) = 100000 * exp(0.10 * 1) = 110517.09
	expectedMean := 100000.0 * math.Exp(0.10*1.0)
	tolerance := expectedMean * 0.02 // 2% tolerance

	if math.Abs(result.Statistics.Mean-expectedMean) > tolerance {
		t.Errorf("mean terminal value = %f, expected ~%f (within 2%%)", result.Statistics.Mean, expectedMean)
	}
}

func TestMonteCarloEngine_LargePortfolio(t *testing.T) {
	// 50 positions, 10K paths should complete reasonably.
	n := 50
	positions := make([]Position, n)
	for i := 0; i < n; i++ {
		positions[i] = Position{
			Symbol:         assetName(i),
			Weight:         1.0 / float64(n),
			ExpectedReturn: 0.08 + float64(i)*0.001,
			Volatility:     0.15 + float64(i)*0.002,
			CurrentValue:   10000,
		}
	}
	cfg := SimConfig{
		NumPaths:    10000,
		HorizonDays: 21,
		Distribution: DistGBM,
		Seed:         99,
	}

	result, err := RunMonteCarlo(positions, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result.TerminalValues) != 10000 {
		t.Errorf("expected 10000 paths, got %d", len(result.TerminalValues))
	}
	if result.Statistics.StdDev <= 0 {
		t.Error("StdDev should be positive for 50-asset portfolio")
	}
}

func TestMonteCarloEngine_EdgeCase_SinglePath(t *testing.T) {
	pos := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.05, Volatility: 0.10, CurrentValue: 10000},
	}
	cfg := SimConfig{
		NumPaths:    1,
		HorizonDays: 1,
		Distribution: DistGBM,
		Seed:         1,
	}
	result, err := RunMonteCarlo(pos, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result.TerminalValues) != 1 {
		t.Errorf("expected 1 path, got %d", len(result.TerminalValues))
	}
}

func TestMonteCarloEngine_EdgeCase_SingleDay(t *testing.T) {
	pos := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.05, Volatility: 0.10, CurrentValue: 10000},
	}
	cfg := SimConfig{
		NumPaths:    1000,
		HorizonDays: 1,
		Distribution: DistGBM,
		Seed:         42,
	}
	result, err := RunMonteCarlo(pos, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(result.TerminalValues) != 1000 {
		t.Errorf("expected 1000 paths, got %d", len(result.TerminalValues))
	}
}

func TestMonteCarloEngine_Errors(t *testing.T) {
	tests := []struct {
		name      string
		positions []Position
		cfg       SimConfig
		wantErr   error
	}{
		{
			name:      "no positions",
			positions: nil,
			cfg:       DefaultSimConfig(),
			wantErr:   ErrNoPositions,
		},
		{
			name:      "zero paths",
			positions: []Position{{Symbol: "X", Weight: 1, ExpectedReturn: 0.05, Volatility: 0.1, CurrentValue: 1000}},
			cfg:       SimConfig{NumPaths: 0, HorizonDays: 1},
			wantErr:   ErrInvalidPaths,
		},
		{
			name:      "zero horizon",
			positions: []Position{{Symbol: "X", Weight: 1, ExpectedReturn: 0.05, Volatility: 0.1, CurrentValue: 1000}},
			cfg:       SimConfig{NumPaths: 100, HorizonDays: 0},
			wantErr:   ErrInvalidHorizon,
		},
		{
			name:      "zero volatility",
			positions: []Position{{Symbol: "X", Weight: 1, ExpectedReturn: 0.05, Volatility: 0, CurrentValue: 1000}},
			cfg:       SimConfig{NumPaths: 100, HorizonDays: 1},
			wantErr:   ErrInvalidVolatility,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := RunMonteCarlo(tt.positions, tt.cfg, nil)
			if err != tt.wantErr {
				t.Errorf("expected error %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestStudentT_Distribution(t *testing.T) {
	// Verify Student-t sampling has heavier tails than normal.
	// Generate 100K samples and check excess kurtosis.
	rng := newSeededRng(42)
	const N = 100000
	samples := make([]float64, N)
	for i := 0; i < N; i++ {
		samples[i] = studentT(rng, 5.0)
	}

	// Theoretical excess kurtosis of t(5) = 6/(5-4) = 6.
	// We expect empirical kurtosis to be > 3 (way above normal's 0).
	stats := computeSimStats(samples)
	if stats.Kurtosis < 2.0 {
		t.Errorf("Student-t(5) kurtosis = %f, expected >> 0 (theoretical = 6)", stats.Kurtosis)
	}
}

func TestCholeskyFactor_NilModel(t *testing.T) {
	L, err := choleskyFactor(3, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	// Should be identity.
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1.0
			}
			if !approxEqual(L[i][j], want, 1e-10) {
				t.Errorf("L[%d][%d] = %f, want %f", i, j, L[i][j], want)
			}
		}
	}
}

func TestCholeskyFactor_ValidCorrelation(t *testing.T) {
	// Build a valid 3x3 correlation matrix and verify L*L^T reconstructs it.
	corrMatrix := [][]float64{
		{1.0, 0.5, 0.3},
		{0.5, 1.0, 0.4},
		{0.3, 0.4, 1.0},
	}
	model := &CorrelationModel{Matrix: corrMatrix}

	L, err := choleskyFactor(3, model)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	// Reconstruct: R = L * L^T
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			var s float64
			for k := 0; k < 3; k++ {
				s += L[i][k] * L[j][k]
			}
			if !approxEqual(s, corrMatrix[i][j], 1e-8) {
				t.Errorf("L*L^T[%d][%d] = %f, want %f", i, j, s, corrMatrix[i][j])
			}
		}
	}
}

// newSeededRng creates a deterministic RNG. Used in distribution tests.
func newSeededRng(seed int64) *rand.Rand {
	return rand.New(rand.NewSource(seed))
}
