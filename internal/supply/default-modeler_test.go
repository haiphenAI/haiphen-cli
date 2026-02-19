package supply

import (
	"math"
	"testing"
)

// ---------- acceptance criteria ----------

func TestDefaultModeler_AcceptanceCriteria_BasicDefault(t *testing.T) {
	// Model broker default: gross $10M -> after netting $3M -> collateral $2M -> net loss $1M.
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "BrokerPrime",
		GrossExposure:   10_000_000,
		NettingEligible: 7_000_000, // netting reduces by $7M
		CollateralHeld:  2_000_000,
		RecoveryRate:    0.4,
	})

	impact, err := dm.ModelDefault("BrokerPrime")
	if err != nil {
		t.Fatal(err)
	}

	if impact.GrossExposure != 10_000_000 {
		t.Errorf("gross: want 10M, got %.2f", impact.GrossExposure)
	}
	if impact.NettingBenefit != 7_000_000 {
		t.Errorf("netting benefit: want 7M, got %.2f", impact.NettingBenefit)
	}
	if impact.CollateralOffset != 2_000_000 {
		t.Errorf("collateral: want 2M, got %.2f", impact.CollateralOffset)
	}
	if impact.NetLoss != 1_000_000 {
		t.Errorf("net loss: want 1M, got %.2f", impact.NetLoss)
	}
}

func TestDefaultModeler_AcceptanceCriteria_Cascade(t *testing.T) {
	// Cascade: broker default triggers custodian settlement freeze -> $500K impact.
	dm := NewDefaultModeler()

	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "BrokerPrime",
		GrossExposure:   10_000_000,
		NettingEligible: 7_000_000,
		CollateralHeld:  2_000_000,
	})

	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "CustodianMain",
		GrossExposure: 5_000_000,
	})

	err := dm.AddCrossDefault(CrossDefaultTrigger{
		Counterparty:        "BrokerPrime",
		AffectedParty:       "CustodianMain",
		TriggerType:         "settlement_freeze",
		ImpactFraction:      0.10, // 10% of custodian exposure = $500K
		SettlementDelayDays: 5,
	})
	if err != nil {
		t.Fatal(err)
	}

	impact, err := dm.ModelDefault("BrokerPrime")
	if err != nil {
		t.Fatal(err)
	}

	if len(impact.CascadeImpacts) != 1 {
		t.Fatalf("want 1 cascade impact, got %d", len(impact.CascadeImpacts))
	}

	cascade := impact.CascadeImpacts[0]
	if cascade.AffectedParty != "CustodianMain" {
		t.Errorf("cascade: want CustodianMain, got %s", cascade.AffectedParty)
	}
	if cascade.AdditionalExposure != 500_000 {
		t.Errorf("cascade exposure: want 500K, got %.2f", cascade.AdditionalExposure)
	}
	if cascade.SettlementDelayDays != 5 {
		t.Errorf("cascade delay: want 5 days, got %d", cascade.SettlementDelayDays)
	}

	// Total loss = net loss + cascade.
	expectedTotal := 1_000_000.0 + 500_000.0
	if impact.TotalLoss != expectedTotal {
		t.Errorf("total loss: want %.2f, got %.2f", expectedTotal, impact.TotalLoss)
	}
}

func TestDefaultModeler_AcceptanceCriteria_DualDefault(t *testing.T) {
	// Dual default stress test produces bounded loss estimate.
	dm := NewDefaultModeler()

	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "BrokerA",
		GrossExposure:   10_000_000,
		NettingEligible: 5_000_000,
		CollateralHeld:  2_000_000,
	})

	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "BrokerB",
		GrossExposure:   8_000_000,
		NettingEligible: 3_000_000,
		CollateralHeld:  1_000_000,
	})

	result, err := dm.StressTest([]string{"BrokerA", "BrokerB"})
	if err != nil {
		t.Fatal(err)
	}

	if result.Scenario != "dual_default" {
		t.Errorf("want scenario=dual_default, got %s", result.Scenario)
	}
	if len(result.DefaultedParties) != 2 {
		t.Fatalf("want 2 defaulted parties, got %d", len(result.DefaultedParties))
	}
	if result.BoundedLoss <= 0 {
		t.Errorf("bounded loss should be > 0, got %.2f", result.BoundedLoss)
	}
	if result.BoundedLoss < result.TotalNetLoss {
		t.Errorf("bounded loss should be >= total net loss: bounded=%.2f net=%.2f",
			result.BoundedLoss, result.TotalNetLoss)
	}
}

// ---------- Merton model ----------

func TestMertonPD_HealthyFirm(t *testing.T) {
	// Firm with assets well above debt: low PD.
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:     "HealthyCo",
		GrossExposure:    5_000_000,
		AssetValue:       100_000_000,  // $100M assets
		DebtFaceValue:    30_000_000,   // $30M debt (leverage 30%)
		AssetVolatility:  0.20,         // 20% annualized
		TimeHorizonYears: 1.0,
	})

	impact, err := dm.ModelDefault("HealthyCo")
	if err != nil {
		t.Fatal(err)
	}

	// Healthy firm should have low PD (< 5%).
	if impact.DefaultProbability > 0.05 {
		t.Errorf("healthy firm PD too high: %.4f", impact.DefaultProbability)
	}
}

func TestMertonPD_DistressedFirm(t *testing.T) {
	// Firm with assets near debt level: high PD.
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:     "DistressedCo",
		GrossExposure:    5_000_000,
		AssetValue:       50_000_000,   // $50M assets
		DebtFaceValue:    48_000_000,   // $48M debt (leverage 96%)
		AssetVolatility:  0.40,         // 40% annualized (volatile)
		TimeHorizonYears: 1.0,
	})

	impact, err := dm.ModelDefault("DistressedCo")
	if err != nil {
		t.Fatal(err)
	}

	// Distressed firm should have high PD (> 10%).
	if impact.DefaultProbability < 0.10 {
		t.Errorf("distressed firm PD too low: %.4f", impact.DefaultProbability)
	}
}

func TestMertonPD_FallbackWhenNoData(t *testing.T) {
	// When Merton inputs are missing, use fallback.
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "NoData",
		GrossExposure: 1_000_000,
		RecoveryRate:  0.4,
	})

	impact, err := dm.ModelDefault("NoData")
	if err != nil {
		t.Fatal(err)
	}

	// Fallback PD should be ~2%.
	if impact.DefaultProbability != 0.02 {
		t.Errorf("fallback PD: want 0.02, got %.4f", impact.DefaultProbability)
	}
}

func TestMertonPD_LowRecoveryFallback(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "LowRecovery",
		GrossExposure: 1_000_000,
		RecoveryRate:  0.2, // low recovery
	})

	impact, err := dm.ModelDefault("LowRecovery")
	if err != nil {
		t.Fatal(err)
	}

	// Low recovery fallback should be 5%.
	if impact.DefaultProbability != 0.05 {
		t.Errorf("low recovery fallback PD: want 0.05, got %.4f", impact.DefaultProbability)
	}
}

// ---------- normal CDF ----------

func TestNormalCDF(t *testing.T) {
	tests := []struct {
		x       float64
		wantMin float64
		wantMax float64
	}{
		{0, 0.49, 0.51},         // N(0) = 0.5
		{-3, 0.0, 0.003},       // far left tail
		{3, 0.997, 1.0},        // far right tail
		{-1.96, 0.02, 0.03},    // ~2.5%
		{1.96, 0.97, 0.98},     // ~97.5%
	}

	for _, tt := range tests {
		got := normalCDF(tt.x)
		if got < tt.wantMin || got > tt.wantMax {
			t.Errorf("normalCDF(%.2f): got %.4f, want [%.3f, %.3f]",
				tt.x, got, tt.wantMin, tt.wantMax)
		}
	}
}

// ---------- netting and collateral ----------

func TestNettingExceedsExposure(t *testing.T) {
	// Netting eligible exceeds gross: benefit capped at gross.
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "OverNetted",
		GrossExposure:   5_000_000,
		NettingEligible: 8_000_000, // more than gross
		CollateralHeld:  0,
	})

	impact, err := dm.ModelDefault("OverNetted")
	if err != nil {
		t.Fatal(err)
	}

	if impact.NettingBenefit != 5_000_000 {
		t.Errorf("netting capped at gross: want 5M, got %.2f", impact.NettingBenefit)
	}
	if impact.NetLoss != 0 {
		t.Errorf("net loss should be 0 with full netting: got %.2f", impact.NetLoss)
	}
}

func TestCollateralExceedsPostNetting(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "OverCollateralized",
		GrossExposure:   5_000_000,
		NettingEligible: 3_000_000,
		CollateralHeld:  5_000_000, // more than post-netting exposure
	})

	impact, err := dm.ModelDefault("OverCollateralized")
	if err != nil {
		t.Fatal(err)
	}

	// Post-netting = 5M - 3M = 2M. Collateral capped at 2M.
	if impact.CollateralOffset != 2_000_000 {
		t.Errorf("collateral capped: want 2M, got %.2f", impact.CollateralOffset)
	}
	if impact.NetLoss != 0 {
		t.Errorf("net loss should be 0 with full coverage: got %.2f", impact.NetLoss)
	}
}

// ---------- expected loss ----------

func TestExpectedLoss(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "ELTest",
		GrossExposure:   10_000_000,
		NettingEligible: 6_000_000, // post-netting = 4M
		RecoveryRate:    0.4,       // LGD = 0.6
		// No Merton data: fallback PD = 0.02.
	})

	impact, err := dm.ModelDefault("ELTest")
	if err != nil {
		t.Fatal(err)
	}

	// EL = PD * LGD * EAD = 0.02 * 0.6 * 4M = $48,000.
	wantEL := 0.02 * 0.6 * 4_000_000.0
	if math.Abs(impact.ExpectedLoss-wantEL) > 1 {
		t.Errorf("expected loss: want %.2f, got %.2f", wantEL, impact.ExpectedLoss)
	}
}

// ---------- cross-default errors ----------

func TestAddCrossDefault_MissingParties(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{Counterparty: "A", GrossExposure: 1_000_000})

	err := dm.AddCrossDefault(CrossDefaultTrigger{
		Counterparty:  "A",
		AffectedParty: "B", // doesn't exist
	})
	if err == nil {
		t.Error("expected error for missing affected party")
	}

	err = dm.AddCrossDefault(CrossDefaultTrigger{
		Counterparty:  "X", // doesn't exist
		AffectedParty: "A",
	})
	if err == nil {
		t.Error("expected error for missing counterparty")
	}
}

// ---------- model default errors ----------

func TestModelDefault_NotFound(t *testing.T) {
	dm := NewDefaultModeler()
	_, err := dm.ModelDefault("ghost")
	if err == nil {
		t.Error("expected error for nonexistent counterparty")
	}
}

// ---------- stress test errors ----------

func TestStressTest_Empty(t *testing.T) {
	dm := NewDefaultModeler()
	_, err := dm.StressTest(nil)
	if err == nil {
		t.Error("expected error for empty stress test")
	}
}

func TestStressTest_NotFound(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{Counterparty: "A", GrossExposure: 1_000_000})
	_, err := dm.StressTest([]string{"A", "Z"})
	if err == nil {
		t.Error("expected error for nonexistent counterparty")
	}
}

// ---------- dual default cascade filtering ----------

func TestStressTest_DualDefaultCascadeFiltering(t *testing.T) {
	// When both A and B default, cascade from A->B should be removed
	// (B is already defaulting).
	dm := NewDefaultModeler()

	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "A",
		GrossExposure: 10_000_000,
	})
	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "B",
		GrossExposure: 5_000_000,
	})

	dm.AddCrossDefault(CrossDefaultTrigger{
		Counterparty:   "A",
		AffectedParty:  "B",
		TriggerType:    "full",
		ImpactFraction: 0.5,
	})

	result, err := dm.StressTest([]string{"A", "B"})
	if err != nil {
		t.Fatal(err)
	}

	// A's impact should have 0 cascade impacts (B is already defaulting).
	for _, imp := range result.Impacts {
		if imp.Counterparty == "A" && len(imp.CascadeImpacts) > 0 {
			t.Errorf("dual default: A should have 0 cascade impacts when B also defaults, got %d",
				len(imp.CascadeImpacts))
		}
	}
}

// ---------- top exposures ----------

func TestTopExposures(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{Counterparty: "Small", GrossExposure: 1_000_000})
	dm.AddExposure(CounterpartyExposure{Counterparty: "Large", GrossExposure: 10_000_000})
	dm.AddExposure(CounterpartyExposure{Counterparty: "Medium", GrossExposure: 5_000_000})

	top := dm.TopExposures(2)
	if len(top) != 2 {
		t.Fatalf("want 2, got %d", len(top))
	}
	if top[0].Counterparty != "Large" {
		t.Errorf("first should be Large, got %s", top[0].Counterparty)
	}
	if top[1].Counterparty != "Medium" {
		t.Errorf("second should be Medium, got %s", top[1].Counterparty)
	}
}

// ---------- confidence estimation ----------

func TestConfidence_FullData(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:    "FullData",
		GrossExposure:   5_000_000,
		NettingEligible: 2_000_000,
		CollateralHeld:  1_000_000,
		AssetValue:      50_000_000,
		DebtFaceValue:   20_000_000,
		AssetVolatility: 0.25,
	})

	impact, err := dm.ModelDefault("FullData")
	if err != nil {
		t.Fatal(err)
	}

	// Full data: base 0.5 + merton 0.3 + netting 0.1 + collateral 0.1 = 1.0.
	if impact.Confidence != 1.0 {
		t.Errorf("full data confidence: want 1.0, got %.2f", impact.Confidence)
	}
}

func TestConfidence_MinimalData(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "MinData",
		GrossExposure: 5_000_000,
	})

	impact, err := dm.ModelDefault("MinData")
	if err != nil {
		t.Fatal(err)
	}

	// Minimal data: base 0.5 only.
	if impact.Confidence != 0.5 {
		t.Errorf("minimal data confidence: want 0.5, got %.2f", impact.Confidence)
	}
}

// ---------- default recovery rate ----------

func TestDefaultRecoveryRate(t *testing.T) {
	dm := NewDefaultModeler()
	dm.AddExposure(CounterpartyExposure{
		Counterparty:  "NoRecovery",
		GrossExposure: 1_000_000,
		// RecoveryRate not set: should default to 0.4.
	})

	exp := dm.Exposures["NoRecovery"]
	if exp.RecoveryRate != 0.4 {
		t.Errorf("default recovery rate: want 0.4, got %.2f", exp.RecoveryRate)
	}
}
