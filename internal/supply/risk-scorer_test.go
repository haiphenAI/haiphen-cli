package supply

import (
	"math"
	"testing"
)

// ---------- acceptance criteria ----------

func TestAcceptanceCriteria_HighQualityBroker(t *testing.T) {
	// A+ rated broker with 99.9% uptime, 15% capital scores > 80.
	s := NewScorer()
	cp := Counterparty{
		Name:               "PrimeBroker",
		CreditRating:       "A+",
		CDSSpread:          50,
		SettlementFailRate: 0.001,
		UptimePct:          99.9,
		CapitalRatio:       15,
		RegulatoryActions:  nil,
	}

	result := s.Score(cp)

	if result.Composite <= 80 {
		t.Errorf("A+ broker with 99.9%% uptime and 15%% capital: want composite > 80, got %.2f", result.Composite)
	}
	if result.Tier != "low_risk" {
		t.Errorf("want tier low_risk, got %s", result.Tier)
	}
}

func TestAcceptanceCriteria_LowQualityBroker(t *testing.T) {
	// BB rated with 98% uptime, 8% capital scores < 50.
	s := NewScorer()
	cp := Counterparty{
		Name:               "RiskyBroker",
		CreditRating:       "BB",
		CDSSpread:          350,
		SettlementFailRate: 0.02,
		UptimePct:          98,
		CapitalRatio:       8,
		RegulatoryActions:  []string{"fine_2023", "warning_2024", "consent_order_2025"},
	}

	result := s.Score(cp)

	if result.Composite >= 50 {
		t.Errorf("BB broker with 98%% uptime and 8%% capital: want composite < 50, got %.2f", result.Composite)
	}
	if result.Tier != "high_risk" {
		t.Errorf("want tier high_risk, got %s", result.Tier)
	}
}

// ---------- credit scoring ----------

func TestCreditScoring(t *testing.T) {
	tests := []struct {
		name     string
		rating   string
		cds      float64
		wantMin  float64
		wantMax  float64
	}{
		{"AAA zero CDS", "AAA", 0, 100, 100},
		{"AAA high CDS", "AAA", 200, 89, 91},
		{"BB zero CDS", "BB", 0, 40, 40},
		{"CCC zero CDS", "CCC", 0, 10, 10},
		{"D zero CDS", "D", 0, 0, 0},
		{"unknown rating", "XYZ", 0, 50, 50},
	}

	s := NewScorer()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := Counterparty{
				Name:         "test",
				CreditRating: tt.rating,
				CDSSpread:    tt.cds,
			}
			score, _ := s.scoreCredit(cp)
			if score < tt.wantMin || score > tt.wantMax {
				t.Errorf("scoreCredit(%s, cds=%.0f): got %.2f, want [%.0f, %.0f]",
					tt.rating, tt.cds, score, tt.wantMin, tt.wantMax)
			}
		})
	}
}

// ---------- operational scoring ----------

func TestOperationalScoring(t *testing.T) {
	tests := []struct {
		name     string
		uptime   float64
		failRate float64
		wantMin  float64
		wantMax  float64
	}{
		{"perfect uptime no fails", 100, 0, 100, 100},
		{"99.9% uptime no fails", 99.9, 0, 99, 100},
		{"99% uptime 1% fail rate", 99, 0.01, 78, 80},
		{"95% uptime 5% fail rate", 95, 0.05, 0, 0},
	}

	s := NewScorer()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := Counterparty{
				Name:               "test",
				UptimePct:          tt.uptime,
				SettlementFailRate: tt.failRate,
			}
			score, _ := s.scoreOperational(cp)
			if score < tt.wantMin || score > tt.wantMax {
				t.Errorf("scoreOperational(uptime=%.1f, fail=%.3f): got %.2f, want [%.0f, %.0f]",
					tt.uptime, tt.failRate, score, tt.wantMin, tt.wantMax)
			}
		})
	}
}

// ---------- financial scoring ----------

func TestFinancialScoring(t *testing.T) {
	tests := []struct {
		name    string
		capital float64
		want    float64
	}{
		{"above 15%", 20, 100},
		{"exactly 15%", 15, 100},
		{"12.5% (mid-range high)", 12.5, 87.5},
		{"10%", 10, 75},
		{"7.5% (mid-range mid)", 7.5, 62.5},
		{"5%", 5, 50},
		{"2.5% (below 5%)", 2.5, 25},
		{"0%", 0, 0},
		{"negative", -5, 0},
	}

	s := NewScorer()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := Counterparty{Name: "test", CapitalRatio: tt.capital}
			score, _ := s.scoreFinancial(cp)
			if math.Abs(score-tt.want) > 0.01 {
				t.Errorf("scoreFinancial(%.1f%%): got %.2f, want %.2f", tt.capital, score, tt.want)
			}
		})
	}
}

// ---------- regulatory scoring ----------

func TestRegulatoryScoring(t *testing.T) {
	tests := []struct {
		name    string
		actions []string
		want    float64
	}{
		{"no actions", nil, 100},
		{"one action", []string{"fine"}, 85},
		{"three actions", []string{"fine", "warning", "suspension"}, 55},
		{"seven actions (floor)", []string{"a", "b", "c", "d", "e", "f", "g"}, 0},
	}

	s := NewScorer()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cp := Counterparty{Name: "test", RegulatoryActions: tt.actions}
			score, _ := s.scoreRegulatory(cp)
			if score != tt.want {
				t.Errorf("scoreRegulatory(%d actions): got %.2f, want %.2f",
					len(tt.actions), score, tt.want)
			}
		})
	}
}

// ---------- tier boundaries ----------

func TestTierBoundaries(t *testing.T) {
	tests := []struct {
		composite float64
		want      string
	}{
		{90, "low_risk"},
		{81, "low_risk"},
		{80, "moderate"},
		{50, "moderate"},
		{49.9, "high_risk"},
		{0, "high_risk"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := scoreTier(tt.composite)
			if got != tt.want {
				t.Errorf("scoreTier(%.1f): got %s, want %s", tt.composite, got, tt.want)
			}
		})
	}
}

// ---------- trend detection ----------

func TestTrend(t *testing.T) {
	s := NewScorer()

	// First score: no history → stable.
	cp := Counterparty{
		Name:         "TrendTest",
		CreditRating: "A",
		UptimePct:    99.9,
		CapitalRatio: 15,
	}
	r1 := s.Score(cp)
	if r1.Trend != "stable" {
		t.Errorf("first score: want trend=stable, got %s", r1.Trend)
	}

	// Degrade the counterparty significantly.
	cp.CreditRating = "BB"
	cp.CDSSpread = 500
	cp.UptimePct = 95
	cp.CapitalRatio = 3
	cp.RegulatoryActions = []string{"a", "b", "c"}
	r2 := s.Score(cp)
	if r2.Trend != "deteriorating" {
		t.Errorf("after degradation: want trend=deteriorating, got %s (composite: %.2f → %.2f)",
			r2.Trend, r1.Composite, r2.Composite)
	}

	// Improve the counterparty significantly.
	cp.CreditRating = "AAA"
	cp.CDSSpread = 0
	cp.UptimePct = 100
	cp.CapitalRatio = 25
	cp.RegulatoryActions = nil
	r3 := s.Score(cp)
	if r3.Trend != "improving" {
		t.Errorf("after improvement: want trend=improving, got %s (composite: %.2f → %.2f)",
			r3.Trend, r2.Composite, r3.Composite)
	}
}

// ---------- custom weights ----------

func TestCustomWeights(t *testing.T) {
	// All weight on credit → score should track credit closely.
	w := ScorerWeights{Credit: 1.0, Operational: 0, Financial: 0, Regulatory: 0}
	s := NewScorerWithWeights(w)

	cp := Counterparty{
		Name:         "CreditOnly",
		CreditRating: "AAA",
		CDSSpread:    0,
		UptimePct:    50, // bad, but should not matter
		CapitalRatio: 1,  // bad, but should not matter
	}

	result := s.Score(cp)
	if result.Composite != 100 {
		t.Errorf("all weight on credit, AAA: want 100, got %.2f", result.Composite)
	}
}

// ---------- batch scoring ----------

func TestScoreBatch(t *testing.T) {
	s := NewScorer()

	cps := []Counterparty{
		{Name: "Best", CreditRating: "AAA", UptimePct: 100, CapitalRatio: 20},
		{Name: "Worst", CreditRating: "CCC", CDSSpread: 500, UptimePct: 90, CapitalRatio: 2, RegulatoryActions: []string{"a", "b", "c", "d"}},
		{Name: "Mid", CreditRating: "BBB", UptimePct: 99, CapitalRatio: 12},
	}

	results := s.ScoreBatch(cps)

	if len(results) != 3 {
		t.Fatalf("want 3 results, got %d", len(results))
	}

	// Should be sorted by composite ascending (highest risk first).
	if results[0].Composite >= results[1].Composite {
		t.Errorf("batch not sorted ascending: [0]=%.2f >= [1]=%.2f",
			results[0].Composite, results[1].Composite)
	}
	if results[1].Composite >= results[2].Composite {
		t.Errorf("batch not sorted ascending: [1]=%.2f >= [2]=%.2f",
			results[1].Composite, results[2].Composite)
	}

	// Verify names match expected ordering.
	if results[0].Counterparty != "Worst" {
		t.Errorf("highest risk should be Worst, got %s", results[0].Counterparty)
	}
	if results[2].Counterparty != "Best" {
		t.Errorf("lowest risk should be Best, got %s", results[2].Counterparty)
	}
}

// ---------- factor structure ----------

func TestFactorsPresent(t *testing.T) {
	s := NewScorer()
	cp := Counterparty{Name: "test", CreditRating: "A", UptimePct: 99, CapitalRatio: 10}
	result := s.Score(cp)

	if len(result.Factors) != 4 {
		t.Fatalf("want 4 factors, got %d", len(result.Factors))
	}

	expectedNames := map[string]bool{
		"credit": false, "operational": false, "financial": false, "regulatory": false,
	}
	for _, f := range result.Factors {
		if _, ok := expectedNames[f.Name]; !ok {
			t.Errorf("unexpected factor name: %s", f.Name)
		}
		expectedNames[f.Name] = true
		if f.Evidence == "" {
			t.Errorf("factor %s has empty evidence", f.Name)
		}
		if f.Score < 0 || f.Score > 100 {
			t.Errorf("factor %s score out of range: %.2f", f.Name, f.Score)
		}
	}
	for name, seen := range expectedNames {
		if !seen {
			t.Errorf("missing factor: %s", name)
		}
	}
}

// ---------- edge cases ----------

func TestScoreClampedTo0_100(t *testing.T) {
	s := NewScorer()
	// Extreme negative inputs should not produce scores outside [0, 100].
	cp := Counterparty{
		Name:               "Extreme",
		CreditRating:       "D",
		CDSSpread:          10000,
		SettlementFailRate: 1.0,
		UptimePct:          0,
		CapitalRatio:       -100,
		RegulatoryActions:  make([]string, 20),
	}

	result := s.Score(cp)
	if result.Composite < 0 || result.Composite > 100 {
		t.Errorf("composite out of bounds: %.2f", result.Composite)
	}
	for _, f := range result.Factors {
		if f.Score < 0 || f.Score > 100 {
			t.Errorf("factor %s score out of bounds: %.2f", f.Name, f.Score)
		}
	}
}
