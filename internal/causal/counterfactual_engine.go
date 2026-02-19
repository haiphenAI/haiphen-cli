// Package causal provides counterfactual P&L simulation for causal analysis.
// The counterfactual engine simulates "what if" scenarios by intervening on
// DAG nodes — modifying venue, timing, or sizing decisions — and computing
// the resulting P&L delta against the actual execution path.
package causal

import (
	"fmt"
	"math"
	"sort"
)

// ---------- Core Types ----------

// ScenarioType identifies the kind of counterfactual intervention.
type ScenarioType string

const (
	ScenarioVenue  ScenarioType = "venue"
	ScenarioTiming ScenarioType = "timing"
	ScenarioSize   ScenarioType = "size"
	ScenarioCustom ScenarioType = "custom"
)

// Execution represents a single fill in the actual execution path.
type Execution struct {
	OrderID     string  `json:"order_id"`
	Symbol      string  `json:"symbol"`
	Side        string  `json:"side"` // "buy" or "sell"
	Quantity    float64 `json:"quantity"`
	FillPrice   float64 `json:"fill_price"`
	Venue       string  `json:"venue"`
	TimestampNS int64   `json:"timestamp_ns"`
}

// MarketSnapshot is a point-in-time view of prices across venues.
type MarketSnapshot struct {
	TimestampNS int64              `json:"timestamp_ns"`
	Prices      map[string]float64 `json:"prices"` // venue → price
	VWAP        float64            `json:"vwap"`
	TWAP        float64            `json:"twap"`
	Volume      float64            `json:"volume"`
}

// Scenario defines a counterfactual intervention.
type Scenario struct {
	Name        string       `json:"name"`
	Type        ScenarioType `json:"type"`
	Description string       `json:"description"`

	// For venue scenarios: alternative venue to route to.
	AltVenue string `json:"alt_venue,omitempty"`

	// For timing scenarios: offset in nanoseconds (positive = later, negative = earlier).
	TimingOffsetNS int64 `json:"timing_offset_ns,omitempty"`

	// For size scenarios: alternative algorithm ("twap", "vwap", "is").
	AltAlgo string `json:"alt_algo,omitempty"`

	// For custom: provide a fill price directly.
	CustomFillPrice float64 `json:"custom_fill_price,omitempty"`
}

// CounterfactualResult holds the output of a single scenario simulation.
type CounterfactualResult struct {
	Scenario     Scenario `json:"scenario"`
	SimulatedPnL float64  `json:"simulated_pnl"`
	Delta        float64  `json:"delta"`       // simulated - actual
	DeltaBPS     float64  `json:"delta_bps"`   // delta in basis points
	Confidence   float64  `json:"confidence"`  // 0..1
	PValue       float64  `json:"p_value"`     // statistical significance
	Explanation  string   `json:"explanation"`
}

// CounterfactualReport is the complete output of the counterfactual engine.
type CounterfactualReport struct {
	ActualPnL          float64                `json:"actual_pnl"`
	Alternatives       []CounterfactualResult `json:"alternatives"`
	BestExecution      *CounterfactualResult  `json:"best_execution,omitempty"`
	WorstExecution     *CounterfactualResult  `json:"worst_execution,omitempty"`
	BestExecutionProof string                 `json:"best_execution_proof"`
}

// CounterfactualConfig controls the simulation engine parameters.
type CounterfactualConfig struct {
	// SlippageModelBPS is the expected slippage in basis points per venue hop.
	SlippageModelBPS float64
	// MarketImpactBPS is the expected market impact per 1% of ADV.
	MarketImpactBPS float64
	// ConfidenceDecayPerMS is how much confidence decays per ms of timing offset.
	ConfidenceDecayPerMS float64
}

// DefaultCounterfactualConfig returns sensible defaults.
func DefaultCounterfactualConfig() CounterfactualConfig {
	return CounterfactualConfig{
		SlippageModelBPS:     0.5,
		MarketImpactBPS:      2.0,
		ConfidenceDecayPerMS: 0.001,
	}
}

// CounterfactualEngine simulates "what if" scenarios on execution paths.
type CounterfactualEngine struct {
	config CounterfactualConfig
	dag    *CausalDAG
}

// NewCounterfactualEngine creates a new engine with the given DAG and config.
func NewCounterfactualEngine(dag *CausalDAG, cfg CounterfactualConfig) *CounterfactualEngine {
	return &CounterfactualEngine{
		config: cfg,
		dag:    dag,
	}
}

// ---------- Simulation ----------

// Simulate runs all provided scenarios against the actual execution path and
// market data, producing a full CounterfactualReport.
func (ce *CounterfactualEngine) Simulate(
	executions []Execution,
	snapshots []MarketSnapshot,
	scenarios []Scenario,
) *CounterfactualReport {
	if len(executions) == 0 {
		return &CounterfactualReport{
			BestExecutionProof: "no_executions",
		}
	}

	// Compute actual P&L.
	actualPnL := computeActualPnL(executions)

	// Sort snapshots by timestamp for binary search.
	sort.Slice(snapshots, func(i, j int) bool {
		return snapshots[i].TimestampNS < snapshots[j].TimestampNS
	})

	results := make([]CounterfactualResult, 0, len(scenarios))
	for _, scenario := range scenarios {
		result := ce.simulateScenario(executions, snapshots, scenario, actualPnL)
		results = append(results, result)
	}

	// Sort by delta descending (best improvement first).
	sort.Slice(results, func(i, j int) bool {
		return results[i].Delta > results[j].Delta
	})

	report := &CounterfactualReport{
		ActualPnL:    actualPnL,
		Alternatives: results,
	}

	if len(results) > 0 {
		best := results[0]
		report.BestExecution = &best
		worst := results[len(results)-1]
		report.WorstExecution = &worst

		if best.Delta <= 0 {
			report.BestExecutionProof = "actual_execution_optimal"
		} else {
			report.BestExecutionProof = fmt.Sprintf(
				"alternative_%s_improves_by_%.2f_bps",
				best.Scenario.Name, best.DeltaBPS,
			)
		}
	}

	return report
}

// simulateScenario runs a single counterfactual scenario.
func (ce *CounterfactualEngine) simulateScenario(
	executions []Execution,
	snapshots []MarketSnapshot,
	scenario Scenario,
	actualPnL float64,
) CounterfactualResult {
	var simPnL float64
	var confidence float64
	var explanation string

	switch scenario.Type {
	case ScenarioVenue:
		simPnL, confidence, explanation = ce.simulateVenue(executions, snapshots, scenario)
	case ScenarioTiming:
		simPnL, confidence, explanation = ce.simulateTiming(executions, snapshots, scenario)
	case ScenarioSize:
		simPnL, confidence, explanation = ce.simulateSize(executions, snapshots, scenario)
	case ScenarioCustom:
		simPnL, confidence, explanation = ce.simulateCustom(executions, scenario)
	default:
		simPnL = actualPnL
		confidence = 0
		explanation = "unknown scenario type"
	}

	delta := simPnL - actualPnL
	deltaBPS := 0.0
	if actualPnL != 0 {
		deltaBPS = (delta / math.Abs(actualPnL)) * 10000
	}

	// Approximate p-value: confidence in the delta being non-zero.
	// Uses a simple heuristic based on data points and delta magnitude.
	pValue := estimatePValue(delta, confidence, len(executions))

	return CounterfactualResult{
		Scenario:     scenario,
		SimulatedPnL: simPnL,
		Delta:        delta,
		DeltaBPS:     deltaBPS,
		Confidence:   confidence,
		PValue:       pValue,
		Explanation:  explanation,
	}
}

// ---------- Venue Simulation ----------

// simulateVenue simulates routing all fills to an alternative venue.
func (ce *CounterfactualEngine) simulateVenue(
	executions []Execution,
	snapshots []MarketSnapshot,
	scenario Scenario,
) (pnl, confidence float64, explanation string) {
	if scenario.AltVenue == "" {
		return 0, 0, "no alternative venue specified"
	}

	totalSimPnL := 0.0
	matchedCount := 0

	for _, exec := range executions {
		snap := findClosestSnapshot(snapshots, exec.TimestampNS)
		if snap == nil {
			continue
		}

		altPrice, ok := snap.Prices[scenario.AltVenue]
		if !ok {
			continue
		}

		matchedCount++

		// Apply slippage model.
		slippage := altPrice * ce.config.SlippageModelBPS / 10000.0

		var execPnL float64
		if exec.Side == "buy" {
			simFillPrice := altPrice + slippage
			execPnL = (exec.FillPrice - simFillPrice) * exec.Quantity // positive means original was worse
		} else {
			simFillPrice := altPrice - slippage
			execPnL = (simFillPrice - exec.FillPrice) * exec.Quantity
		}
		totalSimPnL += execPnL
	}

	if matchedCount == 0 {
		return 0, 0, fmt.Sprintf("no market data for venue %s", scenario.AltVenue)
	}

	// Confidence based on match ratio.
	confidence = float64(matchedCount) / float64(len(executions))
	if confidence > 0.99 {
		confidence = 0.99
	}

	actualPnL := computeActualPnL(executions)
	return actualPnL + totalSimPnL, confidence, fmt.Sprintf(
		"venue routing to %s: %d/%d fills matched, delta=%.4f",
		scenario.AltVenue, matchedCount, len(executions), totalSimPnL,
	)
}

// ---------- Timing Simulation ----------

// simulateTiming simulates executing at a different time offset.
func (ce *CounterfactualEngine) simulateTiming(
	executions []Execution,
	snapshots []MarketSnapshot,
	scenario Scenario,
) (pnl, confidence float64, explanation string) {
	if scenario.TimingOffsetNS == 0 {
		return computeActualPnL(executions), 0.5, "zero timing offset"
	}

	totalSimPnL := 0.0
	matchedCount := 0

	for _, exec := range executions {
		altTimestamp := exec.TimestampNS + scenario.TimingOffsetNS
		snap := findClosestSnapshot(snapshots, altTimestamp)
		if snap == nil {
			continue
		}

		// Use the venue-specific price at the offset time, falling back to VWAP.
		altPrice, ok := snap.Prices[exec.Venue]
		if !ok {
			altPrice = snap.VWAP
			if altPrice == 0 {
				continue
			}
		}

		matchedCount++

		var execPnL float64
		if exec.Side == "buy" {
			execPnL = (exec.FillPrice - altPrice) * exec.Quantity
		} else {
			execPnL = (altPrice - exec.FillPrice) * exec.Quantity
		}
		totalSimPnL += execPnL
	}

	if matchedCount == 0 {
		return 0, 0, "no market data at offset time"
	}

	// Confidence decays with timing offset magnitude.
	offsetMS := float64(abs64(scenario.TimingOffsetNS)) / 1e6
	confidence = math.Max(0.1, 1.0-ce.config.ConfidenceDecayPerMS*offsetMS)
	if confidence > 0.95 {
		confidence = 0.95
	}

	actualPnL := computeActualPnL(executions)
	offsetDesc := fmt.Sprintf("%+.1fms", float64(scenario.TimingOffsetNS)/1e6)
	return actualPnL + totalSimPnL, confidence, fmt.Sprintf(
		"timing shift %s: %d/%d fills matched, delta=%.4f",
		offsetDesc, matchedCount, len(executions), totalSimPnL,
	)
}

// ---------- Size/Algorithm Simulation ----------

// simulateSize simulates using an alternative execution algorithm (TWAP/VWAP/IS).
func (ce *CounterfactualEngine) simulateSize(
	executions []Execution,
	snapshots []MarketSnapshot,
	scenario Scenario,
) (pnl, confidence float64, explanation string) {
	if len(snapshots) == 0 {
		return 0, 0, "no market data for algo simulation"
	}

	algo := scenario.AltAlgo
	if algo == "" {
		algo = "vwap"
	}

	var benchmarkPrice float64
	switch algo {
	case "twap":
		benchmarkPrice = computeTWAP(snapshots)
	case "vwap":
		benchmarkPrice = computeVWAP(snapshots)
	case "is": // implementation shortfall
		benchmarkPrice = computeIS(executions, snapshots)
	default:
		benchmarkPrice = computeVWAP(snapshots)
	}

	if benchmarkPrice <= 0 {
		return 0, 0, fmt.Sprintf("could not compute %s benchmark", algo)
	}

	// Simulate: all fills at the benchmark price with market impact.
	totalQty := 0.0
	totalActualCost := 0.0
	for _, exec := range executions {
		totalQty += exec.Quantity
		if exec.Side == "buy" {
			totalActualCost += exec.FillPrice * exec.Quantity
		} else {
			totalActualCost -= exec.FillPrice * exec.Quantity
		}
	}

	// Market impact: bps per 1% of volume.
	avgVolume := 0.0
	for _, s := range snapshots {
		avgVolume += s.Volume
	}
	if len(snapshots) > 0 {
		avgVolume /= float64(len(snapshots))
	}
	impactBPS := 0.0
	if avgVolume > 0 {
		participationRate := totalQty / avgVolume
		impactBPS = participationRate * 100 * ce.config.MarketImpactBPS
	}
	impact := benchmarkPrice * impactBPS / 10000.0

	// Determine if net buy or net sell based on first execution side.
	side := "buy"
	if len(executions) > 0 {
		side = executions[0].Side
	}

	var simCost float64
	if side == "buy" {
		simCost = (benchmarkPrice + impact) * totalQty
	} else {
		simCost = -(benchmarkPrice - impact) * totalQty
	}

	simPnL := totalActualCost - simCost // negative means benchmark was cheaper for buys
	actualPnL := computeActualPnL(executions)

	confidence = 0.85 // Algo simulations have reasonable confidence with market data.
	if len(snapshots) < 5 {
		confidence = 0.5
	}

	return actualPnL + simPnL, confidence, fmt.Sprintf(
		"%s benchmark=%.4f, impact=%.2fbps, qty=%.1f",
		algo, benchmarkPrice, impactBPS, totalQty,
	)
}

// ---------- Custom Simulation ----------

func (ce *CounterfactualEngine) simulateCustom(
	executions []Execution,
	scenario Scenario,
) (pnl, confidence float64, explanation string) {
	if scenario.CustomFillPrice <= 0 {
		return 0, 0, "invalid custom fill price"
	}

	totalDelta := 0.0
	for _, exec := range executions {
		if exec.Side == "buy" {
			totalDelta += (exec.FillPrice - scenario.CustomFillPrice) * exec.Quantity
		} else {
			totalDelta += (scenario.CustomFillPrice - exec.FillPrice) * exec.Quantity
		}
	}

	actualPnL := computeActualPnL(executions)
	return actualPnL + totalDelta, 0.7, fmt.Sprintf(
		"custom fill at %.4f: delta=%.4f across %d fills",
		scenario.CustomFillPrice, totalDelta, len(executions),
	)
}

// ---------- Helpers ----------

// computeActualPnL computes realized P&L from executions.
// For simplicity, assumes all executions are for the same symbol and
// P&L = sum(side_sign * qty * price) where buy=-1, sell=+1.
func computeActualPnL(executions []Execution) float64 {
	pnl := 0.0
	for _, e := range executions {
		if e.Side == "sell" {
			pnl += e.FillPrice * e.Quantity
		} else {
			pnl -= e.FillPrice * e.Quantity
		}
	}
	return pnl
}

// findClosestSnapshot returns the snapshot closest to the given timestamp.
func findClosestSnapshot(snapshots []MarketSnapshot, tsNS int64) *MarketSnapshot {
	if len(snapshots) == 0 {
		return nil
	}

	// Binary search for closest.
	idx := sort.Search(len(snapshots), func(i int) bool {
		return snapshots[i].TimestampNS >= tsNS
	})

	if idx >= len(snapshots) {
		return &snapshots[len(snapshots)-1]
	}
	if idx == 0 {
		return &snapshots[0]
	}

	// Compare the two candidates.
	before := snapshots[idx-1]
	after := snapshots[idx]
	if tsNS-before.TimestampNS <= after.TimestampNS-tsNS {
		return &before
	}
	return &after
}

// computeTWAP computes time-weighted average price from snapshots.
func computeTWAP(snapshots []MarketSnapshot) float64 {
	if len(snapshots) == 0 {
		return 0
	}
	sum := 0.0
	count := 0
	for _, s := range snapshots {
		if s.TWAP > 0 {
			sum += s.TWAP
			count++
		} else {
			// Fall back to average of venue prices.
			for _, p := range s.Prices {
				sum += p
				count++
			}
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// computeVWAP computes volume-weighted average price from snapshots.
func computeVWAP(snapshots []MarketSnapshot) float64 {
	if len(snapshots) == 0 {
		return 0
	}
	totalPV := 0.0
	totalV := 0.0
	for _, s := range snapshots {
		if s.VWAP > 0 && s.Volume > 0 {
			totalPV += s.VWAP * s.Volume
			totalV += s.Volume
		}
	}
	if totalV == 0 {
		// Fallback: simple average of VWAP values.
		sum := 0.0
		count := 0
		for _, s := range snapshots {
			if s.VWAP > 0 {
				sum += s.VWAP
				count++
			}
		}
		if count == 0 {
			return 0
		}
		return sum / float64(count)
	}
	return totalPV / totalV
}

// computeIS computes the implementation shortfall benchmark:
// the price at the decision point (first execution timestamp).
func computeIS(executions []Execution, snapshots []MarketSnapshot) float64 {
	if len(executions) == 0 || len(snapshots) == 0 {
		return 0
	}

	// Decision price = price at the time of first execution.
	snap := findClosestSnapshot(snapshots, executions[0].TimestampNS)
	if snap == nil {
		return 0
	}

	if p, ok := snap.Prices[executions[0].Venue]; ok {
		return p
	}
	return snap.VWAP
}

// estimatePValue provides a rough p-value for the delta being significant.
// Uses a heuristic: larger deltas relative to confidence are more significant.
func estimatePValue(delta, confidence float64, n int) float64 {
	if n == 0 || confidence == 0 {
		return 1.0
	}

	// Heuristic: treat the test statistic as |delta| * sqrt(n) * confidence.
	// Map through a sigmoid-like function.
	t := math.Abs(delta) * math.Sqrt(float64(n)) * confidence
	if t <= 0 {
		return 1.0
	}

	// Approximate p-value using complementary error function relation.
	// p ~ 2 * Phi(-t) where Phi is the normal CDF.
	p := math.Erfc(t / math.Sqrt(2))
	if p < 1e-15 {
		p = 1e-15
	}
	if p > 1.0 {
		p = 1.0
	}
	return p
}
