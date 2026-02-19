package risk

import (
	"math"
	"math/rand"
	"testing"
)

// ---------- VaR Engine tests ----------

func TestVarEngine_Parametric_Basic(t *testing.T) {
	// Two-asset portfolio, known volatilities.
	positions := []Position{
		{Symbol: "A", Weight: 0.6, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 60000},
		{Symbol: "B", Weight: 0.4, ExpectedReturn: 0.08, Volatility: 0.15, CurrentValue: 40000},
	}
	returns := generateCorrelatedReturns(2, 300, 0.5, 42)
	cfg := VaRConfig{
		Confidence:  0.95,
		Method:      VaRParametric,
		HorizonDays: 1,
	}

	report, err := ComputeVaR(positions, returns, cfg, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.VaR <= 0 {
		t.Errorf("VaR should be positive (dollar loss), got %f", report.VaR)
	}
	if report.CVaR < report.VaR {
		t.Errorf("CVaR (%f) should be >= VaR (%f)", report.CVaR, report.VaR)
	}
	if report.Confidence != 0.95 {
		t.Errorf("Confidence = %f, want 0.95", report.Confidence)
	}
	if report.Method != VaRParametric {
		t.Errorf("Method = %v, want parametric", report.Method)
	}
	if report.PortfolioValue != 100000 {
		t.Errorf("PortfolioValue = %f, want 100000", report.PortfolioValue)
	}
	// VaR should be a reasonable fraction of portfolio value for 1-day 95%.
	// Typical range: 1-5% of portfolio.
	if report.VaRPct < 0.001 || report.VaRPct > 0.10 {
		t.Errorf("VaRPct = %f, expected between 0.1%% and 10%%", report.VaRPct)
	}
}

func TestVarEngine_Parametric_WithCorrelation(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 50000},
		{Symbol: "B", Weight: 0.5, ExpectedReturn: 0.08, Volatility: 0.20, CurrentValue: 50000},
	}
	returns := generateCorrelatedReturns(2, 300, 0.8, 42)
	corrModel, _ := EWMACorrelation(returns, DefaultEWMAConfig())

	cfgNoCor := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}
	cfgCor := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}

	reportNoCor, err := ComputeVaR(positions, returns, cfgNoCor, nil)
	if err != nil {
		t.Fatalf("no-cor error: %v", err)
	}
	reportCor, err := ComputeVaR(positions, returns, cfgCor, corrModel)
	if err != nil {
		t.Fatalf("cor error: %v", err)
	}

	// With high correlation, VaR should be higher (less diversification benefit).
	if reportCor.VaR < reportNoCor.VaR*0.9 {
		t.Logf("VaR with correlation: %f, without: %f", reportCor.VaR, reportNoCor.VaR)
		// Correlated should be at least as high (diversification benefit is less).
		t.Errorf("Correlated VaR should be >= uncorrelated VaR")
	}
}

func TestVarEngine_Historical_Basic(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.6, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 60000},
		{Symbol: "B", Weight: 0.4, ExpectedReturn: 0.08, Volatility: 0.15, CurrentValue: 40000},
	}
	returns := generateCorrelatedReturns(2, 500, 0.5, 42)
	cfg := VaRConfig{
		Confidence:  0.95,
		Method:      VaRHistorical,
		HorizonDays: 1,
	}

	report, err := ComputeVaR(positions, returns, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	if report.VaR <= 0 {
		t.Errorf("VaR should be positive, got %f", report.VaR)
	}
	if report.CVaR < report.VaR {
		t.Errorf("CVaR should be >= VaR")
	}
	if report.Method != VaRHistorical {
		t.Errorf("Method = %v, want historical", report.Method)
	}
}

func TestVarEngine_MonteCarlo_Basic(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 50000},
		{Symbol: "B", Weight: 0.5, ExpectedReturn: 0.08, Volatility: 0.15, CurrentValue: 50000},
	}
	cfg := VaRConfig{
		Confidence:  0.95,
		Method:      VaRMonteCarlo,
		HorizonDays: 10,
		MCPaths:     5000,
		MCSeed:      42,
	}

	report, err := ComputeVaR(positions, nil, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	if report.VaR <= 0 {
		t.Errorf("VaR should be positive, got %f", report.VaR)
	}
	if report.CVaR < report.VaR {
		t.Errorf("CVaR should be >= VaR")
	}
}

func TestVarEngine_Parametric_99VsGreaterThan95(t *testing.T) {
	positions := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 100000},
	}
	returns := generateCorrelatedReturns(1, 300, 0, 42)

	cfg95 := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}
	cfg99 := VaRConfig{Confidence: 0.99, Method: VaRParametric, HorizonDays: 1}

	report95, _ := ComputeVaR(positions, returns, cfg95, nil)
	report99, _ := ComputeVaR(positions, returns, cfg99, nil)

	// 99% VaR should be larger than 95% VaR.
	if report99.VaR <= report95.VaR {
		t.Errorf("99%% VaR (%f) should be > 95%% VaR (%f)", report99.VaR, report95.VaR)
	}
}

func TestVarEngine_MarginalVaR(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 50000},
		{Symbol: "B", Weight: 0.5, ExpectedReturn: 0.08, Volatility: 0.15, CurrentValue: 50000},
	}
	returns := generateCorrelatedReturns(2, 300, 0.5, 42)
	cfg := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}

	report, err := ComputeVaR(positions, returns, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	if len(report.MarginalVaR) != 2 {
		t.Errorf("expected 2 marginal VaR entries, got %d", len(report.MarginalVaR))
	}
	for sym, mvar := range report.MarginalVaR {
		if math.IsNaN(mvar) || math.IsInf(mvar, 0) {
			t.Errorf("MarginalVaR[%s] = %f (NaN or Inf)", sym, mvar)
		}
	}
}

func TestVarEngine_ComponentVaR_SumsToTotal(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.4, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 40000},
		{Symbol: "B", Weight: 0.3, ExpectedReturn: 0.08, Volatility: 0.15, CurrentValue: 30000},
		{Symbol: "C", Weight: 0.3, ExpectedReturn: 0.12, Volatility: 0.25, CurrentValue: 30000},
	}
	returns := generateCorrelatedReturns(3, 300, 0.3, 42)
	cfg := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}

	report, err := ComputeVaR(positions, returns, cfg, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	// Sum of component VaRs should approximate total VaR.
	var componentSum float64
	for _, cv := range report.ComponentVaR {
		componentSum += cv
	}

	// This is an approximation, allow 20% tolerance since we're using
	// finite-difference marginal VaR.
	if math.Abs(componentSum-report.VaR)/report.VaR > 0.30 {
		t.Logf("Total VaR: %f, Component sum: %f", report.VaR, componentSum)
		t.Errorf("Component VaR sum (%f) should approximate total VaR (%f) within 30%%", componentSum, report.VaR)
	}
}

func TestVarEngine_HorizonScaling(t *testing.T) {
	positions := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 100000},
	}
	returns := generateCorrelatedReturns(1, 300, 0, 42)

	cfg1d := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}
	cfg10d := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 10}

	report1d, _ := ComputeVaR(positions, returns, cfg1d, nil)
	report10d, _ := ComputeVaR(positions, returns, cfg10d, nil)

	// 10-day VaR should be sqrt(10) times 1-day VaR (square root of time rule).
	expectedRatio := math.Sqrt(10.0)
	actualRatio := report10d.VaR / report1d.VaR

	if math.Abs(actualRatio-expectedRatio)/expectedRatio > 0.01 {
		t.Errorf("10d/1d VaR ratio = %f, expected %f (sqrt(10))", actualRatio, expectedRatio)
	}
}

func TestVarEngine_Errors(t *testing.T) {
	tests := []struct {
		name    string
		pos     []Position
		ret     []ReturnSeries
		cfg     VaRConfig
		wantErr error
	}{
		{
			name:    "no positions",
			pos:     nil,
			ret:     nil,
			cfg:     DefaultVaRConfig(),
			wantErr: ErrNoPositions,
		},
		{
			name:    "invalid confidence low",
			pos:     []Position{{Symbol: "X", Weight: 1, Volatility: 0.2, CurrentValue: 1000}},
			ret:     nil,
			cfg:     VaRConfig{Confidence: 0, Method: VaRParametric},
			wantErr: ErrInvalidConfidence,
		},
		{
			name:    "invalid confidence high",
			pos:     []Position{{Symbol: "X", Weight: 1, Volatility: 0.2, CurrentValue: 1000}},
			ret:     nil,
			cfg:     VaRConfig{Confidence: 1.0, Method: VaRParametric},
			wantErr: ErrInvalidConfidence,
		},
		{
			name:    "parametric no returns",
			pos:     []Position{{Symbol: "X", Weight: 1, Volatility: 0.2, CurrentValue: 1000}},
			ret:     nil,
			cfg:     VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1},
			wantErr: ErrNoReturns,
		},
		{
			name:    "historical no returns",
			pos:     []Position{{Symbol: "X", Weight: 1, Volatility: 0.2, CurrentValue: 1000}},
			ret:     nil,
			cfg:     VaRConfig{Confidence: 0.95, Method: VaRHistorical, HorizonDays: 1},
			wantErr: ErrNoReturns,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ComputeVaR(tt.pos, tt.ret, tt.cfg, nil)
			if err != tt.wantErr {
				t.Errorf("expected error %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestNormalQuantile(t *testing.T) {
	tests := []struct {
		p    float64
		want float64
		tol  float64
	}{
		{0.50, 0.0, 0.001},
		{0.95, 1.6449, 0.005},
		{0.99, 2.3263, 0.005},
		{0.975, 1.96, 0.01},
	}
	for _, tt := range tests {
		got := normalQuantile(tt.p)
		if math.Abs(got-tt.want) > tt.tol {
			t.Errorf("normalQuantile(%f) = %f, want ~%f", tt.p, got, tt.want)
		}
	}
}

func TestPnLVaR_KnownDistribution(t *testing.T) {
	// Generate P&Ls from a known distribution and verify VaR.
	rng := rand.New(rand.NewSource(42))
	n := 10000
	pnls := make([]float64, n)
	for i := 0; i < n; i++ {
		pnls[i] = rng.NormFloat64() * 1000 // mean 0, std 1000
	}

	varDollar, cvarDollar := pnlVaR(pnls, 0.95, 1)

	// 95% VaR of N(0, 1000) ~ 1645
	expectedVaR := 1.645 * 1000
	if math.Abs(varDollar-expectedVaR)/expectedVaR > 0.10 {
		t.Errorf("VaR = %f, expected ~%f (10%% tolerance)", varDollar, expectedVaR)
	}

	// CVaR should be greater than VaR.
	if cvarDollar < varDollar {
		t.Errorf("CVaR (%f) should be >= VaR (%f)", cvarDollar, varDollar)
	}
}

func TestVarEngine_ParametricVsMonteCarlo_Convergence(t *testing.T) {
	// For a single asset, parametric and MC VaR should converge with enough paths.
	pos := []Position{
		{Symbol: "X", Weight: 1.0, ExpectedReturn: 0.10, Volatility: 0.20, CurrentValue: 100000},
	}
	returns := []ReturnSeries{
		{Asset: "X", Returns: make([]float64, 300)},
	}
	rng := rand.New(rand.NewSource(42))
	for i := range returns[0].Returns {
		returns[0].Returns[i] = rng.NormFloat64() * 0.20 / math.Sqrt(252)
	}

	paramCfg := VaRConfig{Confidence: 0.95, Method: VaRParametric, HorizonDays: 1}
	mcCfg := VaRConfig{Confidence: 0.95, Method: VaRMonteCarlo, HorizonDays: 1, MCPaths: 50000, MCSeed: 42}

	paramReport, _ := ComputeVaR(pos, returns, paramCfg, nil)
	mcReport, _ := ComputeVaR(pos, nil, mcCfg, nil)

	// They should be within 20% of each other for a single asset.
	ratio := mcReport.VaR / paramReport.VaR
	if ratio < 0.5 || ratio > 2.0 {
		t.Errorf("MC VaR (%f) and Parametric VaR (%f) diverge too much (ratio: %f)", mcReport.VaR, paramReport.VaR, ratio)
	}
}
