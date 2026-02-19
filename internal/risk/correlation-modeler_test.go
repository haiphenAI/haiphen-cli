package risk

import (
	"math"
	"math/rand"
	"testing"
)

// ---------- helpers ----------

const tol = 1e-6

func approxEqual(a, b, eps float64) bool {
	return math.Abs(a-b) < eps
}

// matrixApproxIdentity checks if m is close to the identity matrix.
func matrixApproxIdentity(m [][]float64, eps float64) bool {
	n := len(m)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			want := 0.0
			if i == j {
				want = 1.0
			}
			if math.Abs(m[i][j]-want) > eps {
				return false
			}
		}
	}
	return true
}

// generateCorrelatedReturns creates n assets with pairwise correlation ~rho.
func generateCorrelatedReturns(n, T int, rho float64, seed int64) []ReturnSeries {
	rng := rand.New(rand.NewSource(seed))
	// Generate one common factor and mix with idiosyncratic noise.
	common := make([]float64, T)
	for t := 0; t < T; t++ {
		common[t] = rng.NormFloat64() * 0.01
	}
	w := math.Sqrt(rho)   // common factor loading
	wn := math.Sqrt(1 - rho) // idiosyncratic loading

	series := make([]ReturnSeries, n)
	for i := 0; i < n; i++ {
		r := make([]float64, T)
		for t := 0; t < T; t++ {
			r[t] = w*common[t] + wn*rng.NormFloat64()*0.01
		}
		series[i] = ReturnSeries{
			Asset:   assetName(i),
			Returns: r,
		}
	}
	return series
}

func assetName(i int) string {
	names := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"}
	if i < len(names) {
		return names[i]
	}
	return "X" + string(rune('0'+i%10))
}

// ---------- EWMA tests ----------

func TestEWMA_TwoAssets_HandCalculated(t *testing.T) {
	// Two assets, 4 observations.  Lambda = 0.5 for easy hand calculation.
	s1 := ReturnSeries{Asset: "A", Returns: []float64{0.01, -0.02, 0.03, -0.01}}
	s2 := ReturnSeries{Asset: "B", Returns: []float64{0.02, -0.01, 0.01, 0.02}}
	cfg := EWMAConfig{Lambda: 0.5}

	model, err := EWMACorrelation([]ReturnSeries{s1, s2}, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.Method != "ewma" {
		t.Errorf("Method = %q, want ewma", model.Method)
	}

	// Matrix should be 2x2 with diag = 1.
	if len(model.Matrix) != 2 || len(model.Matrix[0]) != 2 {
		t.Fatalf("matrix size = %dx%d, want 2x2", len(model.Matrix), len(model.Matrix[0]))
	}
	if !approxEqual(model.Matrix[0][0], 1.0, tol) {
		t.Errorf("Matrix[0][0] = %f, want 1.0", model.Matrix[0][0])
	}
	if !approxEqual(model.Matrix[1][1], 1.0, tol) {
		t.Errorf("Matrix[1][1] = %f, want 1.0", model.Matrix[1][1])
	}
	// Off-diagonal should be symmetric.
	if !approxEqual(model.Matrix[0][1], model.Matrix[1][0], tol) {
		t.Errorf("off-diagonal not symmetric: [0][1]=%f, [1][0]=%f", model.Matrix[0][1], model.Matrix[1][0])
	}
	// Off-diagonal should be in [-1, 1].
	if model.Matrix[0][1] < -1-tol || model.Matrix[0][1] > 1+tol {
		t.Errorf("off-diagonal out of range: %f", model.Matrix[0][1])
	}

	// Hand-verify the EWMA covariance recursion (lambda=0.5).
	// S_0 = r0*r0^T:
	//   S11 = 0.01*0.01 = 0.0001
	//   S12 = 0.01*0.02 = 0.0002
	//   S22 = 0.02*0.02 = 0.0004
	// t=1: S = 0.5*S + 0.5*r1*r1^T
	//   S11 = 0.5*0.0001 + 0.5*0.0004 = 0.00025
	//   S12 = 0.5*0.0002 + 0.5*0.0002 = 0.0002
	//   S22 = 0.5*0.0004 + 0.5*0.0001 = 0.00025
	// t=2: S = 0.5*S + 0.5*r2*r2^T
	//   S11 = 0.5*0.00025 + 0.5*0.0009 = 0.000575
	//   S12 = 0.5*0.0002  + 0.5*0.0003 = 0.00025
	//   S22 = 0.5*0.00025 + 0.5*0.0001 = 0.000175
	// t=3: S = 0.5*S + 0.5*r3*r3^T
	//   S11 = 0.5*0.000575 + 0.5*0.0001 = 0.0003375
	//   S12 = 0.5*0.00025  + 0.5*(-0.0002) = 0.000025
	//   S22 = 0.5*0.000175 + 0.5*0.0004 = 0.0002875
	// corr = S12 / sqrt(S11*S22) = 0.000025 / sqrt(0.0003375*0.0002875)
	expectedS11 := 0.0003375
	expectedS12 := 0.000025
	expectedS22 := 0.0002875
	expectedCorr := expectedS12 / math.Sqrt(expectedS11*expectedS22)

	if !approxEqual(model.Matrix[0][1], expectedCorr, 1e-4) {
		t.Errorf("off-diagonal correlation = %f, expected ~%f", model.Matrix[0][1], expectedCorr)
	}

	// HalfLife for lambda=0.5: -ln2/ln(0.5) = 1
	if model.HalfLife != 1 {
		t.Errorf("HalfLife = %d, want 1", model.HalfLife)
	}
}

func TestEWMA_DefaultLambda(t *testing.T) {
	s := generateCorrelatedReturns(3, 300, 0.5, 42)
	cfg := DefaultEWMAConfig()
	model, err := EWMACorrelation(s, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Lambda != 0.94 {
		t.Errorf("default lambda = %f, want 0.94", cfg.Lambda)
	}
	// HalfLife for 0.94: -ln2/ln(0.94) ~ 11
	if model.HalfLife < 10 || model.HalfLife > 12 {
		t.Errorf("HalfLife = %d, expected ~11", model.HalfLife)
	}
}

func TestEWMA_SingleAsset(t *testing.T) {
	s := []ReturnSeries{{Asset: "ONLY", Returns: []float64{0.01, -0.01, 0.02}}}
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(model.Matrix) != 1 || model.Matrix[0][0] != 1.0 {
		t.Errorf("single asset matrix should be [[1.0]], got %v", model.Matrix)
	}
	if model.Regime != "normal" {
		t.Errorf("single asset regime = %q, want normal", model.Regime)
	}
}

func TestEWMA_PSD_50Assets(t *testing.T) {
	s := generateCorrelatedReturns(50, 300, 0.3, 99)
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !IsPSD(model.Matrix, 1e-7) {
		t.Error("EWMA correlation matrix is not PSD for 50 assets")
	}
	// Diagonal should all be 1.
	for i := 0; i < 50; i++ {
		if !approxEqual(model.Matrix[i][i], 1.0, tol) {
			t.Errorf("Matrix[%d][%d] = %f, want 1.0", i, i, model.Matrix[i][i])
			break
		}
	}
	// Should be symmetric.
	for i := 0; i < 50; i++ {
		for j := i + 1; j < 50; j++ {
			if !approxEqual(model.Matrix[i][j], model.Matrix[j][i], tol) {
				t.Errorf("not symmetric at [%d][%d]", i, j)
			}
		}
	}

	if model.ConditionNumber <= 0 {
		t.Errorf("condition number should be positive, got %f", model.ConditionNumber)
	}
	if len(model.Eigenvalues) != 50 {
		t.Errorf("eigenvalue count = %d, want 50", len(model.Eigenvalues))
	}
}

func TestEWMA_UncorrelatedData(t *testing.T) {
	// Generate truly independent returns.
	rng := rand.New(rand.NewSource(123))
	n := 5
	T := 500
	series := make([]ReturnSeries, n)
	for i := 0; i < n; i++ {
		r := make([]float64, T)
		for t := 0; t < T; t++ {
			r[t] = rng.NormFloat64() * 0.01
		}
		series[i] = ReturnSeries{Asset: assetName(i), Returns: r}
	}

	model, err := EWMACorrelation(series, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Off-diagonal correlations should be close to zero.
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if math.Abs(model.Matrix[i][j]) > 0.3 {
				t.Errorf("uncorrelated data: Matrix[%d][%d] = %f, expected near 0", i, j, model.Matrix[i][j])
			}
		}
	}
}

func TestEWMA_ZeroReturns(t *testing.T) {
	// All-zero returns.
	s := []ReturnSeries{
		{Asset: "A", Returns: []float64{0, 0, 0, 0}},
		{Asset: "B", Returns: []float64{0, 0, 0, 0}},
	}
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Diagonal should be 1 (correlation definition).
	if !approxEqual(model.Matrix[0][0], 1.0, tol) {
		t.Errorf("Matrix[0][0] = %f, want 1.0", model.Matrix[0][0])
	}
}

// ---------- PSD check / correction tests ----------

func TestPSD_KnownNonPSD(t *testing.T) {
	// Construct a non-PSD "correlation" matrix.
	nonPSD := [][]float64{
		{1.0, 0.9, 0.9},
		{0.9, 1.0, -0.9},
		{0.9, -0.9, 1.0},
	}
	if IsPSD(nonPSD, 1e-10) {
		t.Error("matrix should NOT be PSD")
	}

	fixed := ensurePSD(nonPSD, 3)
	if !IsPSD(fixed, 1e-6) {
		t.Error("ensurePSD did not produce a PSD matrix")
	}

	// Diagonal should be 1.
	for i := 0; i < 3; i++ {
		if !approxEqual(fixed[i][i], 1.0, 1e-4) {
			t.Errorf("fixed[%d][%d] = %f, want 1.0", i, i, fixed[i][i])
		}
	}
	// Should be symmetric.
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 3; j++ {
			if !approxEqual(fixed[i][j], fixed[j][i], 1e-4) {
				t.Errorf("not symmetric at [%d][%d]", i, j)
			}
		}
	}
}

func TestPSD_AlreadyPSD(t *testing.T) {
	identity := [][]float64{
		{1, 0, 0},
		{0, 1, 0},
		{0, 0, 1},
	}
	result := ensurePSD(identity, 3)
	if !matrixApproxIdentity(result, 1e-6) {
		t.Error("ensurePSD changed an already-PSD identity matrix")
	}
}

// ---------- Regime detection tests ----------

func TestRegimeDetection_Crisis(t *testing.T) {
	// Highly correlated returns -> crisis.
	s := generateCorrelatedReturns(5, 300, 0.95, 7)
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.Regime != "crisis" {
		t.Errorf("Regime = %q, expected crisis (high correlation data)", model.Regime)
	}
}

func TestRegimeDetection_Normal(t *testing.T) {
	// Near-independent returns -> normal.
	s := generateCorrelatedReturns(5, 500, 0.02, 11)
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.Regime != "normal" {
		t.Errorf("Regime = %q, expected normal (low correlation data)", model.Regime)
	}
}

// ---------- DCC-GARCH tests ----------

func TestDCCGARCH_Basic(t *testing.T) {
	s := generateCorrelatedReturns(3, 300, 0.5, 55)
	model, err := DCCGARCHCorrelation(s, DefaultDCCConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.Method != "dcc-garch" {
		t.Errorf("Method = %q, want dcc-garch", model.Method)
	}
	n := len(model.Matrix)
	if n != 3 {
		t.Fatalf("matrix size = %d, want 3", n)
	}
	for i := 0; i < n; i++ {
		if !approxEqual(model.Matrix[i][i], 1.0, tol) {
			t.Errorf("Matrix[%d][%d] = %f, want 1.0", i, i, model.Matrix[i][i])
		}
	}
	if !IsPSD(model.Matrix, 1e-7) {
		t.Error("DCC-GARCH matrix not PSD")
	}
}

func TestDCCGARCH_MeanReversion(t *testing.T) {
	// Feed two regimes: first half high correlation, second half low.
	// DCC-GARCH's persistence (beta=0.93) should mean the final correlation
	// is pulled back toward unconditional, demonstrating mean-reversion.
	rng := rand.New(rand.NewSource(77))
	T := 500
	common := make([]float64, T)
	for t := 0; t < T; t++ {
		common[t] = rng.NormFloat64() * 0.01
	}

	r1 := make([]float64, T)
	r2 := make([]float64, T)
	for t := 0; t < T/2; t++ {
		// First half: strongly correlated.
		r1[t] = 0.95*common[t] + 0.05*rng.NormFloat64()*0.01
		r2[t] = 0.95*common[t] + 0.05*rng.NormFloat64()*0.01
	}
	for t := T / 2; t < T; t++ {
		// Second half: uncorrelated.
		r1[t] = rng.NormFloat64() * 0.01
		r2[t] = rng.NormFloat64() * 0.01
	}

	s := []ReturnSeries{
		{Asset: "A", Returns: r1},
		{Asset: "B", Returns: r2},
	}

	model, err := DCCGARCHCorrelation(s, DefaultDCCConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The final correlation should be moderate (pulled from the high first half
	// toward the low second half), not near 1.0.
	corr := math.Abs(model.Matrix[0][1])
	if corr > 0.9 {
		t.Errorf("DCC-GARCH final correlation = %f, expected mean-reversion (< 0.9)", corr)
	}
}

func TestDCCGARCH_SingleAsset(t *testing.T) {
	s := []ReturnSeries{{Asset: "ONLY", Returns: []float64{0.01, -0.02, 0.03, -0.01, 0.02}}}
	model, err := DCCGARCHCorrelation(s, DefaultDCCConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(model.Matrix) != 1 || model.Matrix[0][0] != 1.0 {
		t.Errorf("single asset matrix should be [[1.0]], got %v", model.Matrix)
	}
}

// ---------- Error handling tests ----------

func TestEWMA_NoAssets(t *testing.T) {
	_, err := EWMACorrelation(nil, DefaultEWMAConfig())
	if err != ErrNoAssets {
		t.Errorf("expected ErrNoAssets, got %v", err)
	}
}

func TestEWMA_MismatchedLengths(t *testing.T) {
	s := []ReturnSeries{
		{Asset: "A", Returns: []float64{0.01, 0.02}},
		{Asset: "B", Returns: []float64{0.01}},
	}
	_, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != ErrMismatchedLengths {
		t.Errorf("expected ErrMismatchedLengths, got %v", err)
	}
}

func TestEWMA_TooFewObs(t *testing.T) {
	s := []ReturnSeries{
		{Asset: "A", Returns: []float64{0.01}},
	}
	_, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != ErrTooFewObs {
		t.Errorf("expected ErrTooFewObs, got %v", err)
	}
}

func TestDCCGARCH_NoAssets(t *testing.T) {
	_, err := DCCGARCHCorrelation(nil, DefaultDCCConfig())
	if err != ErrNoAssets {
		t.Errorf("expected ErrNoAssets, got %v", err)
	}
}

func TestDCCGARCH_MismatchedLengths(t *testing.T) {
	s := []ReturnSeries{
		{Asset: "A", Returns: []float64{0.01, 0.02, 0.03}},
		{Asset: "B", Returns: []float64{0.01, 0.02}},
	}
	_, err := DCCGARCHCorrelation(s, DefaultDCCConfig())
	if err != ErrMismatchedLengths {
		t.Errorf("expected ErrMismatchedLengths, got %v", err)
	}
}

// ---------- Eigenvalue tests ----------

func TestEigenvalues_Identity(t *testing.T) {
	identity := [][]float64{
		{1, 0, 0},
		{0, 1, 0},
		{0, 0, 1},
	}
	evals := eigenvalues(identity, 3)
	for i, ev := range evals {
		if !approxEqual(ev, 1.0, 1e-8) {
			t.Errorf("eigenvalue[%d] = %f, want 1.0", i, ev)
		}
	}
}

func TestEigenvalues_KnownMatrix(t *testing.T) {
	// [ 2  1 ]
	// [ 1  2 ]
	// Eigenvalues: 3, 1
	m := [][]float64{
		{2, 1},
		{1, 2},
	}
	evals := eigenvalues(m, 2)
	if !approxEqual(evals[0], 3.0, 1e-6) {
		t.Errorf("max eigenvalue = %f, want 3.0", evals[0])
	}
	if !approxEqual(evals[1], 1.0, 1e-6) {
		t.Errorf("min eigenvalue = %f, want 1.0", evals[1])
	}
}

func TestConditionNumber(t *testing.T) {
	s := generateCorrelatedReturns(5, 300, 0.3, 42)
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if model.ConditionNumber < 1.0 {
		t.Errorf("condition number = %f, should be >= 1.0", model.ConditionNumber)
	}
	// Verify manually.
	maxEV := model.Eigenvalues[0]
	minEV := model.Eigenvalues[len(model.Eigenvalues)-1]
	expected := maxEV / minEV
	if !approxEqual(model.ConditionNumber, expected, 1e-4) {
		t.Errorf("condition number = %f, expected %f", model.ConditionNumber, expected)
	}
}

// ---------- Edge cases ----------

func TestEWMA_TwoAssets(t *testing.T) {
	s := []ReturnSeries{
		{Asset: "A", Returns: []float64{0.01, -0.01, 0.02, -0.02, 0.01}},
		{Asset: "B", Returns: []float64{-0.01, 0.01, -0.02, 0.02, -0.01}},
	}
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Perfectly anti-correlated → off-diagonal should be near -1.
	if model.Matrix[0][1] > -0.5 {
		t.Errorf("anti-correlated data: off-diagonal = %f, expected << 0", model.Matrix[0][1])
	}
}

func TestEWMA_InvalidLambda(t *testing.T) {
	s := generateCorrelatedReturns(2, 100, 0.5, 1)
	// Lambda 0 or negative should default to 0.94.
	model, err := EWMACorrelation(s, EWMAConfig{Lambda: 0})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// HalfLife for 0.94 is ~11.
	if model.HalfLife < 10 || model.HalfLife > 12 {
		t.Errorf("HalfLife = %d, expected ~11 (lambda should have defaulted to 0.94)", model.HalfLife)
	}
}

func TestEWMA_LargeMatrix_Symmetric(t *testing.T) {
	n := 20
	s := generateCorrelatedReturns(n, 300, 0.4, 33)
	model, err := EWMACorrelation(s, DefaultEWMAConfig())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if !approxEqual(model.Matrix[i][j], model.Matrix[j][i], 1e-10) {
				t.Fatalf("asymmetric at [%d][%d]: %f vs %f", i, j, model.Matrix[i][j], model.Matrix[j][i])
			}
		}
	}
}
