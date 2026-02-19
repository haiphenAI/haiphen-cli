package supply

import (
	"fmt"
	"math"
	"sort"
)

// ---------- domain types ----------

// Exposure represents a counterparty's share of total volume/value.
type Exposure struct {
	Counterparty   string  `json:"counterparty"`
	VolumePct      float64 `json:"volume_pct"`       // percentage of total volume (0-100)
	AssetValue     float64 `json:"asset_value"`       // USD value of exposure
	SettlementFlow float64 `json:"settlement_flow"`   // daily settlement flow USD
	Category       string  `json:"category,omitempty"` // e.g. "broker", "custodian", "vendor"
}

// SPOFEntry identifies a single-point-of-failure counterparty.
type SPOFEntry struct {
	Counterparty string  `json:"counterparty"`
	VolumePct    float64 `json:"volume_pct"`
	Reason       string  `json:"reason"`
}

// RedistributionStep describes how volume would be redistributed if a
// counterparty fails.
type RedistributionStep struct {
	FromCounterparty string  `json:"from_counterparty"`
	ToCounterparty   string  `json:"to_counterparty"`
	VolumePct        float64 `json:"volume_pct"`
	EstDelayDays     float64 `json:"est_delay_days"`
}

// ConcentrationReport is the output of the HHI-based concentration analysis.
type ConcentrationReport struct {
	HHI                float64              `json:"hhi"`
	NormalizedHHI      float64              `json:"normalized_hhi"` // (HHI - 1/N) / (1 - 1/N) scaled to 0-10000
	SPOFList           []SPOFEntry          `json:"spof_list"`
	MaxExposurePct     float64              `json:"max_exposure_pct"`
	RedistributionPlan []RedistributionStep `json:"redistribution_plan"`
	RiskLevel          string               `json:"risk_level"` // "low", "moderate", "high"
	CounterpartyCount  int                  `json:"counterparty_count"`
	TopCounterparty    string               `json:"top_counterparty"`
}

// ConcentrationThresholds defines alerting thresholds for HHI values.
// US DOJ uses: < 1500 (unconcentrated), 1500-2500 (moderately concentrated),
// > 2500 (highly concentrated).
type ConcentrationThresholds struct {
	HighHHI          float64 `json:"high_hhi"`
	ModerateHHI      float64 `json:"moderate_hhi"`
	SPOFVolumePct    float64 `json:"spof_volume_pct"`    // volume pct above which a counterparty is flagged as SPOF
	MaxAcceptablePct float64 `json:"max_acceptable_pct"` // max acceptable single-counterparty volume
}

// DefaultConcentrationThresholds returns the standard DOJ-inspired thresholds.
func DefaultConcentrationThresholds() ConcentrationThresholds {
	return ConcentrationThresholds{
		HighHHI:          2500,
		ModerateHHI:      1500,
		SPOFVolumePct:    40,
		MaxAcceptablePct: 50,
	}
}

// ---------- analyzer ----------

// ConcentrationAnalyzer computes HHI and identifies concentration risks.
type ConcentrationAnalyzer struct {
	Thresholds ConcentrationThresholds
	Scorer     *Scorer // optional: for risk-weighted analysis
}

// NewConcentrationAnalyzer creates an analyzer with default thresholds.
func NewConcentrationAnalyzer() *ConcentrationAnalyzer {
	return &ConcentrationAnalyzer{
		Thresholds: DefaultConcentrationThresholds(),
	}
}

// NewConcentrationAnalyzerWithScorer creates an analyzer linked to a risk scorer.
func NewConcentrationAnalyzerWithScorer(scorer *Scorer) *ConcentrationAnalyzer {
	return &ConcentrationAnalyzer{
		Thresholds: DefaultConcentrationThresholds(),
		Scorer:     scorer,
	}
}

// Analyze computes the full concentration report for a set of exposures.
func (ca *ConcentrationAnalyzer) Analyze(exposures []Exposure) (ConcentrationReport, error) {
	if len(exposures) == 0 {
		return ConcentrationReport{}, fmt.Errorf("no exposures provided")
	}

	// Normalize volume percentages to sum to 100.
	normalized := ca.normalizeVolumes(exposures)

	// Compute HHI.
	hhi := computeHHI(normalized)
	normalizedHHI := computeNormalizedHHI(hhi, len(normalized))

	// Identify SPOFs.
	spofs := ca.identifySPOFs(normalized)

	// Find max exposure.
	maxPct, topName := ca.maxExposure(normalized)

	// Compute risk level.
	riskLevel := ca.riskLevel(hhi)

	// Build redistribution plan for the largest counterparty.
	redistPlan := ca.buildRedistributionPlan(normalized, topName)

	return ConcentrationReport{
		HHI:                math.Round(hhi*100) / 100,
		NormalizedHHI:      math.Round(normalizedHHI*100) / 100,
		SPOFList:           spofs,
		MaxExposurePct:     math.Round(maxPct*100) / 100,
		RedistributionPlan: redistPlan,
		RiskLevel:          riskLevel,
		CounterpartyCount:  len(normalized),
		TopCounterparty:    topName,
	}, nil
}

// AnalyzeByCategory groups exposures by category and computes per-category
// HHI. Returns a map of category to ConcentrationReport.
func (ca *ConcentrationAnalyzer) AnalyzeByCategory(exposures []Exposure) (map[string]ConcentrationReport, error) {
	if len(exposures) == 0 {
		return nil, fmt.Errorf("no exposures provided")
	}

	grouped := make(map[string][]Exposure)
	for _, e := range exposures {
		cat := e.Category
		if cat == "" {
			cat = "uncategorized"
		}
		grouped[cat] = append(grouped[cat], e)
	}

	results := make(map[string]ConcentrationReport)
	for cat, exps := range grouped {
		report, err := ca.Analyze(exps)
		if err != nil {
			return nil, fmt.Errorf("category %s: %w", cat, err)
		}
		results[cat] = report
	}
	return results, nil
}

// SimulateFailure models the impact of a specific counterparty's failure.
// Returns the redistribution plan and estimated total settlement delay.
func (ca *ConcentrationAnalyzer) SimulateFailure(exposures []Exposure, failedCounterparty string) ([]RedistributionStep, float64, error) {
	found := false
	for _, e := range exposures {
		if e.Counterparty == failedCounterparty {
			found = true
			break
		}
	}
	if !found {
		return nil, 0, fmt.Errorf("counterparty %q not found in exposures", failedCounterparty)
	}

	normalized := ca.normalizeVolumes(exposures)
	plan := ca.buildRedistributionPlan(normalized, failedCounterparty)

	// Total delay is the max delay across all redistribution steps.
	var maxDelay float64
	for _, step := range plan {
		if step.EstDelayDays > maxDelay {
			maxDelay = step.EstDelayDays
		}
	}

	return plan, maxDelay, nil
}

// ---------- HHI computation ----------

// computeHHI calculates the Herfindahl-Hirschman Index.
// HHI = sum of squared market shares (where shares are in percentage points).
// Range: [10000/N, 10000] where N is the number of participants.
// A monopoly has HHI = 10000. Perfect competition approaches 0.
func computeHHI(exposures []Exposure) float64 {
	hhi := 0.0
	for _, e := range exposures {
		hhi += e.VolumePct * e.VolumePct
	}
	return hhi
}

// computeNormalizedHHI normalizes HHI to a 0-10000 scale accounting for
// number of participants. This removes the floor effect from small N.
func computeNormalizedHHI(hhi float64, n int) float64 {
	if n <= 1 {
		return 10000
	}
	minHHI := 10000.0 / float64(n)
	maxHHI := 10000.0
	if maxHHI == minHHI {
		return 10000
	}
	normalized := (hhi - minHHI) / (maxHHI - minHHI) * 10000
	return math.Max(0, math.Min(10000, normalized))
}

// ---------- helpers ----------

// normalizeVolumes ensures volume percentages sum to 100.
func (ca *ConcentrationAnalyzer) normalizeVolumes(exposures []Exposure) []Exposure {
	total := 0.0
	for _, e := range exposures {
		total += e.VolumePct
	}
	if total == 0 {
		// Equal distribution if all zeros.
		equal := 100.0 / float64(len(exposures))
		result := make([]Exposure, len(exposures))
		for i, e := range exposures {
			result[i] = e
			result[i].VolumePct = equal
		}
		return result
	}

	result := make([]Exposure, len(exposures))
	scale := 100.0 / total
	for i, e := range exposures {
		result[i] = e
		result[i].VolumePct = e.VolumePct * scale
	}
	return result
}

func (ca *ConcentrationAnalyzer) identifySPOFs(exposures []Exposure) []SPOFEntry {
	var spofs []SPOFEntry
	for _, e := range exposures {
		if e.VolumePct >= ca.Thresholds.SPOFVolumePct {
			reason := fmt.Sprintf("controls %.1f%% of volume (threshold: %.0f%%)", e.VolumePct, ca.Thresholds.SPOFVolumePct)
			spofs = append(spofs, SPOFEntry{
				Counterparty: e.Counterparty,
				VolumePct:    math.Round(e.VolumePct*100) / 100,
				Reason:       reason,
			})
		}
	}
	// Sort by volume descending.
	sort.Slice(spofs, func(i, j int) bool {
		return spofs[i].VolumePct > spofs[j].VolumePct
	})
	return spofs
}

func (ca *ConcentrationAnalyzer) maxExposure(exposures []Exposure) (float64, string) {
	maxPct := 0.0
	maxName := ""
	for _, e := range exposures {
		if e.VolumePct > maxPct {
			maxPct = e.VolumePct
			maxName = e.Counterparty
		}
	}
	return maxPct, maxName
}

func (ca *ConcentrationAnalyzer) riskLevel(hhi float64) string {
	switch {
	case hhi >= ca.Thresholds.HighHHI:
		return "high"
	case hhi >= ca.Thresholds.ModerateHHI:
		return "moderate"
	default:
		return "low"
	}
}

// buildRedistributionPlan creates a plan for redistributing the volume of
// a failed counterparty proportionally across the remaining counterparties.
func (ca *ConcentrationAnalyzer) buildRedistributionPlan(exposures []Exposure, failedName string) []RedistributionStep {
	var failedVolume float64
	var remaining []Exposure
	for _, e := range exposures {
		if e.Counterparty == failedName {
			failedVolume = e.VolumePct
		} else {
			remaining = append(remaining, e)
		}
	}

	if failedVolume == 0 || len(remaining) == 0 {
		return nil
	}

	// Distribute proportionally to existing shares.
	totalRemaining := 0.0
	for _, e := range remaining {
		totalRemaining += e.VolumePct
	}

	var plan []RedistributionStep
	for _, e := range remaining {
		proportion := e.VolumePct / totalRemaining
		redistributed := failedVolume * proportion
		// Estimate delay: larger redistribution = longer settlement disruption.
		// Base: 1 day per 10% volume redistributed, min 0.5 days.
		delay := math.Max(0.5, redistributed/10.0)

		plan = append(plan, RedistributionStep{
			FromCounterparty: failedName,
			ToCounterparty:   e.Counterparty,
			VolumePct:        math.Round(redistributed*100) / 100,
			EstDelayDays:     math.Round(delay*100) / 100,
		})
	}

	// Sort by volume descending.
	sort.Slice(plan, func(i, j int) bool {
		return plan[i].VolumePct > plan[j].VolumePct
	})

	return plan
}
