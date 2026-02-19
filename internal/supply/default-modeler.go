package supply

import (
	"fmt"
	"math"
	"sort"
)

// ---------- domain types ----------

// CounterpartyExposure represents the financial exposure to a counterparty
// including netting and collateral arrangements.
type CounterpartyExposure struct {
	Counterparty     string  `json:"counterparty"`
	GrossExposure    float64 `json:"gross_exposure"`     // total receivables/payables USD
	NettingEligible  float64 `json:"netting_eligible"`   // amount eligible for close-out netting
	CollateralHeld   float64 `json:"collateral_held"`    // margin/collateral held USD
	RecoveryRate     float64 `json:"recovery_rate"`      // expected recovery rate 0-1 (default 0.4)
	AssetValue       float64 `json:"asset_value"`        // counterparty's total asset value (for Merton model)
	DebtFaceValue    float64 `json:"debt_face_value"`    // counterparty's total debt (for Merton model)
	AssetVolatility  float64 `json:"asset_volatility"`   // annualized asset volatility (for Merton model)
	TimeHorizonYears float64 `json:"time_horizon_years"` // horizon in years (default 1.0)
}

// CrossDefaultTrigger defines a cascading default relationship.
type CrossDefaultTrigger struct {
	Counterparty        string  `json:"counterparty"`          // the party that defaults
	AffectedParty       string  `json:"affected_party"`        // the party affected by cross-default
	TriggerType         string  `json:"trigger_type"`          // "full", "partial", "settlement_freeze"
	ImpactFraction      float64 `json:"impact_fraction"`       // fraction of exposure that becomes at risk (0-1)
	SettlementDelayDays int     `json:"settlement_delay_days"` // additional settlement delay
}

// CascadeImpact describes the downstream effect of a counterparty default.
type CascadeImpact struct {
	AffectedParty       string  `json:"affected_party"`
	TriggerType         string  `json:"trigger_type"`
	AdditionalExposure  float64 `json:"additional_exposure"`
	SettlementDelayDays int     `json:"settlement_delay_days"`
}

// DefaultImpact is the full result of modeling a counterparty default.
type DefaultImpact struct {
	Counterparty       string          `json:"counterparty"`
	GrossExposure      float64         `json:"gross_exposure"`
	NettingBenefit     float64         `json:"netting_benefit"`
	CollateralOffset   float64         `json:"collateral_offset"`
	NetLoss            float64         `json:"net_loss"`
	DefaultProbability float64         `json:"default_probability"` // Merton-model PD
	ExpectedLoss       float64         `json:"expected_loss"`       // PD * LGD * EAD
	CascadeImpacts     []CascadeImpact `json:"cascade_impacts"`
	TotalCascadeLoss   float64         `json:"total_cascade_loss"`
	TotalLoss          float64         `json:"total_loss"` // net_loss + cascade
	Confidence         float64         `json:"confidence"` // model confidence 0-1
}

// StressTestResult holds the outcome of a multi-counterparty stress test.
type StressTestResult struct {
	Scenario        string          `json:"scenario"`
	DefaultedParties []string       `json:"defaulted_parties"`
	Impacts         []DefaultImpact `json:"impacts"`
	TotalGrossLoss  float64         `json:"total_gross_loss"`
	TotalNetLoss    float64         `json:"total_net_loss"`
	TotalCascade    float64         `json:"total_cascade"`
	BoundedLoss     float64         `json:"bounded_loss"` // upper bound estimate
}

// ---------- default modeler ----------

// DefaultModeler simulates counterparty default scenarios.
type DefaultModeler struct {
	Exposures       map[string]*CounterpartyExposure
	CrossDefaults   []CrossDefaultTrigger
	Scorer          *Scorer                // optional: for risk-weighted analysis
	Concentration   *ConcentrationAnalyzer // optional: for exposure weighting
}

// NewDefaultModeler creates a new modeler.
func NewDefaultModeler() *DefaultModeler {
	return &DefaultModeler{
		Exposures: make(map[string]*CounterpartyExposure),
	}
}

// NewDefaultModelerWithDeps creates a modeler with risk scorer and
// concentration analyzer dependencies.
func NewDefaultModelerWithDeps(scorer *Scorer, conc *ConcentrationAnalyzer) *DefaultModeler {
	return &DefaultModeler{
		Exposures:     make(map[string]*CounterpartyExposure),
		Scorer:        scorer,
		Concentration: conc,
	}
}

// AddExposure registers a counterparty exposure.
func (dm *DefaultModeler) AddExposure(exp CounterpartyExposure) {
	if exp.RecoveryRate == 0 {
		exp.RecoveryRate = 0.4 // Basel standard assumption
	}
	if exp.TimeHorizonYears == 0 {
		exp.TimeHorizonYears = 1.0
	}
	dm.Exposures[exp.Counterparty] = &exp
}

// AddCrossDefault registers a cross-default trigger relationship.
func (dm *DefaultModeler) AddCrossDefault(trigger CrossDefaultTrigger) error {
	if _, ok := dm.Exposures[trigger.Counterparty]; !ok {
		return fmt.Errorf("counterparty %q not found", trigger.Counterparty)
	}
	if _, ok := dm.Exposures[trigger.AffectedParty]; !ok {
		return fmt.Errorf("affected party %q not found", trigger.AffectedParty)
	}
	dm.CrossDefaults = append(dm.CrossDefaults, trigger)
	return nil
}

// ModelDefault computes the impact of a single counterparty's default.
func (dm *DefaultModeler) ModelDefault(counterparty string) (DefaultImpact, error) {
	exp, ok := dm.Exposures[counterparty]
	if !ok {
		return DefaultImpact{}, fmt.Errorf("counterparty %q not found", counterparty)
	}

	// Step 1: Netting benefit.
	nettingBenefit := math.Min(exp.NettingEligible, exp.GrossExposure)

	// Step 2: Post-netting exposure.
	postNetting := exp.GrossExposure - nettingBenefit

	// Step 3: Collateral offset.
	collateralOffset := math.Min(exp.CollateralHeld, postNetting)

	// Step 4: Net loss.
	netLoss := postNetting - collateralOffset

	// Step 5: Merton-style default probability.
	pd := dm.mertonPD(exp)

	// Step 6: Expected loss = PD * LGD * EAD.
	lgd := 1.0 - exp.RecoveryRate
	ead := postNetting // exposure at default after netting
	expectedLoss := pd * lgd * ead

	// Step 7: Cascade impacts from cross-default triggers.
	cascadeImpacts := dm.computeCascade(counterparty)
	totalCascade := 0.0
	for _, ci := range cascadeImpacts {
		totalCascade += ci.AdditionalExposure
	}

	// Confidence: higher when we have better data.
	confidence := dm.estimateConfidence(exp)

	return DefaultImpact{
		Counterparty:       counterparty,
		GrossExposure:      round2(exp.GrossExposure),
		NettingBenefit:     round2(nettingBenefit),
		CollateralOffset:   round2(collateralOffset),
		NetLoss:            round2(netLoss),
		DefaultProbability: round4(pd),
		ExpectedLoss:       round2(expectedLoss),
		CascadeImpacts:     cascadeImpacts,
		TotalCascadeLoss:   round2(totalCascade),
		TotalLoss:          round2(netLoss + totalCascade),
		Confidence:         round2(confidence),
	}, nil
}

// StressTest simulates simultaneous default of multiple counterparties.
func (dm *DefaultModeler) StressTest(counterparties []string) (StressTestResult, error) {
	if len(counterparties) == 0 {
		return StressTestResult{}, fmt.Errorf("no counterparties specified")
	}

	// Validate all counterparties exist.
	for _, cp := range counterparties {
		if _, ok := dm.Exposures[cp]; !ok {
			return StressTestResult{}, fmt.Errorf("counterparty %q not found", cp)
		}
	}

	defaultSet := make(map[string]bool)
	for _, cp := range counterparties {
		defaultSet[cp] = true
	}

	var impacts []DefaultImpact
	totalGross := 0.0
	totalNet := 0.0
	totalCascade := 0.0

	for _, cp := range counterparties {
		impact, err := dm.ModelDefault(cp)
		if err != nil {
			return StressTestResult{}, err
		}

		// For dual default: remove cascade impacts that are already defaulting.
		var filteredCascade []CascadeImpact
		for _, ci := range impact.CascadeImpacts {
			if !defaultSet[ci.AffectedParty] {
				filteredCascade = append(filteredCascade, ci)
			}
		}
		cascadeLoss := 0.0
		for _, ci := range filteredCascade {
			cascadeLoss += ci.AdditionalExposure
		}

		impact.CascadeImpacts = filteredCascade
		impact.TotalCascadeLoss = round2(cascadeLoss)
		impact.TotalLoss = round2(impact.NetLoss + cascadeLoss)

		impacts = append(impacts, impact)
		totalGross += impact.GrossExposure
		totalNet += impact.NetLoss
		totalCascade += cascadeLoss
	}

	// Bounded loss: sum of all net losses + cascade + 10% uncertainty buffer.
	boundedLoss := (totalNet + totalCascade) * 1.10

	scenario := "simultaneous_default"
	if len(counterparties) == 2 {
		scenario = "dual_default"
	}

	return StressTestResult{
		Scenario:         scenario,
		DefaultedParties: counterparties,
		Impacts:          impacts,
		TotalGrossLoss:   round2(totalGross),
		TotalNetLoss:     round2(totalNet),
		TotalCascade:     round2(totalCascade),
		BoundedLoss:      round2(boundedLoss),
	}, nil
}

// TopExposures returns counterparties sorted by gross exposure descending.
func (dm *DefaultModeler) TopExposures(limit int) []CounterpartyExposure {
	exps := make([]CounterpartyExposure, 0, len(dm.Exposures))
	for _, e := range dm.Exposures {
		exps = append(exps, *e)
	}
	sort.Slice(exps, func(i, j int) bool {
		return exps[i].GrossExposure > exps[j].GrossExposure
	})
	if limit > 0 && limit < len(exps) {
		exps = exps[:limit]
	}
	return exps
}

// ---------- Merton structural model ----------

// mertonPD computes the probability of default using the Merton structural
// model. Default occurs when asset value falls below debt at maturity.
//
// Distance to Default (DD) = (ln(V/D) + (r - sigma^2/2)*T) / (sigma * sqrt(T))
// PD = N(-DD) where N is the standard normal CDF.
//
// When Merton data is unavailable, we fall back to a CDS-implied PD.
func (dm *DefaultModeler) mertonPD(exp *CounterpartyExposure) float64 {
	// If we have Merton model inputs, use them.
	if exp.AssetValue > 0 && exp.DebtFaceValue > 0 && exp.AssetVolatility > 0 {
		v := exp.AssetValue
		d := exp.DebtFaceValue
		sigma := exp.AssetVolatility
		t := exp.TimeHorizonYears

		if t <= 0 {
			t = 1.0
		}

		// Risk-free rate assumption (simplified).
		r := 0.05

		dd := (math.Log(v/d) + (r-sigma*sigma/2)*t) / (sigma * math.Sqrt(t))
		pd := normalCDF(-dd)

		return math.Max(0, math.Min(1, pd))
	}

	// Fallback: no Merton data available, use a simple estimate.
	// If the counterparty has low recovery expectations, assume higher PD.
	basePD := 0.02 // 2% base annual PD
	if exp.RecoveryRate < 0.3 {
		basePD = 0.05
	}
	return basePD
}

// normalCDF approximates the cumulative distribution function of the
// standard normal distribution using the Abramowitz & Stegun method.
func normalCDF(x float64) float64 {
	// Constants for the approximation.
	a1 := 0.254829592
	a2 := -0.284496736
	a3 := 1.421413741
	a4 := -1.453152027
	a5 := 1.061405429
	p := 0.3275911

	sign := 1.0
	if x < 0 {
		sign = -1.0
	}
	x = math.Abs(x) / math.Sqrt(2)

	t := 1.0 / (1.0 + p*x)
	y := 1.0 - (((((a5*t+a4)*t)+a3)*t+a2)*t+a1)*t*math.Exp(-x*x)

	return 0.5 * (1.0 + sign*y)
}

// ---------- cascade computation ----------

func (dm *DefaultModeler) computeCascade(defaultedParty string) []CascadeImpact {
	var impacts []CascadeImpact

	for _, trigger := range dm.CrossDefaults {
		if trigger.Counterparty != defaultedParty {
			continue
		}

		affectedExp, ok := dm.Exposures[trigger.AffectedParty]
		if !ok {
			continue
		}

		additionalExposure := affectedExp.GrossExposure * trigger.ImpactFraction

		impacts = append(impacts, CascadeImpact{
			AffectedParty:       trigger.AffectedParty,
			TriggerType:         trigger.TriggerType,
			AdditionalExposure:  round2(additionalExposure),
			SettlementDelayDays: trigger.SettlementDelayDays,
		})
	}

	return impacts
}

// ---------- confidence estimation ----------

func (dm *DefaultModeler) estimateConfidence(exp *CounterpartyExposure) float64 {
	confidence := 0.5 // base

	// Better data = higher confidence.
	if exp.AssetValue > 0 && exp.DebtFaceValue > 0 && exp.AssetVolatility > 0 {
		confidence += 0.3 // Merton model inputs available
	}
	if exp.NettingEligible > 0 {
		confidence += 0.1 // netting data available
	}
	if exp.CollateralHeld > 0 {
		confidence += 0.1 // collateral data available
	}

	return math.Min(1.0, confidence)
}

// ---------- helpers ----------

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
