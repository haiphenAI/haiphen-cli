package supply

import (
	"fmt"
	"math"
	"strings"
)

// ---------- domain types ----------

// Counterparty represents a trading counterparty or service provider whose
// risk profile is being assessed across credit, operational, financial, and
// regulatory dimensions.
type Counterparty struct {
	Name              string   `json:"name"`
	CreditRating      string   `json:"credit_rating"`       // e.g. "AAA", "AA+", "BB", "CCC"
	CDSSpread         float64  `json:"cds_spread"`           // basis points
	SettlementFailRate float64 `json:"settlement_fail_rate"` // 0.0–1.0
	UptimePct         float64  `json:"uptime_pct"`           // e.g. 99.9
	CapitalRatio      float64  `json:"capital_ratio"`        // percentage, e.g. 15.0
	RegulatoryActions []string `json:"regulatory_actions"`
}

// Factor is a single dimension of the composite risk assessment.
type Factor struct {
	Name     string  `json:"name"`
	Score    float64 `json:"score"`
	Weight   float64 `json:"weight"`
	Evidence string  `json:"evidence"`
}

// RiskScore is the output of the multi-factor counterparty risk scorer.
type RiskScore struct {
	Counterparty string   `json:"counterparty"`
	Composite    float64  `json:"composite"`
	Factors      []Factor `json:"factors"`
	Tier         string   `json:"tier"`  // "low_risk", "moderate", "high_risk"
	Trend        string   `json:"trend"` // "stable", "improving", "deteriorating"
}

// ---------- weights ----------

// ScorerWeights configures the relative importance of each risk dimension.
type ScorerWeights struct {
	Credit      float64 `json:"credit"`
	Operational float64 `json:"operational"`
	Financial   float64 `json:"financial"`
	Regulatory  float64 `json:"regulatory"`
}

// DefaultWeights returns the standard weight configuration.
func DefaultWeights() ScorerWeights {
	return ScorerWeights{
		Credit:      0.35,
		Operational: 0.25,
		Financial:   0.25,
		Regulatory:  0.15,
	}
}

// ---------- scorer ----------

// Scorer computes multi-factor counterparty risk scores.
type Scorer struct {
	Weights ScorerWeights
	// previous stores prior composite scores for trend detection.
	previous map[string]float64
}

// NewScorer creates a Scorer with default weights.
func NewScorer() *Scorer {
	return &Scorer{
		Weights:  DefaultWeights(),
		previous: make(map[string]float64),
	}
}

// NewScorerWithWeights creates a Scorer with custom weights.
func NewScorerWithWeights(w ScorerWeights) *Scorer {
	return &Scorer{
		Weights:  w,
		previous: make(map[string]float64),
	}
}

// Score computes the composite risk score for a counterparty.
func (s *Scorer) Score(cp Counterparty) RiskScore {
	creditScore, creditEvidence := s.scoreCredit(cp)
	opsScore, opsEvidence := s.scoreOperational(cp)
	finScore, finEvidence := s.scoreFinancial(cp)
	regScore, regEvidence := s.scoreRegulatory(cp)

	factors := []Factor{
		{Name: "credit", Score: creditScore, Weight: s.Weights.Credit, Evidence: creditEvidence},
		{Name: "operational", Score: opsScore, Weight: s.Weights.Operational, Evidence: opsEvidence},
		{Name: "financial", Score: finScore, Weight: s.Weights.Financial, Evidence: finEvidence},
		{Name: "regulatory", Score: regScore, Weight: s.Weights.Regulatory, Evidence: regEvidence},
	}

	composite := 0.0
	for _, f := range factors {
		composite += f.Score * f.Weight
	}
	// Clamp to [0, 100].
	composite = math.Max(0, math.Min(100, composite))

	tier := scoreTier(composite)
	trend := s.computeTrend(cp.Name, composite)

	// Store for future trend comparisons.
	s.previous[cp.Name] = composite

	return RiskScore{
		Counterparty: cp.Name,
		Composite:    math.Round(composite*100) / 100,
		Factors:      factors,
		Tier:         tier,
		Trend:        trend,
	}
}

// ScoreBatch scores multiple counterparties and returns results sorted by
// composite score (lowest first, i.e. highest risk first).
func (s *Scorer) ScoreBatch(cps []Counterparty) []RiskScore {
	results := make([]RiskScore, len(cps))
	for i, cp := range cps {
		results[i] = s.Score(cp)
	}
	// Sort by composite ascending (highest risk first).
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[j].Composite < results[i].Composite {
				results[i], results[j] = results[j], results[i]
			}
		}
	}
	return results
}

// ---------- credit scoring ----------

// creditRatingScores maps letter ratings to base scores.
var creditRatingScores = map[string]float64{
	"AAA":  100,
	"AA+":  95,
	"AA":   90,
	"AA-":  85,
	"A+":   80,
	"A":    75,
	"A-":   70,
	"BBB+": 65,
	"BBB":  60,
	"BBB-": 55,
	"BB+":  45,
	"BB":   40,
	"BB-":  35,
	"B+":   25,
	"B":    20,
	"B-":   15,
	"CCC":  10,
	"CC":   5,
	"C":    3,
	"D":    0,
}

func (s *Scorer) scoreCredit(cp Counterparty) (float64, string) {
	base, ok := creditRatingScores[strings.ToUpper(cp.CreditRating)]
	if !ok {
		base = 50 // unknown rating defaults to mid-range
	}

	// CDS spread adjustment: higher spread = higher perceived risk.
	// Every 100bp of CDS spread reduces the score by 5 points.
	cdsAdjustment := cp.CDSSpread / 100.0 * 5.0
	score := math.Max(0, base-cdsAdjustment)
	score = math.Min(100, score)

	evidence := fmt.Sprintf("rating=%s base=%.0f cds_spread=%.0fbp adj=-%.1f",
		cp.CreditRating, base, cp.CDSSpread, cdsAdjustment)

	return math.Round(score*100) / 100, evidence
}

// ---------- operational scoring ----------

func (s *Scorer) scoreOperational(cp Counterparty) (float64, string) {
	// Base: uptime percentage mapped to 0-100 score.
	// 100% uptime = 100, 99% = 90 (each 0.1% costs ~10 points from perfect).
	uptimeScore := cp.UptimePct
	if uptimeScore > 100 {
		uptimeScore = 100
	}

	// Settlement fail rate penalty: each 1% fail rate costs 20 points.
	failPenalty := cp.SettlementFailRate * 100.0 * 20.0

	score := math.Max(0, uptimeScore-failPenalty)
	score = math.Min(100, score)

	evidence := fmt.Sprintf("uptime=%.1f%% fail_rate=%.2f%% penalty=-%.1f",
		cp.UptimePct, cp.SettlementFailRate*100, failPenalty)

	return math.Round(score*100) / 100, evidence
}

// ---------- financial scoring ----------

func (s *Scorer) scoreFinancial(cp Counterparty) (float64, string) {
	var score float64
	switch {
	case cp.CapitalRatio >= 15:
		score = 100
	case cp.CapitalRatio >= 10:
		// Linear interpolation: 10% → 75, 15% → 100.
		score = 75 + (cp.CapitalRatio-10)/5*25
	case cp.CapitalRatio >= 5:
		// Linear interpolation: 5% → 50, 10% → 75.
		score = 50 + (cp.CapitalRatio-5)/5*25
	default:
		// Linear interpolation: 0% → 0, 5% → 50.
		if cp.CapitalRatio <= 0 {
			score = 0
		} else {
			score = cp.CapitalRatio / 5 * 50
		}
	}

	score = math.Max(0, math.Min(100, score))

	evidence := fmt.Sprintf("capital_ratio=%.1f%%", cp.CapitalRatio)

	return math.Round(score*100) / 100, evidence
}

// ---------- regulatory scoring ----------

func (s *Scorer) scoreRegulatory(cp Counterparty) (float64, string) {
	actionCount := len(cp.RegulatoryActions)
	score := 100.0 - float64(actionCount)*15.0
	score = math.Max(0, score)

	evidence := fmt.Sprintf("actions=%d", actionCount)
	if actionCount > 0 {
		evidence += " items=[" + strings.Join(cp.RegulatoryActions, ", ") + "]"
	}

	return score, evidence
}

// ---------- tier & trend ----------

func scoreTier(composite float64) string {
	switch {
	case composite > 80:
		return "low_risk"
	case composite >= 50:
		return "moderate"
	default:
		return "high_risk"
	}
}

func (s *Scorer) computeTrend(name string, current float64) string {
	prev, ok := s.previous[name]
	if !ok {
		return "stable" // no history
	}
	delta := current - prev
	switch {
	case delta > 2:
		return "improving"
	case delta < -2:
		return "deteriorating"
	default:
		return "stable"
	}
}
