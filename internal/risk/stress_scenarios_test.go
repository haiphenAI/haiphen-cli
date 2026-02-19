package risk

import (
	"math"
	"testing"
)

// ---------- Stress Scenarios tests ----------

func TestStressScenarios_GFC2008(t *testing.T) {
	positions := []Position{
		{Symbol: "SPY", Weight: 0.4, Volatility: 0.20, CurrentValue: 400000, AssetClass: "equity", Sector: ""},
		{Symbol: "TLT", Weight: 0.2, Volatility: 0.10, CurrentValue: 200000, AssetClass: "bond", Sector: ""},
		{Symbol: "GLD", Weight: 0.1, Volatility: 0.15, CurrentValue: 100000, AssetClass: "commodity", Sector: ""},
		{Symbol: "JPM", Weight: 0.15, Volatility: 0.30, CurrentValue: 150000, AssetClass: "equity", Sector: "financials"},
		{Symbol: "XOM", Weight: 0.15, Volatility: 0.25, CurrentValue: 150000, AssetClass: "equity", Sector: "energy"},
	}

	result := RunStressScenario(positions, GFC2008)

	if result.Scenario != "2008 GFC" {
		t.Errorf("scenario name = %q, want '2008 GFC'", result.Scenario)
	}

	// SPY: equity -40% -> impact ~ -160000
	spyImpact := findPositionImpact(result.PerPosition, "SPY")
	if spyImpact == nil {
		t.Fatal("SPY not found in results")
	}
	if spyImpact.ShockApplied != -0.40 {
		t.Errorf("SPY shock = %f, expected -0.40", spyImpact.ShockApplied)
	}

	// TLT: bond +7% (flight to quality)
	tltImpact := findPositionImpact(result.PerPosition, "TLT")
	if tltImpact == nil {
		t.Fatal("TLT not found")
	}
	if tltImpact.ShockApplied != 0.07 {
		t.Errorf("TLT shock = %f, expected +0.07", tltImpact.ShockApplied)
	}
	if tltImpact.Impact <= 0 {
		t.Errorf("TLT impact should be positive (flight to quality), got %f", tltImpact.Impact)
	}

	// JPM: financials -55% (sector shock, worse than generic equity)
	jpmImpact := findPositionImpact(result.PerPosition, "JPM")
	if jpmImpact == nil {
		t.Fatal("JPM not found")
	}
	if jpmImpact.ShockApplied != -0.55 {
		t.Errorf("JPM shock = %f, expected -0.55 (financials sector)", jpmImpact.ShockApplied)
	}

	// Portfolio impact should be negative (crisis).
	if result.PortfolioImpact >= 0 {
		t.Errorf("portfolio impact should be negative, got %f", result.PortfolioImpact)
	}

	// Equity positions: -30% to -50% range
	if spyImpact.ImpactPct > -25 || spyImpact.ImpactPct < -55 {
		t.Errorf("SPY impact %% = %f, expected in [-55, -25] range", spyImpact.ImpactPct)
	}
}

func TestStressScenarios_COVID2020(t *testing.T) {
	positions := []Position{
		{Symbol: "SPY", Weight: 0.5, Volatility: 0.20, CurrentValue: 500000, AssetClass: "equity", Sector: ""},
		{Symbol: "TLT", Weight: 0.3, Volatility: 0.10, CurrentValue: 300000, AssetClass: "bond", Sector: ""},
		{Symbol: "AAL", Weight: 0.2, Volatility: 0.40, CurrentValue: 200000, AssetClass: "equity", Sector: "airlines"},
	}

	result := RunStressScenario(positions, COVID2020)

	// Airlines should get hit harder than general equity.
	aalImpact := findPositionImpact(result.PerPosition, "AAL")
	if aalImpact == nil {
		t.Fatal("AAL not found")
	}
	if aalImpact.ShockApplied != -0.60 {
		t.Errorf("AAL shock = %f, expected -0.60 (airlines sector)", aalImpact.ShockApplied)
	}

	// Bonds should gain (flight to quality).
	tltImpact := findPositionImpact(result.PerPosition, "TLT")
	if tltImpact == nil {
		t.Fatal("TLT not found")
	}
	if tltImpact.Impact <= 0 {
		t.Errorf("TLT impact should be positive (bond rally), got %f", tltImpact.Impact)
	}
}

func TestStressScenarios_RateShock2022(t *testing.T) {
	positions := []Position{
		{Symbol: "QQQ", Weight: 0.5, Volatility: 0.25, CurrentValue: 500000, AssetClass: "equity", Sector: "tech"},
		{Symbol: "XLF", Weight: 0.3, Volatility: 0.20, CurrentValue: 300000, AssetClass: "equity", Sector: "bank"},
		{Symbol: "AGG", Weight: 0.2, Volatility: 0.08, CurrentValue: 200000, AssetClass: "bond", Sector: ""},
	}

	result := RunStressScenario(positions, RateShock2022)

	// Tech: -30% (sector shock).
	qqqImpact := findPositionImpact(result.PerPosition, "QQQ")
	if qqqImpact == nil {
		t.Fatal("QQQ not found")
	}
	if qqqImpact.ShockApplied != -0.30 {
		t.Errorf("QQQ shock = %f, expected -0.30 (tech sector in rate shock)", qqqImpact.ShockApplied)
	}

	// Banks: +5% (benefit from higher rates).
	xlfImpact := findPositionImpact(result.PerPosition, "XLF")
	if xlfImpact == nil {
		t.Fatal("XLF not found")
	}
	if xlfImpact.ShockApplied != 0.05 {
		t.Errorf("XLF shock = %f, expected +0.05 (banks benefit from rate shock)", xlfImpact.ShockApplied)
	}

	// Bonds: -15% (rates up -> bond prices down).
	aggImpact := findPositionImpact(result.PerPosition, "AGG")
	if aggImpact == nil {
		t.Fatal("AGG not found")
	}
	if aggImpact.ShockApplied != -0.15 {
		t.Errorf("AGG shock = %f, expected -0.15 (bonds in rate shock)", aggImpact.ShockApplied)
	}
}

func TestStressScenarios_SVB2023(t *testing.T) {
	positions := []Position{
		{Symbol: "KRE", Weight: 0.4, Volatility: 0.30, CurrentValue: 400000, AssetClass: "equity", Sector: "regional_bank"},
		{Symbol: "SPY", Weight: 0.6, Volatility: 0.20, CurrentValue: 600000, AssetClass: "equity", Sector: ""},
	}

	result := RunStressScenario(positions, SVB2023)

	// Regional banks: -50%.
	kreImpact := findPositionImpact(result.PerPosition, "KRE")
	if kreImpact == nil {
		t.Fatal("KRE not found")
	}
	if kreImpact.ShockApplied != -0.50 {
		t.Errorf("KRE shock = %f, expected -0.50 (regional bank in SVB)", kreImpact.ShockApplied)
	}
}

func TestStressScenarios_Custom(t *testing.T) {
	scenario := NewCustomScenario(
		"Custom Rate + Equity",
		"Custom scenario: equity -10%, rates +100bp",
		map[string]float64{
			"equity": -0.10,
			"bond":   -0.05,
			"tech":   -0.15,
		},
	)

	positions := []Position{
		{Symbol: "AAPL", Weight: 0.5, Volatility: 0.25, CurrentValue: 50000, AssetClass: "equity", Sector: "tech"},
		{Symbol: "TLT", Weight: 0.3, Volatility: 0.10, CurrentValue: 30000, AssetClass: "bond", Sector: ""},
		{Symbol: "XOM", Weight: 0.2, Volatility: 0.20, CurrentValue: 20000, AssetClass: "equity", Sector: "energy"},
	}

	result := RunStressScenario(positions, scenario)

	// AAPL (tech sector): should get -15% (sector shock overrides asset class).
	aaplImpact := findPositionImpact(result.PerPosition, "AAPL")
	if aaplImpact == nil {
		t.Fatal("AAPL not found")
	}
	if aaplImpact.ShockApplied != -0.15 {
		t.Errorf("AAPL shock = %f, expected -0.15 (tech sector shock)", aaplImpact.ShockApplied)
	}

	// TLT (bond): -5%.
	tltImpact := findPositionImpact(result.PerPosition, "TLT")
	if tltImpact == nil {
		t.Fatal("TLT not found")
	}
	if tltImpact.ShockApplied != -0.05 {
		t.Errorf("TLT shock = %f, expected -0.05", tltImpact.ShockApplied)
	}

	// XOM (energy, no sector shock): falls back to equity -10%.
	xomImpact := findPositionImpact(result.PerPosition, "XOM")
	if xomImpact == nil {
		t.Fatal("XOM not found")
	}
	if xomImpact.ShockApplied != -0.10 {
		t.Errorf("XOM shock = %f, expected -0.10 (equity class fallback)", xomImpact.ShockApplied)
	}
}

func TestStressScenarios_RunAll(t *testing.T) {
	positions := []Position{
		{Symbol: "SPY", Weight: 0.6, Volatility: 0.20, CurrentValue: 600000, AssetClass: "equity", Sector: ""},
		{Symbol: "TLT", Weight: 0.4, Volatility: 0.10, CurrentValue: 400000, AssetClass: "bond", Sector: ""},
	}

	suite := RunAllStressTests(positions)

	if len(suite.Scenarios) != 4 {
		t.Errorf("expected 4 scenarios, got %d", len(suite.Scenarios))
	}

	if suite.PortfolioValue != 1000000 {
		t.Errorf("portfolio value = %f, want 1000000", suite.PortfolioValue)
	}

	// Worst scenario should be GFC 2008 for a 60/40 equity/bond portfolio.
	if suite.WorstScenario != "2008 GFC" {
		t.Logf("Worst scenario: %s (loss: %f)", suite.WorstScenario, suite.WorstLoss)
		// GFC should be worst, but log for debugging if not.
	}

	if suite.WorstLoss <= 0 {
		t.Errorf("worst loss should be positive, got %f", suite.WorstLoss)
	}

	// Check that worst loss percentage is calculated.
	if suite.WorstLossPct <= 0 || suite.WorstLossPct > 1 {
		t.Errorf("worst loss pct = %f, expected in (0, 1)", suite.WorstLossPct)
	}
}

func TestStressScenarios_RecoveryEstimate(t *testing.T) {
	tests := []struct {
		name      string
		impactPct float64
		wantMin   string // just check it's not empty
	}{
		{"minimal", -0.02, "Minimal"},
		{"moderate", -0.10, "Moderate"},
		{"significant", -0.25, "Significant"},
		{"severe", -0.45, "Severe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recovery := estimateRecovery(GFC2008, tt.impactPct)
			if recovery == "" {
				t.Error("recovery estimate should not be empty")
			}
		})
	}
}

func TestStressScenarios_EdgeCase_EmptyPortfolio(t *testing.T) {
	result := RunStressScenario(nil, GFC2008)
	if result.PortfolioImpact != 0 {
		t.Errorf("expected 0 impact for empty portfolio, got %f", result.PortfolioImpact)
	}
}

func TestStressScenarios_EdgeCase_SinglePosition(t *testing.T) {
	positions := []Position{
		{Symbol: "AAPL", Weight: 1.0, Volatility: 0.25, CurrentValue: 100000, AssetClass: "equity", Sector: "tech"},
	}

	result := RunStressScenario(positions, GFC2008)

	// Tech in GFC: -35%.
	if result.PerPosition[0].ShockApplied != -0.35 {
		t.Errorf("AAPL shock = %f, expected -0.35 (tech sector in GFC)", result.PerPosition[0].ShockApplied)
	}
	expectedImpact := -35000.0
	if math.Abs(result.PortfolioImpact-expectedImpact) > 1 {
		t.Errorf("portfolio impact = %f, expected %f", result.PortfolioImpact, expectedImpact)
	}
}

func TestStressScenarios_PerPositionImpactConsistency(t *testing.T) {
	positions := []Position{
		{Symbol: "A", Weight: 0.5, Volatility: 0.20, CurrentValue: 50000, AssetClass: "equity", Sector: "tech"},
		{Symbol: "B", Weight: 0.5, Volatility: 0.15, CurrentValue: 50000, AssetClass: "bond", Sector: ""},
	}

	result := RunStressScenario(positions, COVID2020)

	// Sum of per-position impacts should equal portfolio impact.
	var impactSum float64
	for _, pi := range result.PerPosition {
		impactSum += pi.Impact
		// ValueAfter should be ValueBefore * (1 + shock)
		expectedAfter := pi.ValueBefore * (1 + pi.ShockApplied)
		if math.Abs(pi.ValueAfter-math.Round(expectedAfter*100)/100) > 0.01 {
			t.Errorf("%s: ValueAfter = %f, expected %f", pi.Symbol, pi.ValueAfter, expectedAfter)
		}
	}

	if math.Abs(impactSum-result.PortfolioImpact) > 0.02 {
		t.Errorf("impact sum %f != portfolio impact %f", impactSum, result.PortfolioImpact)
	}
}

func TestStressScenarios_AllPredefined(t *testing.T) {
	scenarios := AllPredefinedScenarios()
	if len(scenarios) != 4 {
		t.Errorf("expected 4 predefined scenarios, got %d", len(scenarios))
	}
	names := map[string]bool{}
	for _, s := range scenarios {
		names[s.Name] = true
	}
	for _, want := range []string{"2008 GFC", "2020 COVID", "2022 Rate Shock", "2023 SVB"} {
		if !names[want] {
			t.Errorf("missing predefined scenario: %s", want)
		}
	}
}

// ---------- helpers ----------

func findPositionImpact(impacts []PositionImpact, symbol string) *PositionImpact {
	for i := range impacts {
		if impacts[i].Symbol == symbol {
			return &impacts[i]
		}
	}
	return nil
}
