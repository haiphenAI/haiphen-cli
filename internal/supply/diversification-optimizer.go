package supply

import (
	"fmt"
	"math"
	"sort"
)

// ---------- domain types ----------

// CounterpartyProfile describes a current or candidate counterparty
// with attributes relevant to diversification decisions.
type CounterpartyProfile struct {
	Name           string  `json:"name"`
	CurrentPct     float64 `json:"current_pct"`      // current volume allocation %
	CreditQuality  float64 `json:"credit_quality"`   // 0-100 score
	OperationalCap float64 `json:"operational_cap"`   // 0-100 operational capability score
	CostBasisBPS   float64 `json:"cost_basis_bps"`    // cost in basis points
	Jurisdiction   string  `json:"jurisdiction"`      // country/region
	IsCandidate    bool    `json:"is_candidate"`      // true if this is a potential new counterparty
	MaxCapacityPct float64 `json:"max_capacity_pct"`  // max volume this counterparty can handle (0 = no limit)
}

// DiversificationConstraints defines bounds on the optimization.
type DiversificationConstraints struct {
	MinCreditQuality  float64 `json:"min_credit_quality"`  // minimum credit quality for any counterparty
	MaxCostBPS        float64 `json:"max_cost_bps"`        // maximum acceptable cost in bps
	MaxSinglePct      float64 `json:"max_single_pct"`      // max % for any single counterparty
	MinCounterparties int     `json:"min_counterparties"`  // minimum number of counterparties
	TargetHHI         float64 `json:"target_hhi"`          // desired HHI level
}

// DefaultDiversificationConstraints returns sensible defaults.
func DefaultDiversificationConstraints() DiversificationConstraints {
	return DiversificationConstraints{
		MinCreditQuality:  50,
		MaxCostBPS:        100,
		MaxSinglePct:      40,
		MinCounterparties: 3,
		TargetHHI:         2500,
	}
}

// Recommendation describes a single action in the diversification plan.
type Recommendation struct {
	Action       string  `json:"action"`        // "increase", "decrease", "add", "remove"
	Counterparty string  `json:"counterparty"`
	CurrentPct   float64 `json:"current_pct"`
	TargetPct    float64 `json:"target_pct"`
	DeltaPct     float64 `json:"delta_pct"`
	Rationale    string  `json:"rationale"`
}

// MigrationStep details a single step in the migration timeline.
type MigrationStep struct {
	Phase        int     `json:"phase"`
	Description  string  `json:"description"`
	WeeksToStart int     `json:"weeks_to_start"`
	DurationDays int     `json:"duration_days"`
	EstCostUSD   float64 `json:"est_cost_usd"`
}

// DiversificationPlan is the full output of the optimizer.
type DiversificationPlan struct {
	CurrentHHI          float64           `json:"current_hhi"`
	TargetHHI           float64           `json:"target_hhi"`
	ProjectedHHI        float64           `json:"projected_hhi"`
	HHIReduction        float64           `json:"hhi_reduction"`
	Recommendations     []Recommendation  `json:"recommendations"`
	MigrationTimeline   []MigrationStep   `json:"migration_timeline"`
	EstimatedCostUSD    float64           `json:"estimated_cost_usd"`
	EstimatedWeeks      int               `json:"estimated_weeks"`
	QualityImpact       string            `json:"quality_impact"` // "improved", "maintained", "degraded"
	ConstraintsMet      bool              `json:"constraints_met"`
	ConstraintWarnings  []string          `json:"constraint_warnings,omitempty"`
}

// ---------- optimizer ----------

// DiversificationOptimizer recommends counterparty mix changes to reduce
// concentration risk while maintaining service quality.
type DiversificationOptimizer struct {
	Constraints   DiversificationConstraints
	Scorer        *Scorer                // optional
	Concentration *ConcentrationAnalyzer // optional
}

// NewDiversificationOptimizer creates an optimizer with default constraints.
func NewDiversificationOptimizer() *DiversificationOptimizer {
	return &DiversificationOptimizer{
		Constraints: DefaultDiversificationConstraints(),
	}
}

// NewDiversificationOptimizerWithDeps creates an optimizer linked to a risk
// scorer and concentration analyzer.
func NewDiversificationOptimizerWithDeps(scorer *Scorer, conc *ConcentrationAnalyzer, constraints DiversificationConstraints) *DiversificationOptimizer {
	return &DiversificationOptimizer{
		Constraints:   constraints,
		Scorer:        scorer,
		Concentration: conc,
	}
}

// Optimize generates a diversification plan given current counterparties
// and available candidates.
func (do *DiversificationOptimizer) Optimize(profiles []CounterpartyProfile) (DiversificationPlan, error) {
	if len(profiles) == 0 {
		return DiversificationPlan{}, fmt.Errorf("no profiles provided")
	}

	// Separate current and candidates.
	var current, candidates []CounterpartyProfile
	for _, p := range profiles {
		if p.IsCandidate {
			candidates = append(candidates, p)
		} else {
			current = append(current, p)
		}
	}

	if len(current) == 0 {
		return DiversificationPlan{}, fmt.Errorf("no current counterparties provided")
	}

	// Compute current HHI.
	currentHHI := do.computeHHI(current)

	// Filter candidates by constraints.
	validCandidates := do.filterCandidates(candidates)

	// Generate target allocation.
	targetAlloc := do.computeTargetAllocation(current, validCandidates)

	// Compute projected HHI.
	projectedHHI := do.computeHHI(targetAlloc)

	// Build recommendations.
	recs := do.buildRecommendations(current, targetAlloc)

	// Build migration timeline.
	timeline := do.buildTimeline(recs)

	// Estimate total cost.
	totalCost := 0.0
	for _, step := range timeline {
		totalCost += step.EstCostUSD
	}

	totalWeeks := 0
	for _, step := range timeline {
		endWeek := step.WeeksToStart + (step.DurationDays / 7)
		if endWeek > totalWeeks {
			totalWeeks = endWeek
		}
	}

	// Assess quality impact.
	qualityImpact := do.assessQualityImpact(current, targetAlloc)

	// Check constraints.
	constraintsMet, warnings := do.checkConstraints(targetAlloc)

	return DiversificationPlan{
		CurrentHHI:         round2(currentHHI),
		TargetHHI:          do.Constraints.TargetHHI,
		ProjectedHHI:       round2(projectedHHI),
		HHIReduction:       round2(currentHHI - projectedHHI),
		Recommendations:    recs,
		MigrationTimeline:  timeline,
		EstimatedCostUSD:   round2(totalCost),
		EstimatedWeeks:     totalWeeks,
		QualityImpact:      qualityImpact,
		ConstraintsMet:     constraintsMet,
		ConstraintWarnings: warnings,
	}, nil
}

// ScoreCandidate evaluates a candidate counterparty on 4 dimensions.
func (do *DiversificationOptimizer) ScoreCandidate(cp CounterpartyProfile) CandidateScore {
	creditScore := cp.CreditQuality
	opsScore := cp.OperationalCap

	// Cost score: lower cost = higher score. 0 bps = 100, 100 bps = 0.
	costScore := math.Max(0, 100-cp.CostBasisBPS)

	// Jurisdiction score: bonus for diverse jurisdictions.
	jurisdictionScore := 70.0 // default
	switch cp.Jurisdiction {
	case "US", "UK", "EU", "JP", "CH":
		jurisdictionScore = 90
	case "SG", "HK", "AU", "CA":
		jurisdictionScore = 80
	}

	composite := (creditScore*0.35 + opsScore*0.25 + costScore*0.20 + jurisdictionScore*0.20)

	return CandidateScore{
		Name:              cp.Name,
		CreditScore:       round2(creditScore),
		OperationalScore:  round2(opsScore),
		CostScore:         round2(costScore),
		JurisdictionScore: round2(jurisdictionScore),
		Composite:         round2(composite),
	}
}

// CandidateScore holds the evaluation of a candidate counterparty.
type CandidateScore struct {
	Name              string  `json:"name"`
	CreditScore       float64 `json:"credit_score"`
	OperationalScore  float64 `json:"operational_score"`
	CostScore         float64 `json:"cost_score"`
	JurisdictionScore float64 `json:"jurisdiction_score"`
	Composite         float64 `json:"composite"`
}

// ---------- internal methods ----------

func (do *DiversificationOptimizer) computeHHI(profiles []CounterpartyProfile) float64 {
	// Normalize to sum to 100.
	total := 0.0
	for _, p := range profiles {
		total += p.CurrentPct
	}
	if total == 0 {
		return 10000
	}
	hhi := 0.0
	for _, p := range profiles {
		pct := p.CurrentPct / total * 100
		hhi += pct * pct
	}
	return hhi
}

func (do *DiversificationOptimizer) filterCandidates(candidates []CounterpartyProfile) []CounterpartyProfile {
	var valid []CounterpartyProfile
	for _, c := range candidates {
		if c.CreditQuality >= do.Constraints.MinCreditQuality &&
			c.CostBasisBPS <= do.Constraints.MaxCostBPS {
			valid = append(valid, c)
		}
	}
	// Sort by composite attractiveness.
	sort.Slice(valid, func(i, j int) bool {
		si := do.ScoreCandidate(valid[i])
		sj := do.ScoreCandidate(valid[j])
		return si.Composite > sj.Composite
	})
	return valid
}

func (do *DiversificationOptimizer) computeTargetAllocation(
	current []CounterpartyProfile,
	candidates []CounterpartyProfile,
) []CounterpartyProfile {
	// Start with current allocations.
	result := make([]CounterpartyProfile, len(current))
	copy(result, current)

	// Calculate current HHI.
	currentHHI := do.computeHHI(current)

	// If already below target, no changes needed.
	if currentHHI <= do.Constraints.TargetHHI {
		return result
	}

	// Strategy: reduce overweight positions, add candidates if helpful.

	// Step 1: Cap all positions at MaxSinglePct.
	maxPct := do.Constraints.MaxSinglePct
	excessPool := 0.0
	for i := range result {
		if result[i].CurrentPct > maxPct {
			excess := result[i].CurrentPct - maxPct
			excessPool += excess
			result[i].CurrentPct = maxPct
		}
	}

	// Step 2: Add candidates to absorb excess.
	if excessPool > 0 && len(candidates) > 0 {
		// Distribute excess across candidates, respecting their capacity.
		perCandidate := excessPool / float64(len(candidates))
		for _, c := range candidates {
			alloc := perCandidate
			if c.MaxCapacityPct > 0 && alloc > c.MaxCapacityPct {
				alloc = c.MaxCapacityPct
			}
			if alloc > maxPct {
				alloc = maxPct
			}
			excessPool -= alloc
			newProfile := c
			newProfile.CurrentPct = alloc
			newProfile.IsCandidate = false
			result = append(result, newProfile)
		}
	}

	// Step 3: If there's still excess (candidates couldn't absorb), redistribute
	// proportionally among underweight existing counterparties.
	if excessPool > 0 {
		underweight := 0.0
		for _, p := range result {
			if p.CurrentPct < maxPct {
				underweight += maxPct - p.CurrentPct
			}
		}
		if underweight > 0 {
			for i := range result {
				if result[i].CurrentPct < maxPct {
					room := maxPct - result[i].CurrentPct
					proportion := room / underweight
					result[i].CurrentPct += excessPool * proportion
				}
			}
		}
	}

	// Normalize to sum to 100.
	total := 0.0
	for _, p := range result {
		total += p.CurrentPct
	}
	if total > 0 {
		scale := 100.0 / total
		for i := range result {
			result[i].CurrentPct = round2(result[i].CurrentPct * scale)
		}
	}

	return result
}

func (do *DiversificationOptimizer) buildRecommendations(
	current []CounterpartyProfile,
	target []CounterpartyProfile,
) []Recommendation {
	currentMap := make(map[string]float64)
	for _, p := range current {
		currentMap[p.Name] = p.CurrentPct
	}

	targetMap := make(map[string]float64)
	for _, p := range target {
		targetMap[p.Name] = p.CurrentPct
	}

	var recs []Recommendation

	// Check for increases, decreases, and removals.
	for name, curPct := range currentMap {
		tgtPct, exists := targetMap[name]
		if !exists {
			recs = append(recs, Recommendation{
				Action:       "remove",
				Counterparty: name,
				CurrentPct:   curPct,
				TargetPct:    0,
				DeltaPct:     -curPct,
				Rationale:    "Counterparty removed to reduce concentration",
			})
			continue
		}
		delta := tgtPct - curPct
		if math.Abs(delta) < 0.5 {
			continue // insignificant change
		}
		action := "increase"
		rationale := fmt.Sprintf("Increase allocation by %.1f%% to improve diversification", delta)
		if delta < 0 {
			action = "decrease"
			rationale = fmt.Sprintf("Decrease allocation by %.1f%% to reduce concentration", -delta)
		}
		recs = append(recs, Recommendation{
			Action:       action,
			Counterparty: name,
			CurrentPct:   round2(curPct),
			TargetPct:    round2(tgtPct),
			DeltaPct:     round2(delta),
			Rationale:    rationale,
		})
	}

	// Check for additions.
	for name, tgtPct := range targetMap {
		if _, exists := currentMap[name]; !exists {
			recs = append(recs, Recommendation{
				Action:       "add",
				Counterparty: name,
				CurrentPct:   0,
				TargetPct:    round2(tgtPct),
				DeltaPct:     round2(tgtPct),
				Rationale:    fmt.Sprintf("Add new counterparty at %.1f%% to diversify", tgtPct),
			})
		}
	}

	// Sort: decreases first (free up capacity), then adds, then increases.
	actionOrder := map[string]int{"decrease": 0, "remove": 1, "add": 2, "increase": 3}
	sort.Slice(recs, func(i, j int) bool {
		return actionOrder[recs[i].Action] < actionOrder[recs[j].Action]
	})

	return recs
}

func (do *DiversificationOptimizer) buildTimeline(recs []Recommendation) []MigrationStep {
	var timeline []MigrationStep
	phase := 1

	// Phase 1: Due diligence for new counterparties.
	hasNew := false
	for _, r := range recs {
		if r.Action == "add" {
			hasNew = true
			break
		}
	}
	if hasNew {
		timeline = append(timeline, MigrationStep{
			Phase:        phase,
			Description:  "Counterparty due diligence and onboarding",
			WeeksToStart: 0,
			DurationDays: 30,
			EstCostUSD:   25_000, // legal, compliance, tech integration
		})
		phase++
	}

	// Phase 2: Gradual volume migration.
	for _, r := range recs {
		if r.Action == "decrease" || r.Action == "remove" {
			cost := math.Abs(r.DeltaPct) * 500 // $500 per percentage point migrated
			timeline = append(timeline, MigrationStep{
				Phase:        phase,
				Description:  fmt.Sprintf("Migrate %.1f%% from %s", math.Abs(r.DeltaPct), r.Counterparty),
				WeeksToStart: (phase - 1) * 2,
				DurationDays: int(math.Max(7, math.Abs(r.DeltaPct))),
				EstCostUSD:   round2(cost),
			})
			phase++
		}
	}

	// Phase 3: Ramp-up new counterparties.
	for _, r := range recs {
		if r.Action == "add" || r.Action == "increase" {
			cost := r.DeltaPct * 300 // $300 per percentage point added
			timeline = append(timeline, MigrationStep{
				Phase:        phase,
				Description:  fmt.Sprintf("Ramp %s to %.1f%%", r.Counterparty, r.TargetPct),
				WeeksToStart: (phase - 1) * 2,
				DurationDays: int(math.Max(7, r.DeltaPct*2)),
				EstCostUSD:   round2(cost),
			})
			phase++
		}
	}

	// Phase final: Monitoring and stabilization.
	if len(recs) > 0 {
		timeline = append(timeline, MigrationStep{
			Phase:        phase,
			Description:  "Monitor new allocation and verify settlement quality",
			WeeksToStart: (phase - 1) * 2,
			DurationDays: 14,
			EstCostUSD:   0,
		})
	}

	return timeline
}

func (do *DiversificationOptimizer) assessQualityImpact(
	current, target []CounterpartyProfile,
) string {
	avgQualityCurrent := 0.0
	for _, p := range current {
		avgQualityCurrent += p.CreditQuality * p.CurrentPct
	}
	totalCurrent := 0.0
	for _, p := range current {
		totalCurrent += p.CurrentPct
	}
	if totalCurrent > 0 {
		avgQualityCurrent /= totalCurrent
	}

	avgQualityTarget := 0.0
	for _, p := range target {
		avgQualityTarget += p.CreditQuality * p.CurrentPct
	}
	totalTarget := 0.0
	for _, p := range target {
		totalTarget += p.CurrentPct
	}
	if totalTarget > 0 {
		avgQualityTarget /= totalTarget
	}

	delta := avgQualityTarget - avgQualityCurrent
	switch {
	case delta > 2:
		return "improved"
	case delta < -2:
		return "degraded"
	default:
		return "maintained"
	}
}

func (do *DiversificationOptimizer) checkConstraints(
	target []CounterpartyProfile,
) (bool, []string) {
	var warnings []string
	met := true

	for _, p := range target {
		if p.CurrentPct > do.Constraints.MaxSinglePct+1 { // +1 tolerance for rounding
			met = false
			warnings = append(warnings, fmt.Sprintf("%s exceeds max single %% (%.1f%% > %.0f%%)",
				p.Name, p.CurrentPct, do.Constraints.MaxSinglePct))
		}
		if p.CreditQuality < do.Constraints.MinCreditQuality && p.CurrentPct > 0 {
			warnings = append(warnings, fmt.Sprintf("%s below minimum credit quality (%.0f < %.0f)",
				p.Name, p.CreditQuality, do.Constraints.MinCreditQuality))
		}
	}

	activeCount := 0
	for _, p := range target {
		if p.CurrentPct > 0 {
			activeCount++
		}
	}
	if activeCount < do.Constraints.MinCounterparties {
		met = false
		warnings = append(warnings, fmt.Sprintf("only %d active counterparties (min %d)",
			activeCount, do.Constraints.MinCounterparties))
	}

	return met, warnings
}
