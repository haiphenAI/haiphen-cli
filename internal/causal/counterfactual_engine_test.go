package causal

import (
	"math"
	"testing"
)

// ---------- Helpers ----------

func makeExecution(id, symbol, side string, qty, price float64, venue string, tsNS int64) Execution {
	return Execution{
		OrderID:     id,
		Symbol:      symbol,
		Side:        side,
		Quantity:    qty,
		FillPrice:   price,
		Venue:       venue,
		TimestampNS: tsNS,
	}
}

func makeSnapshot(tsNS int64, prices map[string]float64, vwap, twap, vol float64) MarketSnapshot {
	return MarketSnapshot{
		TimestampNS: tsNS,
		Prices:      prices,
		VWAP:        vwap,
		TWAP:        twap,
		Volume:      vol,
	}
}

// ---------- Test: Venue Routing Counterfactual ----------

func TestCounterfactualEngine_VenueRouting(t *testing.T) {
	tests := []struct {
		name        string
		executions  []Execution
		snapshots   []MarketSnapshot
		scenario    Scenario
		wantBetter  bool // expect improvement over actual
		wantConfGt0 bool
	}{
		{
			name: "cheaper_alternative_venue",
			executions: []Execution{
				makeExecution("o1", "AAPL", "buy", 100, 100.05, "venue-a", 1000),
			},
			snapshots: []MarketSnapshot{
				makeSnapshot(1000, map[string]float64{"venue-a": 100.05, "venue-b": 100.02}, 100.03, 100.04, 10000),
			},
			scenario: Scenario{
				Name:     "route_to_venue_b",
				Type:     ScenarioVenue,
				AltVenue: "venue-b",
			},
			wantBetter:  true,
			wantConfGt0: true,
		},
		{
			name: "more_expensive_alternative",
			executions: []Execution{
				makeExecution("o1", "AAPL", "buy", 100, 100.00, "venue-a", 1000),
			},
			snapshots: []MarketSnapshot{
				makeSnapshot(1000, map[string]float64{"venue-a": 100.00, "venue-b": 100.10}, 100.05, 100.05, 10000),
			},
			scenario: Scenario{
				Name:     "route_to_venue_b",
				Type:     ScenarioVenue,
				AltVenue: "venue-b",
			},
			wantBetter:  false,
			wantConfGt0: true,
		},
		{
			name: "sell_side_venue_routing",
			executions: []Execution{
				makeExecution("o1", "AAPL", "sell", 50, 99.95, "venue-a", 1000),
			},
			snapshots: []MarketSnapshot{
				makeSnapshot(1000, map[string]float64{"venue-a": 99.95, "venue-b": 100.00}, 99.97, 99.98, 10000),
			},
			scenario: Scenario{
				Name:     "route_to_venue_b",
				Type:     ScenarioVenue,
				AltVenue: "venue-b",
			},
			wantBetter:  true,
			wantConfGt0: true,
		},
		{
			name: "missing_venue_data",
			executions: []Execution{
				makeExecution("o1", "AAPL", "buy", 100, 100.05, "venue-a", 1000),
			},
			snapshots: []MarketSnapshot{
				makeSnapshot(1000, map[string]float64{"venue-a": 100.05}, 100.05, 100.05, 10000),
			},
			scenario: Scenario{
				Name:     "route_to_venue_c",
				Type:     ScenarioVenue,
				AltVenue: "venue-c",
			},
			// When no fills match, simPnL=0 and actualPnL is negative (cost of buying),
			// so delta = 0 - (-10005) = positive. The confidence should be 0 though.
			wantBetter:  true, // delta is technically positive since actual is negative cost
			wantConfGt0: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			dc := NewDAGConstructor(cfg)
			dag := dc.Construct(nil) // Empty DAG for counterfactual test.

			engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
			report := engine.Simulate(tt.executions, tt.snapshots, []Scenario{tt.scenario})

			if len(report.Alternatives) != 1 {
				t.Fatalf("expected 1 alternative, got %d", len(report.Alternatives))
			}

			result := report.Alternatives[0]
			if tt.wantBetter && result.Delta <= 0 {
				t.Errorf("expected positive delta (improvement), got %.4f", result.Delta)
			}
			if !tt.wantBetter && result.Delta > 0 {
				t.Errorf("expected non-positive delta, got %.4f", result.Delta)
			}
			if tt.wantConfGt0 && result.Confidence <= 0 {
				t.Errorf("expected positive confidence, got %.4f", result.Confidence)
			}
		})
	}
}

// ---------- Test: Timing Counterfactual ----------

func TestCounterfactualEngine_Timing(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.00, "venue-a", baseNS),
	}

	snapshots := []MarketSnapshot{
		makeSnapshot(baseNS-100_000_000, map[string]float64{"venue-a": 99.90}, 99.90, 99.90, 10000),
		makeSnapshot(baseNS, map[string]float64{"venue-a": 100.00}, 100.00, 100.00, 10000),
		makeSnapshot(baseNS+100_000_000, map[string]float64{"venue-a": 100.10}, 100.10, 100.10, 10000),
	}

	tests := []struct {
		name           string
		offsetNS       int64
		wantImprovement bool
	}{
		{
			name:           "execute_earlier_cheaper",
			offsetNS:       -100_000_000, // 100ms earlier
			wantImprovement: true,
		},
		{
			name:           "execute_later_more_expensive",
			offsetNS:       100_000_000, // 100ms later
			wantImprovement: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			dc := NewDAGConstructor(cfg)
			dag := dc.Construct(nil)

			engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
			report := engine.Simulate(executions, snapshots, []Scenario{
				{
					Name:           tt.name,
					Type:           ScenarioTiming,
					TimingOffsetNS: tt.offsetNS,
				},
			})

			if len(report.Alternatives) != 1 {
				t.Fatalf("expected 1 alternative, got %d", len(report.Alternatives))
			}

			result := report.Alternatives[0]
			if tt.wantImprovement && result.Delta <= 0 {
				t.Errorf("expected positive delta, got %.4f", result.Delta)
			}
			if !tt.wantImprovement && result.Delta > 0 {
				t.Errorf("expected non-positive delta, got %.4f", result.Delta)
			}

			if result.Confidence <= 0 || result.Confidence > 1 {
				t.Errorf("confidence out of range: %.4f", result.Confidence)
			}
		})
	}
}

// ---------- Test: Size/Algo Counterfactual ----------

func TestCounterfactualEngine_SizeAlgo(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.05, "venue-a", baseNS),
		makeExecution("o2", "AAPL", "buy", 100, 100.08, "venue-a", baseNS+1_000_000),
		makeExecution("o3", "AAPL", "buy", 100, 100.10, "venue-a", baseNS+2_000_000),
	}

	snapshots := []MarketSnapshot{
		makeSnapshot(baseNS, map[string]float64{"venue-a": 100.05}, 100.00, 100.02, 50000),
		makeSnapshot(baseNS+1_000_000, map[string]float64{"venue-a": 100.08}, 100.03, 100.05, 50000),
		makeSnapshot(baseNS+2_000_000, map[string]float64{"venue-a": 100.10}, 100.05, 100.07, 50000),
	}

	tests := []struct {
		name    string
		algo    string
		wantPnL bool // just check it produces a result
	}{
		{"twap_simulation", "twap", true},
		{"vwap_simulation", "vwap", true},
		{"is_simulation", "is", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			dc := NewDAGConstructor(cfg)
			dag := dc.Construct(nil)

			engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
			report := engine.Simulate(executions, snapshots, []Scenario{
				{Name: tt.name, Type: ScenarioSize, AltAlgo: tt.algo},
			})

			if len(report.Alternatives) != 1 {
				t.Fatalf("expected 1 alternative, got %d", len(report.Alternatives))
			}

			result := report.Alternatives[0]
			if result.Confidence <= 0 {
				t.Errorf("expected positive confidence for %s", tt.algo)
			}
			// Explanation should mention the algo.
			if result.Explanation == "" {
				t.Errorf("expected non-empty explanation for %s", tt.algo)
			}
		})
	}
}

// ---------- Test: TWAP vs VWAP Slippage ----------

func TestCounterfactualEngine_TWAPvsVWAP_SlippageCost(t *testing.T) {
	// Acceptance criterion: TWAP vs VWAP comparison shows slippage cost with p-value.
	baseNS := int64(1_000_000_000_000)

	// Actual execution: bought 500 shares at ascending prices.
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.00, "venue-a", baseNS),
		makeExecution("o2", "AAPL", "buy", 100, 100.50, "venue-a", baseNS+60_000_000_000),
		makeExecution("o3", "AAPL", "buy", 100, 101.00, "venue-a", baseNS+120_000_000_000),
		makeExecution("o4", "AAPL", "buy", 100, 101.50, "venue-a", baseNS+180_000_000_000),
		makeExecution("o5", "AAPL", "buy", 100, 102.00, "venue-a", baseNS+240_000_000_000),
	}

	// Market data: VWAP was lower than execution prices.
	snapshots := []MarketSnapshot{
		makeSnapshot(baseNS, nil, 100.00, 100.00, 100000),
		makeSnapshot(baseNS+60_000_000_000, nil, 100.30, 100.25, 100000),
		makeSnapshot(baseNS+120_000_000_000, nil, 100.70, 100.50, 100000),
		makeSnapshot(baseNS+180_000_000_000, nil, 101.00, 100.75, 100000),
		makeSnapshot(baseNS+240_000_000_000, nil, 101.30, 101.00, 100000),
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
	report := engine.Simulate(executions, snapshots, []Scenario{
		{Name: "twap", Type: ScenarioSize, AltAlgo: "twap"},
		{Name: "vwap", Type: ScenarioSize, AltAlgo: "vwap"},
	})

	if len(report.Alternatives) != 2 {
		t.Fatalf("expected 2 alternatives, got %d", len(report.Alternatives))
	}

	// Both should produce p-values.
	for _, alt := range report.Alternatives {
		if alt.PValue <= 0 || alt.PValue > 1 {
			t.Errorf("%s: p-value out of range: %.6f", alt.Scenario.Name, alt.PValue)
		}
		if alt.Confidence <= 0 {
			t.Errorf("%s: expected positive confidence", alt.Scenario.Name)
		}
	}

	// Best execution proof should be set.
	if report.BestExecutionProof == "" {
		t.Error("expected non-empty best execution proof")
	}
}

// ---------- Test: Empty Input ----------

func TestCounterfactualEngine_EmptyExecutions(t *testing.T) {
	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
	report := engine.Simulate(nil, nil, []Scenario{
		{Name: "test", Type: ScenarioVenue, AltVenue: "venue-b"},
	})

	if report.BestExecutionProof != "no_executions" {
		t.Errorf("expected 'no_executions', got '%s'", report.BestExecutionProof)
	}
	if len(report.Alternatives) != 0 {
		t.Errorf("expected 0 alternatives, got %d", len(report.Alternatives))
	}
}

// ---------- Test: Custom Scenario ----------

func TestCounterfactualEngine_Custom(t *testing.T) {
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.05, "venue-a", 1000),
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
	report := engine.Simulate(executions, nil, []Scenario{
		{Name: "custom_fill", Type: ScenarioCustom, CustomFillPrice: 100.02},
	})

	if len(report.Alternatives) != 1 {
		t.Fatalf("expected 1 alternative, got %d", len(report.Alternatives))
	}

	result := report.Alternatives[0]
	// Buying at 100.02 instead of 100.05 saves $0.03/share * 100 = $3.00.
	expectedDelta := 0.03 * 100
	if math.Abs(result.Delta-expectedDelta) > 0.1 {
		t.Errorf("expected delta ~%.2f, got %.4f", expectedDelta, result.Delta)
	}
}

// ---------- Test: Best Execution Proof ----------

func TestCounterfactualEngine_BestExecutionProof(t *testing.T) {
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.00, "venue-a", 1000),
	}
	snapshots := []MarketSnapshot{
		makeSnapshot(1000, map[string]float64{"venue-a": 100.00, "venue-b": 100.05}, 100.02, 100.02, 10000),
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
	report := engine.Simulate(executions, snapshots, []Scenario{
		{Name: "venue_b", Type: ScenarioVenue, AltVenue: "venue-b"},
	})

	// Actual was cheaper (100.00 vs 100.05+slippage), so actual is optimal.
	if report.BestExecutionProof != "actual_execution_optimal" {
		t.Errorf("expected 'actual_execution_optimal', got '%s'", report.BestExecutionProof)
	}
}

// ---------- Test: Multiple Scenarios Ranked ----------

func TestCounterfactualEngine_MultipleScenarioRanking(t *testing.T) {
	executions := []Execution{
		makeExecution("o1", "AAPL", "buy", 100, 100.10, "venue-a", 1000),
	}
	snapshots := []MarketSnapshot{
		makeSnapshot(1000, map[string]float64{
			"venue-a": 100.10,
			"venue-b": 100.05,
			"venue-c": 100.00,
		}, 100.05, 100.05, 10000),
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	engine := NewCounterfactualEngine(dag, DefaultCounterfactualConfig())
	report := engine.Simulate(executions, snapshots, []Scenario{
		{Name: "venue_b", Type: ScenarioVenue, AltVenue: "venue-b"},
		{Name: "venue_c", Type: ScenarioVenue, AltVenue: "venue-c"},
	})

	if len(report.Alternatives) != 2 {
		t.Fatalf("expected 2 alternatives, got %d", len(report.Alternatives))
	}

	// Results should be sorted by delta descending (best first).
	if report.Alternatives[0].Delta < report.Alternatives[1].Delta {
		t.Error("alternatives should be sorted by delta descending")
	}

	// Best execution should be venue-c (cheapest).
	if report.BestExecution == nil {
		t.Fatal("expected non-nil best execution")
	}
	if report.BestExecution.Scenario.AltVenue != "venue-c" {
		t.Errorf("expected venue-c as best, got %s", report.BestExecution.Scenario.AltVenue)
	}
}

// ---------- Test: computeActualPnL ----------

func TestComputeActualPnL(t *testing.T) {
	tests := []struct {
		name       string
		executions []Execution
		wantPnL    float64
	}{
		{
			name:       "single_buy",
			executions: []Execution{makeExecution("o1", "AAPL", "buy", 100, 100.00, "v", 0)},
			wantPnL:    -10000.0, // cost of buying
		},
		{
			name:       "single_sell",
			executions: []Execution{makeExecution("o1", "AAPL", "sell", 100, 100.00, "v", 0)},
			wantPnL:    10000.0, // proceeds from selling
		},
		{
			name: "buy_and_sell_profit",
			executions: []Execution{
				makeExecution("o1", "AAPL", "buy", 100, 100.00, "v", 0),
				makeExecution("o2", "AAPL", "sell", 100, 101.00, "v", 1000),
			},
			wantPnL: 100.0, // $1/share * 100 shares
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := computeActualPnL(tt.executions)
			if math.Abs(got-tt.wantPnL) > 0.01 {
				t.Errorf("computeActualPnL() = %.2f, want %.2f", got, tt.wantPnL)
			}
		})
	}
}

// ---------- Test: findClosestSnapshot ----------

func TestFindClosestSnapshot(t *testing.T) {
	snapshots := []MarketSnapshot{
		makeSnapshot(1000, nil, 0, 0, 0),
		makeSnapshot(2000, nil, 0, 0, 0),
		makeSnapshot(3000, nil, 0, 0, 0),
	}

	tests := []struct {
		name   string
		tsNS   int64
		wantTS int64
	}{
		{"exact_match", 2000, 2000},
		{"before_first", 500, 1000},
		{"after_last", 5000, 3000},
		{"between_closer_to_first", 1400, 1000},
		{"between_closer_to_second", 1600, 2000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := findClosestSnapshot(snapshots, tt.tsNS)
			if snap == nil {
				t.Fatal("expected non-nil snapshot")
			}
			if snap.TimestampNS != tt.wantTS {
				t.Errorf("got timestamp %d, want %d", snap.TimestampNS, tt.wantTS)
			}
		})
	}

	t.Run("empty_snapshots", func(t *testing.T) {
		snap := findClosestSnapshot(nil, 1000)
		if snap != nil {
			t.Error("expected nil for empty snapshots")
		}
	})
}

// ---------- Test: TWAP/VWAP ----------

func TestComputeTWAP(t *testing.T) {
	snapshots := []MarketSnapshot{
		makeSnapshot(1000, nil, 0, 100.0, 0),
		makeSnapshot(2000, nil, 0, 101.0, 0),
		makeSnapshot(3000, nil, 0, 102.0, 0),
	}
	twap := computeTWAP(snapshots)
	expected := 101.0
	if math.Abs(twap-expected) > 0.01 {
		t.Errorf("TWAP = %.4f, want %.4f", twap, expected)
	}
}

func TestComputeVWAP(t *testing.T) {
	snapshots := []MarketSnapshot{
		makeSnapshot(1000, nil, 100.0, 0, 1000),
		makeSnapshot(2000, nil, 101.0, 0, 2000),
		makeSnapshot(3000, nil, 102.0, 0, 3000),
	}
	vwap := computeVWAP(snapshots)
	// (100*1000 + 101*2000 + 102*3000) / (1000+2000+3000) = 608000/6000 = 101.333
	expected := 608000.0 / 6000.0
	if math.Abs(vwap-expected) > 0.01 {
		t.Errorf("VWAP = %.4f, want %.4f", vwap, expected)
	}
}

// ---------- Test: estimatePValue ----------

func TestEstimatePValue(t *testing.T) {
	tests := []struct {
		name       string
		delta      float64
		confidence float64
		n          int
		wantLt1    bool
	}{
		{"zero_delta", 0, 0.9, 10, false},
		{"large_delta", 100.0, 0.9, 100, true},
		{"small_delta", 0.001, 0.5, 3, true},
		{"zero_n", 5.0, 0.8, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := estimatePValue(tt.delta, tt.confidence, tt.n)
			if p < 0 || p > 1 {
				t.Errorf("p-value out of range: %.6f", p)
			}
			if tt.wantLt1 && p >= 1.0 {
				t.Errorf("expected p < 1, got %.6f", p)
			}
		})
	}
}
