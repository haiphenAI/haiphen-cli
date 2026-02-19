// Package risk — Predefined and custom stress test scenarios.
//
// Provides historical crisis scenarios (2008 GFC, 2020 COVID, 2022 rate
// shock, 2023 SVB) with per-asset-class shocks. Custom scenario builder
// allows arbitrary per-factor shock specification.
package risk

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// ---------- Types ----------

// AssetClass identifies the broad asset class of a position.
type AssetClass string

const (
	AssetEquity     AssetClass = "equity"
	AssetBond       AssetClass = "bond"
	AssetCommodity  AssetClass = "commodity"
	AssetCash       AssetClass = "cash"
	AssetCrypto     AssetClass = "crypto"
	AssetRealEstate AssetClass = "real_estate"
	AssetAlternative AssetClass = "alternative"
)

// FactorShock defines a shock to a specific risk factor.
type FactorShock struct {
	Factor    string  // e.g. "equity", "rates", "vol", "credit_spread", "fx"
	Shock     float64 // shock magnitude (e.g. -0.30 = -30%, +0.02 = +200bp)
	ShockType string  // "multiplicative" (default) or "additive"
}

// StressScenarioDef defines a complete stress scenario.
type StressScenarioDef struct {
	Name        string        // Human-readable name
	Description string        // Description of the scenario
	Date        string        // Historical date, if applicable (e.g. "2008-09-15")
	Probability float64       // Estimated probability of occurrence
	Shocks      []FactorShock // Per-factor shocks
	// AssetClassShocks maps asset class -> multiplicative shock.
	AssetClassShocks map[AssetClass]float64
	// SectorShocks maps sector name -> multiplicative shock.
	SectorShocks map[string]float64
}

// PositionImpact describes the impact on a single position.
type PositionImpact struct {
	Symbol       string  `json:"symbol"`
	AssetClass   string  `json:"asset_class"`
	Sector       string  `json:"sector"`
	ShockApplied float64 `json:"shock_applied"`
	ValueBefore  float64 `json:"value_before"`
	ValueAfter   float64 `json:"value_after"`
	Impact       float64 `json:"impact"`
	ImpactPct    float64 `json:"impact_pct"`
}

// StressTestResult is the output of running one scenario.
type StressTestResult struct {
	Scenario         string           `json:"scenario"`
	Description      string           `json:"description"`
	Date             string           `json:"date,omitempty"`
	PortfolioImpact  float64          `json:"portfolio_impact"`
	PortfolioImpPct  float64          `json:"portfolio_impact_pct"`
	WorstCaseLoss    float64          `json:"worst_case_loss"`
	RecoveryEstimate string           `json:"recovery_estimate"`
	PerPosition      []PositionImpact `json:"per_position_impact"`
	ExecutedAt       time.Time        `json:"executed_at"`
}

// StressSuiteResult is the output of running all scenarios.
type StressSuiteResult struct {
	Scenarios      []StressTestResult `json:"scenarios"`
	WorstScenario  string             `json:"worst_scenario"`
	WorstLoss      float64            `json:"worst_loss"`
	WorstLossPct   float64            `json:"worst_loss_pct"`
	PortfolioValue float64            `json:"portfolio_value"`
}

// ---------- Predefined Historical Scenarios ----------

// GFC2008 represents the 2008 Global Financial Crisis scenario.
var GFC2008 = StressScenarioDef{
	Name:        "2008 GFC",
	Description: "Global Financial Crisis: equity markets crash 30-50%, credit spreads blow out, flight to quality into treasuries.",
	Date:        "2008-09-15",
	Probability: 0.02,
	Shocks: []FactorShock{
		{Factor: "equity", Shock: -0.40, ShockType: "multiplicative"},
		{Factor: "rates", Shock: -0.02, ShockType: "additive"}, // rates fall 200bp
		{Factor: "vol", Shock: 1.50, ShockType: "multiplicative"}, // VIX triples
		{Factor: "credit_spread", Shock: 0.05, ShockType: "additive"}, // +500bp
	},
	AssetClassShocks: map[AssetClass]float64{
		AssetEquity:      -0.40,
		AssetBond:        0.07,  // flight to quality
		AssetCommodity:   -0.25,
		AssetCash:        0.0,
		AssetCrypto:      -0.50,
		AssetRealEstate:  -0.35,
		AssetAlternative: -0.30,
	},
	SectorShocks: map[string]float64{
		"financials":       -0.55,
		"financial":        -0.55,
		"bank":             -0.60,
		"insurance":        -0.50,
		"tech":             -0.35,
		"healthcare":       -0.20,
		"consumer_staples": -0.15,
		"energy":           -0.45,
		"real_estate":      -0.40,
		"utilities":        -0.15,
	},
}

// COVID2020 represents the March 2020 COVID crash scenario.
var COVID2020 = StressScenarioDef{
	Name:        "2020 COVID",
	Description: "COVID-19 pandemic crash: rapid 35% equity sell-off over 4 weeks, oil crashes, bonds rally.",
	Date:        "2020-03-16",
	Probability: 0.03,
	Shocks: []FactorShock{
		{Factor: "equity", Shock: -0.35, ShockType: "multiplicative"},
		{Factor: "rates", Shock: -0.015, ShockType: "additive"},
		{Factor: "vol", Shock: 2.00, ShockType: "multiplicative"},
		{Factor: "credit_spread", Shock: 0.03, ShockType: "additive"},
	},
	AssetClassShocks: map[AssetClass]float64{
		AssetEquity:      -0.35,
		AssetBond:        0.08,
		AssetCommodity:   -0.30,
		AssetCash:        0.0,
		AssetCrypto:      -0.40,
		AssetRealEstate:  -0.25,
		AssetAlternative: -0.20,
	},
	SectorShocks: map[string]float64{
		"energy":         -0.50,
		"airlines":       -0.60,
		"travel":         -0.55,
		"hospitality":    -0.50,
		"tech":           -0.25,
		"healthcare":     -0.10,
		"pharma":         0.05,
		"ecommerce":      0.10,
		"cloud":          0.0,
		"financials":     -0.30,
		"consumer":       -0.20,
		"utilities":      -0.10,
	},
}

// RateShock2022 represents the 2022 interest rate tightening cycle.
var RateShock2022 = StressScenarioDef{
	Name:        "2022 Rate Shock",
	Description: "Fed aggressive rate hikes: bonds plunge, growth stocks crushed, value and financials outperform.",
	Date:        "2022-06-13",
	Probability: 0.08,
	Shocks: []FactorShock{
		{Factor: "equity", Shock: -0.20, ShockType: "multiplicative"},
		{Factor: "rates", Shock: 0.03, ShockType: "additive"}, // +300bp
		{Factor: "vol", Shock: 0.50, ShockType: "multiplicative"},
		{Factor: "credit_spread", Shock: 0.015, ShockType: "additive"},
	},
	AssetClassShocks: map[AssetClass]float64{
		AssetEquity:      -0.20,
		AssetBond:        -0.15,
		AssetCommodity:   0.05,
		AssetCash:        0.03,
		AssetCrypto:      -0.60,
		AssetRealEstate:  -0.20,
		AssetAlternative: -0.10,
	},
	SectorShocks: map[string]float64{
		"tech":         -0.30,
		"growth":       -0.35,
		"software":     -0.30,
		"financials":   -0.05,
		"bank":         0.05,
		"energy":       0.15,
		"value":        -0.05,
		"healthcare":   -0.10,
		"real_estate":  -0.25,
		"consumer":     -0.15,
	},
}

// SVB2023 represents the March 2023 SVB / banking crisis.
var SVB2023 = StressScenarioDef{
	Name:        "2023 SVB",
	Description: "Regional banking crisis: bank stocks crash, flight to quality, tech/VC exposure hit hard.",
	Date:        "2023-03-10",
	Probability: 0.05,
	Shocks: []FactorShock{
		{Factor: "equity", Shock: -0.10, ShockType: "multiplicative"},
		{Factor: "rates", Shock: -0.01, ShockType: "additive"},
		{Factor: "vol", Shock: 0.80, ShockType: "multiplicative"},
		{Factor: "credit_spread", Shock: 0.02, ShockType: "additive"},
	},
	AssetClassShocks: map[AssetClass]float64{
		AssetEquity:      -0.10,
		AssetBond:        0.03,
		AssetCommodity:   -0.05,
		AssetCash:        0.0,
		AssetCrypto:      -0.15,
		AssetRealEstate:  -0.10,
		AssetAlternative: -0.10,
	},
	SectorShocks: map[string]float64{
		"bank":         -0.30,
		"regional_bank": -0.50,
		"financials":   -0.20,
		"tech":         -0.08,
		"venture":      -0.25,
		"real_estate":  -0.12,
		"healthcare":   -0.03,
		"energy":       -0.05,
	},
}

// AllPredefinedScenarios returns all historical scenarios.
func AllPredefinedScenarios() []StressScenarioDef {
	return []StressScenarioDef{GFC2008, COVID2020, RateShock2022, SVB2023}
}

// ---------- Stress Test Engine ----------

// RunStressScenario applies a single stress scenario to a portfolio.
func RunStressScenario(positions []Position, scenario StressScenarioDef) StressTestResult {
	now := time.Now()
	totalValue := 0.0
	for _, p := range positions {
		totalValue += p.CurrentValue
	}

	impacts := make([]PositionImpact, len(positions))
	totalImpact := 0.0

	for i, pos := range positions {
		shock := resolvePositionShock(pos, scenario)
		valueAfter := pos.CurrentValue * (1.0 + shock)
		impact := valueAfter - pos.CurrentValue

		totalImpact += impact

		impacts[i] = PositionImpact{
			Symbol:       pos.Symbol,
			AssetClass:   pos.AssetClass,
			Sector:       pos.Sector,
			ShockApplied: shock,
			ValueBefore:  pos.CurrentValue,
			ValueAfter:   math.Round(valueAfter*100) / 100,
			Impact:       math.Round(impact*100) / 100,
			ImpactPct:    0,
		}
		if pos.CurrentValue != 0 {
			impacts[i].ImpactPct = math.Round(shock*10000) / 100 // as percent
		}
	}

	impactPct := 0.0
	if totalValue > 0 {
		impactPct = totalImpact / totalValue
	}

	recovery := estimateRecovery(scenario, impactPct)

	return StressTestResult{
		Scenario:         scenario.Name,
		Description:      scenario.Description,
		Date:             scenario.Date,
		PortfolioImpact:  math.Round(totalImpact*100) / 100,
		PortfolioImpPct:  math.Round(impactPct*10000) / 10000,
		WorstCaseLoss:    math.Abs(math.Round(totalImpact*100) / 100),
		RecoveryEstimate: recovery,
		PerPosition:      impacts,
		ExecutedAt:       now,
	}
}

// RunAllStressTests runs all predefined scenarios against a portfolio.
func RunAllStressTests(positions []Position) StressSuiteResult {
	return RunStressSuite(positions, AllPredefinedScenarios())
}

// RunStressSuite runs a list of scenarios against a portfolio.
func RunStressSuite(positions []Position, scenarios []StressScenarioDef) StressSuiteResult {
	totalValue := 0.0
	for _, p := range positions {
		totalValue += p.CurrentValue
	}

	results := make([]StressTestResult, len(scenarios))
	worstIdx := 0
	worstLoss := 0.0

	for i, scenario := range scenarios {
		results[i] = RunStressScenario(positions, scenario)
		loss := math.Abs(results[i].PortfolioImpact)
		if loss > worstLoss {
			worstLoss = loss
			worstIdx = i
		}
	}

	worstLossPct := 0.0
	if totalValue > 0 {
		worstLossPct = worstLoss / totalValue
	}

	return StressSuiteResult{
		Scenarios:      results,
		WorstScenario:  results[worstIdx].Scenario,
		WorstLoss:      worstLoss,
		WorstLossPct:   worstLossPct,
		PortfolioValue: totalValue,
	}
}

// ---------- Custom Scenario Builder ----------

// NewCustomScenario creates a scenario from per-factor shocks.
func NewCustomScenario(name, description string, shocks map[string]float64) StressScenarioDef {
	assetShocks := make(map[AssetClass]float64)
	sectorShocks := make(map[string]float64)

	// Map factor names to asset classes and sectors.
	for factor, shock := range shocks {
		lower := strings.ToLower(factor)
		switch lower {
		case "equity", "equities", "stock", "stocks":
			assetShocks[AssetEquity] = shock
		case "bond", "bonds", "fixed_income":
			assetShocks[AssetBond] = shock
		case "commodity", "commodities":
			assetShocks[AssetCommodity] = shock
		case "cash":
			assetShocks[AssetCash] = shock
		case "crypto", "cryptocurrency":
			assetShocks[AssetCrypto] = shock
		case "real_estate", "reit":
			assetShocks[AssetRealEstate] = shock
		default:
			// Treat as sector shock.
			sectorShocks[lower] = shock
		}
	}

	// If no equity shock specified, apply a default mild shock.
	if _, ok := assetShocks[AssetEquity]; !ok {
		assetShocks[AssetEquity] = -0.05
	}

	return StressScenarioDef{
		Name:             name,
		Description:      description,
		Probability:      0.0, // custom scenarios don't have historical probability
		AssetClassShocks: assetShocks,
		SectorShocks:     sectorShocks,
	}
}

// ---------- Internal helpers ----------

// resolvePositionShock determines the shock to apply to a position.
// Priority: sector shock > asset class shock > default equity shock.
func resolvePositionShock(pos Position, scenario StressScenarioDef) float64 {
	// Check sector-specific shock first (most specific).
	if pos.Sector != "" {
		lower := strings.ToLower(pos.Sector)
		if shock, ok := scenario.SectorShocks[lower]; ok {
			return shock
		}
		// Also check if sector appears as substring in any shock key.
		for key, shock := range scenario.SectorShocks {
			if strings.Contains(lower, strings.ToLower(key)) || strings.Contains(strings.ToLower(key), lower) {
				return shock
			}
		}
	}

	// Check asset class shock.
	if pos.AssetClass != "" {
		ac := AssetClass(strings.ToLower(pos.AssetClass))
		if shock, ok := scenario.AssetClassShocks[ac]; ok {
			return shock
		}
	}

	// Default: use equity shock or 0.
	if shock, ok := scenario.AssetClassShocks[AssetEquity]; ok {
		return shock
	}

	return 0
}

// estimateRecovery provides a rough recovery time estimate based on scenario severity.
func estimateRecovery(scenario StressScenarioDef, impactPct float64) string {
	absPct := math.Abs(impactPct)
	switch {
	case absPct < 0.05:
		return "Minimal impact; recovery expected within 1-2 weeks."
	case absPct < 0.15:
		return "Moderate impact; recovery expected within 1-3 months."
	case absPct < 0.30:
		return fmt.Sprintf("Significant impact (%.1f%%); recovery may take 6-12 months based on %s precedent.", absPct*100, scenario.Name)
	default:
		return fmt.Sprintf("Severe impact (%.1f%%); full recovery may take 1-3 years based on %s precedent.", absPct*100, scenario.Name)
	}
}
