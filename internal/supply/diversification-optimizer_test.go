package supply

import (
	"math"
	"testing"
)

// ---------- acceptance criteria ----------

func TestDiversificationOptimizer_AcceptanceCriteria_HHIReduction(t *testing.T) {
	// Current HHI=4600 (3 brokers: 60/30/10) -> recommend target split -> HHI drops.
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40

	profiles := []CounterpartyProfile{
		{Name: "BrokerA", CurrentPct: 60, CreditQuality: 85, OperationalCap: 90, CostBasisBPS: 20, Jurisdiction: "US"},
		{Name: "BrokerB", CurrentPct: 30, CreditQuality: 80, OperationalCap: 85, CostBasisBPS: 25, Jurisdiction: "UK"},
		{Name: "BrokerC", CurrentPct: 10, CreditQuality: 75, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "EU"},
	}

	plan, err := opt.Optimize(profiles)
	if err != nil {
		t.Fatal(err)
	}

	if plan.CurrentHHI != 4600 {
		t.Errorf("current HHI: want 4600, got %.2f", plan.CurrentHHI)
	}

	// HHI should decrease after optimization.
	if plan.ProjectedHHI >= plan.CurrentHHI {
		t.Errorf("projected HHI should be < current: projected=%.2f current=%.2f",
			plan.ProjectedHHI, plan.CurrentHHI)
	}

	if plan.HHIReduction <= 0 {
		t.Errorf("HHI reduction should be > 0, got %.2f", plan.HHIReduction)
	}
}

func TestDiversificationOptimizer_AcceptanceCriteria_WithCandidate(t *testing.T) {
	// Add a new broker candidate and verify it's included in recommendations.
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40

	profiles := []CounterpartyProfile{
		{Name: "BrokerA", CurrentPct: 60, CreditQuality: 85, OperationalCap: 90, CostBasisBPS: 20, Jurisdiction: "US"},
		{Name: "BrokerB", CurrentPct: 30, CreditQuality: 80, OperationalCap: 85, CostBasisBPS: 25, Jurisdiction: "UK"},
		{Name: "BrokerC", CurrentPct: 10, CreditQuality: 75, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "EU"},
		{Name: "NewBrokerD", CurrentPct: 0, CreditQuality: 82, OperationalCap: 88, CostBasisBPS: 22, Jurisdiction: "SG", IsCandidate: true, MaxCapacityPct: 25},
	}

	plan, err := opt.Optimize(profiles)
	if err != nil {
		t.Fatal(err)
	}

	// Should have recommendations including adding NewBrokerD.
	foundAdd := false
	for _, rec := range plan.Recommendations {
		if rec.Action == "add" && rec.Counterparty == "NewBrokerD" {
			foundAdd = true
			if rec.TargetPct <= 0 {
				t.Errorf("NewBrokerD target pct should be > 0, got %.2f", rec.TargetPct)
			}
		}
	}
	if !foundAdd {
		t.Error("expected recommendation to add NewBrokerD")
	}
}

func TestDiversificationOptimizer_AcceptanceCriteria_MigrationPlan(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40

	profiles := []CounterpartyProfile{
		{Name: "BrokerA", CurrentPct: 60, CreditQuality: 85, OperationalCap: 90, CostBasisBPS: 20, Jurisdiction: "US"},
		{Name: "BrokerB", CurrentPct: 30, CreditQuality: 80, OperationalCap: 85, CostBasisBPS: 25, Jurisdiction: "UK"},
		{Name: "BrokerC", CurrentPct: 10, CreditQuality: 75, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "EU"},
	}

	plan, err := opt.Optimize(profiles)
	if err != nil {
		t.Fatal(err)
	}

	// Should have migration timeline.
	if len(plan.MigrationTimeline) == 0 {
		t.Error("expected non-empty migration timeline")
	}

	// Estimated cost should be > 0.
	if plan.EstimatedCostUSD <= 0 {
		t.Errorf("estimated cost should be > 0, got %.2f", plan.EstimatedCostUSD)
	}
}

// ---------- candidate scoring ----------

func TestScoreCandidate_4Dimensions(t *testing.T) {
	opt := NewDiversificationOptimizer()

	// High-quality candidate.
	highQuality := CounterpartyProfile{
		Name: "TopBroker", CreditQuality: 95, OperationalCap: 90,
		CostBasisBPS: 15, Jurisdiction: "US",
	}
	score := opt.ScoreCandidate(highQuality)
	if score.Composite < 80 {
		t.Errorf("high quality composite: want > 80, got %.2f", score.Composite)
	}

	// Low-quality candidate.
	lowQuality := CounterpartyProfile{
		Name: "RiskyBroker", CreditQuality: 30, OperationalCap: 40,
		CostBasisBPS: 90, Jurisdiction: "XX",
	}
	scoreLow := opt.ScoreCandidate(lowQuality)
	if scoreLow.Composite >= score.Composite {
		t.Errorf("low quality should score lower: low=%.2f high=%.2f",
			scoreLow.Composite, score.Composite)
	}
}

func TestScoreCandidate_JurisdictionBonus(t *testing.T) {
	opt := NewDiversificationOptimizer()

	us := opt.ScoreCandidate(CounterpartyProfile{
		Name: "US", CreditQuality: 80, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "US",
	})
	sg := opt.ScoreCandidate(CounterpartyProfile{
		Name: "SG", CreditQuality: 80, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "SG",
	})
	unknown := opt.ScoreCandidate(CounterpartyProfile{
		Name: "XX", CreditQuality: 80, OperationalCap: 80, CostBasisBPS: 30, Jurisdiction: "XX",
	})

	if us.JurisdictionScore <= sg.JurisdictionScore {
		t.Errorf("US should have higher jurisdiction score than SG: US=%.0f SG=%.0f",
			us.JurisdictionScore, sg.JurisdictionScore)
	}
	if sg.JurisdictionScore <= unknown.JurisdictionScore {
		t.Errorf("SG should have higher jurisdiction score than unknown: SG=%.0f XX=%.0f",
			sg.JurisdictionScore, unknown.JurisdictionScore)
	}
}

// ---------- already diversified ----------

func TestOptimize_AlreadyDiversified(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40

	// Equal split: HHI = 4 * 25^2 = 2500.
	profiles := []CounterpartyProfile{
		{Name: "A", CurrentPct: 25, CreditQuality: 80, OperationalCap: 85},
		{Name: "B", CurrentPct: 25, CreditQuality: 82, OperationalCap: 87},
		{Name: "C", CurrentPct: 25, CreditQuality: 78, OperationalCap: 83},
		{Name: "D", CurrentPct: 25, CreditQuality: 81, OperationalCap: 86},
	}

	plan, err := opt.Optimize(profiles)
	if err != nil {
		t.Fatal(err)
	}

	// Already at target: should have minimal recommendations.
	if plan.CurrentHHI != 2500 {
		t.Errorf("current HHI: want 2500, got %.2f", plan.CurrentHHI)
	}

	// No changes needed because HHI <= target.
	significantChanges := 0
	for _, r := range plan.Recommendations {
		if math.Abs(r.DeltaPct) > 0.5 {
			significantChanges++
		}
	}
	if significantChanges > 0 {
		t.Errorf("already diversified: want 0 significant changes, got %d", significantChanges)
	}
}

// ---------- candidate filtering ----------

func TestFilterCandidates_BelowMinCredit(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MinCreditQuality = 60
	opt.Constraints.MaxCostBPS = 80

	candidates := []CounterpartyProfile{
		{Name: "Good", CreditQuality: 70, CostBasisBPS: 50, IsCandidate: true},
		{Name: "BadCredit", CreditQuality: 40, CostBasisBPS: 50, IsCandidate: true},
		{Name: "Expensive", CreditQuality: 70, CostBasisBPS: 90, IsCandidate: true},
	}

	filtered := opt.filterCandidates(candidates)
	if len(filtered) != 1 {
		t.Fatalf("want 1 valid candidate, got %d", len(filtered))
	}
	if filtered[0].Name != "Good" {
		t.Errorf("want Good, got %s", filtered[0].Name)
	}
}

// ---------- quality impact ----------

func TestQualityImpact(t *testing.T) {
	opt := NewDiversificationOptimizer()

	current := []CounterpartyProfile{
		{Name: "A", CurrentPct: 50, CreditQuality: 80},
		{Name: "B", CurrentPct: 50, CreditQuality: 80},
	}

	// Same quality.
	target := []CounterpartyProfile{
		{Name: "A", CurrentPct: 50, CreditQuality: 80},
		{Name: "B", CurrentPct: 50, CreditQuality: 80},
	}
	if qi := opt.assessQualityImpact(current, target); qi != "maintained" {
		t.Errorf("same quality: want maintained, got %s", qi)
	}

	// Improved quality.
	targetImproved := []CounterpartyProfile{
		{Name: "A", CurrentPct: 50, CreditQuality: 90},
		{Name: "B", CurrentPct: 50, CreditQuality: 90},
	}
	if qi := opt.assessQualityImpact(current, targetImproved); qi != "improved" {
		t.Errorf("improved quality: want improved, got %s", qi)
	}

	// Degraded quality.
	targetDegraded := []CounterpartyProfile{
		{Name: "A", CurrentPct: 50, CreditQuality: 60},
		{Name: "B", CurrentPct: 50, CreditQuality: 60},
	}
	if qi := opt.assessQualityImpact(current, targetDegraded); qi != "degraded" {
		t.Errorf("degraded quality: want degraded, got %s", qi)
	}
}

// ---------- constraint checking ----------

func TestConstraintCheck_Violations(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 30
	opt.Constraints.MinCounterparties = 4

	target := []CounterpartyProfile{
		{Name: "A", CurrentPct: 50, CreditQuality: 80}, // exceeds 30%
		{Name: "B", CurrentPct: 30, CreditQuality: 80},
		{Name: "C", CurrentPct: 20, CreditQuality: 80},
	}

	met, warnings := opt.checkConstraints(target)
	if met {
		t.Error("expected constraints not met")
	}
	if len(warnings) < 2 {
		t.Errorf("want at least 2 warnings (max%% + min counterparties), got %d", len(warnings))
	}
}

func TestConstraintCheck_AllMet(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40
	opt.Constraints.MinCounterparties = 3
	opt.Constraints.MinCreditQuality = 70

	target := []CounterpartyProfile{
		{Name: "A", CurrentPct: 35, CreditQuality: 80},
		{Name: "B", CurrentPct: 35, CreditQuality: 82},
		{Name: "C", CurrentPct: 30, CreditQuality: 78},
	}

	met, warnings := opt.checkConstraints(target)
	if !met {
		t.Errorf("expected constraints met, got warnings: %v", warnings)
	}
}

// ---------- error cases ----------

func TestOptimize_EmptyProfiles(t *testing.T) {
	opt := NewDiversificationOptimizer()
	_, err := opt.Optimize(nil)
	if err == nil {
		t.Error("expected error for empty profiles")
	}
}

func TestOptimize_NoCurrent(t *testing.T) {
	opt := NewDiversificationOptimizer()
	profiles := []CounterpartyProfile{
		{Name: "Candidate", IsCandidate: true},
	}
	_, err := opt.Optimize(profiles)
	if err == nil {
		t.Error("expected error when no current counterparties")
	}
}

// ---------- migration timeline ----------

func TestMigrationTimeline_WithNewCounterparty(t *testing.T) {
	opt := NewDiversificationOptimizer()
	opt.Constraints.MaxSinglePct = 40

	profiles := []CounterpartyProfile{
		{Name: "A", CurrentPct: 60, CreditQuality: 85, OperationalCap: 90, CostBasisBPS: 20, Jurisdiction: "US"},
		{Name: "B", CurrentPct: 40, CreditQuality: 80, OperationalCap: 85, CostBasisBPS: 25, Jurisdiction: "UK"},
		{Name: "NewC", CurrentPct: 0, CreditQuality: 78, OperationalCap: 82, CostBasisBPS: 28, Jurisdiction: "SG", IsCandidate: true},
	}

	plan, err := opt.Optimize(profiles)
	if err != nil {
		t.Fatal(err)
	}

	// Should include due diligence phase for new counterparty.
	hasDueDiligence := false
	for _, step := range plan.MigrationTimeline {
		if step.Description == "Counterparty due diligence and onboarding" {
			hasDueDiligence = true
		}
	}
	if !hasDueDiligence {
		t.Error("expected due diligence phase in timeline")
	}

	// Should have monitoring phase at the end.
	if len(plan.MigrationTimeline) > 0 {
		last := plan.MigrationTimeline[len(plan.MigrationTimeline)-1]
		if last.Description != "Monitor new allocation and verify settlement quality" {
			t.Errorf("last phase should be monitoring, got: %s", last.Description)
		}
	}
}

// ---------- HHI computation ----------

func TestOptimizerHHI(t *testing.T) {
	opt := NewDiversificationOptimizer()

	profiles := []CounterpartyProfile{
		{Name: "A", CurrentPct: 60},
		{Name: "B", CurrentPct: 30},
		{Name: "C", CurrentPct: 10},
	}

	hhi := opt.computeHHI(profiles)
	if math.Abs(hhi-4600) > 1 {
		t.Errorf("want HHI~4600, got %.2f", hhi)
	}
}

func TestOptimizerHHI_ZeroTotal(t *testing.T) {
	opt := NewDiversificationOptimizer()

	profiles := []CounterpartyProfile{
		{Name: "A", CurrentPct: 0},
		{Name: "B", CurrentPct: 0},
	}

	hhi := opt.computeHHI(profiles)
	if hhi != 10000 {
		t.Errorf("zero total: want 10000, got %.2f", hhi)
	}
}

// ---------- recommendation ordering ----------

func TestRecommendationOrdering(t *testing.T) {
	opt := NewDiversificationOptimizer()

	current := []CounterpartyProfile{
		{Name: "A", CurrentPct: 60, CreditQuality: 85},
		{Name: "B", CurrentPct: 30, CreditQuality: 80},
		{Name: "C", CurrentPct: 10, CreditQuality: 75},
	}

	target := []CounterpartyProfile{
		{Name: "A", CurrentPct: 35, CreditQuality: 85},
		{Name: "B", CurrentPct: 30, CreditQuality: 80},
		{Name: "C", CurrentPct: 15, CreditQuality: 75},
		{Name: "D", CurrentPct: 20, CreditQuality: 82},
	}

	recs := opt.buildRecommendations(current, target)

	// Decreases should come before adds/increases.
	if len(recs) > 0 && recs[0].Action != "decrease" {
		t.Errorf("first recommendation should be decrease, got %s", recs[0].Action)
	}
}
