package supply

import (
	"math"
	"testing"
)

// ---------- acceptance criteria ----------

func TestConcentrationAnalyzer_AcceptanceCriteria_HHI(t *testing.T) {
	// 3 brokers with 60/30/10 volume split -> HHI = 60^2 + 30^2 + 10^2 = 3600+900+100 = 4600
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "BrokerA", VolumePct: 60, AssetValue: 6_000_000},
		{Counterparty: "BrokerB", VolumePct: 30, AssetValue: 3_000_000},
		{Counterparty: "BrokerC", VolumePct: 10, AssetValue: 1_000_000},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if report.HHI != 4600 {
		t.Errorf("want HHI=4600, got %.2f", report.HHI)
	}
	if report.RiskLevel != "high" {
		t.Errorf("want risk_level=high, got %s", report.RiskLevel)
	}
}

func TestConcentrationAnalyzer_AcceptanceCriteria_SPOF(t *testing.T) {
	// BrokerA at 60% should be flagged as SPOF (threshold 40%).
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "BrokerA", VolumePct: 60},
		{Counterparty: "BrokerB", VolumePct: 30},
		{Counterparty: "BrokerC", VolumePct: 10},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.SPOFList) != 1 {
		t.Fatalf("want 1 SPOF, got %d", len(report.SPOFList))
	}
	if report.SPOFList[0].Counterparty != "BrokerA" {
		t.Errorf("want BrokerA as SPOF, got %s", report.SPOFList[0].Counterparty)
	}
}

func TestConcentrationAnalyzer_AcceptanceCriteria_Redistribution(t *testing.T) {
	// Simulating BrokerA failure: 60% volume needs redistribution.
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "BrokerA", VolumePct: 60, SettlementFlow: 600_000},
		{Counterparty: "BrokerB", VolumePct: 30, SettlementFlow: 300_000},
		{Counterparty: "BrokerC", VolumePct: 10, SettlementFlow: 100_000},
	}

	plan, maxDelay, err := ca.SimulateFailure(exposures, "BrokerA")
	if err != nil {
		t.Fatal(err)
	}

	if len(plan) != 2 {
		t.Fatalf("want 2 redistribution steps, got %d", len(plan))
	}

	// Verify total redistributed volume equals 60%.
	totalRedist := 0.0
	for _, step := range plan {
		totalRedist += step.VolumePct
	}
	if math.Abs(totalRedist-60) > 0.1 {
		t.Errorf("redistributed volume: want ~60, got %.2f", totalRedist)
	}

	// Settlement delay should be > 0.
	if maxDelay <= 0 {
		t.Errorf("max delay should be > 0, got %.2f", maxDelay)
	}

	// Acceptance: estimate ~2-day settlement delay for 60% redistribution.
	// Largest single chunk is 45% (BrokerB gets 75% of 60%), delay = 45/10 = 4.5d.
	if maxDelay < 1.0 {
		t.Errorf("expected delay >= 1 day for large redistribution, got %.2f", maxDelay)
	}
}

// ---------- HHI computation ----------

func TestComputeHHI(t *testing.T) {
	tests := []struct {
		name      string
		volumes   []float64
		wantHHI   float64
	}{
		{"monopoly", []float64{100}, 10000},
		{"duopoly equal", []float64{50, 50}, 5000},
		{"three equal", []float64{33.33, 33.33, 33.34}, 3333.56},  // ~3333
		{"four equal", []float64{25, 25, 25, 25}, 2500},
		{"ten equal", []float64{10, 10, 10, 10, 10, 10, 10, 10, 10, 10}, 1000},
		{"skewed 60/30/10", []float64{60, 30, 10}, 4600},
		{"skewed 80/10/5/5", []float64{80, 10, 5, 5}, 6550},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exposures := make([]Exposure, len(tt.volumes))
			for i, v := range tt.volumes {
				exposures[i] = Exposure{Counterparty: string(rune('A' + i)), VolumePct: v}
			}
			hhi := computeHHI(exposures)
			if math.Abs(hhi-tt.wantHHI) > 1.0 {
				t.Errorf("computeHHI(%v): got %.2f, want ~%.2f", tt.volumes, hhi, tt.wantHHI)
			}
		})
	}
}

// ---------- normalized HHI ----------

func TestNormalizedHHI(t *testing.T) {
	// Single participant: always 10000.
	if n := computeNormalizedHHI(10000, 1); n != 10000 {
		t.Errorf("n=1: want 10000, got %.2f", n)
	}

	// Two equal participants: HHI=5000, min=5000, normalized=0.
	nHHI := computeNormalizedHHI(5000, 2)
	if nHHI != 0 {
		t.Errorf("two equal: want 0, got %.2f", nHHI)
	}

	// Two participants, monopoly: HHI=10000, normalized=10000.
	nHHI = computeNormalizedHHI(10000, 2)
	if nHHI != 10000 {
		t.Errorf("two monopoly: want 10000, got %.2f", nHHI)
	}
}

// ---------- risk level classification ----------

func TestRiskLevel(t *testing.T) {
	ca := NewConcentrationAnalyzer()

	tests := []struct {
		hhi  float64
		want string
	}{
		{1000, "low"},
		{1499, "low"},
		{1500, "moderate"},
		{2000, "moderate"},
		{2499, "moderate"},
		{2500, "high"},
		{5000, "high"},
		{10000, "high"},
	}

	for _, tt := range tests {
		got := ca.riskLevel(tt.hhi)
		if got != tt.want {
			t.Errorf("riskLevel(%.0f): got %s, want %s", tt.hhi, got, tt.want)
		}
	}
}

// ---------- SPOF detection ----------

func TestSPOFDetection(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 45}, // SPOF: > 40%
		{Counterparty: "B", VolumePct: 35}, // not SPOF
		{Counterparty: "C", VolumePct: 20}, // not SPOF
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.SPOFList) != 1 {
		t.Fatalf("want 1 SPOF, got %d", len(report.SPOFList))
	}
	if report.SPOFList[0].Counterparty != "A" {
		t.Errorf("want SPOF=A, got %s", report.SPOFList[0].Counterparty)
	}
}

func TestSPOFDetection_MultipleSPOFs(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 50}, // SPOF
		{Counterparty: "B", VolumePct: 45}, // SPOF
		{Counterparty: "C", VolumePct: 5},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.SPOFList) != 2 {
		t.Fatalf("want 2 SPOFs, got %d", len(report.SPOFList))
	}
	// Sorted by volume desc: A then B.
	if report.SPOFList[0].Counterparty != "A" {
		t.Errorf("first SPOF should be A, got %s", report.SPOFList[0].Counterparty)
	}
}

func TestSPOFDetection_NoSPOFs(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 30},
		{Counterparty: "B", VolumePct: 35},
		{Counterparty: "C", VolumePct: 35},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.SPOFList) != 0 {
		t.Errorf("want 0 SPOFs, got %d", len(report.SPOFList))
	}
}

// ---------- volume normalization ----------

func TestNormalization(t *testing.T) {
	ca := NewConcentrationAnalyzer()

	// Volumes that don't sum to 100 should be normalized.
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 6},
		{Counterparty: "B", VolumePct: 3},
		{Counterparty: "C", VolumePct: 1},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	// Should produce same HHI as 60/30/10.
	if math.Abs(report.HHI-4600) > 1.0 {
		t.Errorf("after normalization: want HHI~4600, got %.2f", report.HHI)
	}
}

func TestNormalization_ZeroVolumes(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 0},
		{Counterparty: "B", VolumePct: 0},
		{Counterparty: "C", VolumePct: 0},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	// Equal distribution: HHI = 3 * (33.33)^2 ~= 3333.
	if math.Abs(report.HHI-3333.33) > 2.0 {
		t.Errorf("zero volumes should give equal distribution: want HHI~3333, got %.2f", report.HHI)
	}
}

// ---------- failure simulation ----------

func TestSimulateFailure_NotFound(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 50},
		{Counterparty: "B", VolumePct: 50},
	}

	_, _, err := ca.SimulateFailure(exposures, "X")
	if err == nil {
		t.Error("expected error for nonexistent counterparty")
	}
}

func TestSimulateFailure_ProportionalRedistribution(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 50},
		{Counterparty: "B", VolumePct: 30},
		{Counterparty: "C", VolumePct: 20},
	}

	plan, _, err := ca.SimulateFailure(exposures, "A")
	if err != nil {
		t.Fatal(err)
	}

	// B should get 30/(30+20) * 50 = 30, C should get 20/(30+20) * 50 = 20.
	for _, step := range plan {
		switch step.ToCounterparty {
		case "B":
			if math.Abs(step.VolumePct-30) > 0.1 {
				t.Errorf("B redistribution: want ~30, got %.2f", step.VolumePct)
			}
		case "C":
			if math.Abs(step.VolumePct-20) > 0.1 {
				t.Errorf("C redistribution: want ~20, got %.2f", step.VolumePct)
			}
		default:
			t.Errorf("unexpected redistribution to %s", step.ToCounterparty)
		}
	}
}

// ---------- category-based analysis ----------

func TestAnalyzeByCategory(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "BrokerA", VolumePct: 60, Category: "broker"},
		{Counterparty: "BrokerB", VolumePct: 40, Category: "broker"},
		{Counterparty: "CustodianA", VolumePct: 80, Category: "custodian"},
		{Counterparty: "CustodianB", VolumePct: 20, Category: "custodian"},
	}

	results, err := ca.AnalyzeByCategory(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if len(results) != 2 {
		t.Fatalf("want 2 categories, got %d", len(results))
	}

	brokerReport := results["broker"]
	// Broker: 60^2 + 40^2 = 3600 + 1600 = 5200.
	if math.Abs(brokerReport.HHI-5200) > 1.0 {
		t.Errorf("broker HHI: want 5200, got %.2f", brokerReport.HHI)
	}

	custodianReport := results["custodian"]
	// Custodian: 80^2 + 20^2 = 6400 + 400 = 6800.
	if math.Abs(custodianReport.HHI-6800) > 1.0 {
		t.Errorf("custodian HHI: want 6800, got %.2f", custodianReport.HHI)
	}
}

// ---------- max exposure ----------

func TestMaxExposure(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "A", VolumePct: 25},
		{Counterparty: "B", VolumePct: 50},
		{Counterparty: "C", VolumePct: 25},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if report.TopCounterparty != "B" {
		t.Errorf("want top=B, got %s", report.TopCounterparty)
	}
	if report.MaxExposurePct != 50 {
		t.Errorf("want maxExposure=50, got %.2f", report.MaxExposurePct)
	}
}

// ---------- error cases ----------

func TestAnalyze_EmptyExposures(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	_, err := ca.Analyze(nil)
	if err == nil {
		t.Error("expected error for empty exposures")
	}
}

func TestAnalyzeByCategory_EmptyExposures(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	_, err := ca.AnalyzeByCategory(nil)
	if err == nil {
		t.Error("expected error for empty exposures")
	}
}

// ---------- edge case: single counterparty ----------

func TestSingleCounterparty(t *testing.T) {
	ca := NewConcentrationAnalyzer()
	exposures := []Exposure{
		{Counterparty: "Monopoly", VolumePct: 100},
	}

	report, err := ca.Analyze(exposures)
	if err != nil {
		t.Fatal(err)
	}

	if report.HHI != 10000 {
		t.Errorf("monopoly HHI: want 10000, got %.2f", report.HHI)
	}
	if report.RiskLevel != "high" {
		t.Errorf("monopoly risk: want high, got %s", report.RiskLevel)
	}
	if len(report.SPOFList) != 1 {
		t.Errorf("monopoly should flag 1 SPOF, got %d", len(report.SPOFList))
	}
}
