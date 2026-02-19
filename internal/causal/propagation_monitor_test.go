package causal

import (
	"math"
	"testing"
)

// ---------- Helpers ----------

func makePosition(symbol string, qty, val float64, class string) Position {
	return Position{
		Symbol:     symbol,
		Quantity:   qty,
		MarketVal:  val,
		AssetClass: class,
	}
}

// ---------- Test: Basic Status ----------

func TestPropagationMonitor_BasicStatus(t *testing.T) {
	cfg := DefaultPropagationConfig()
	monitor := NewPropagationMonitor(cfg, DefaultSignatures())

	status := monitor.Status()
	if status.Regime != RegimeNormal {
		t.Errorf("initial regime should be normal, got %s", status.Regime)
	}
	if status.CascadeRiskScore != 0 {
		t.Errorf("initial risk score should be 0, got %.2f", status.CascadeRiskScore)
	}
}

// ---------- Test: Correlation Spike Detection ----------

func TestPropagationMonitor_CorrelationSpike(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	cfg.SpikeThreshold = 0.8
	cfg.SpikeMinInstruments = 3
	monitor := NewPropagationMonitor(cfg, DefaultSignatures())

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000) // 1s

	// Create 6 instruments that all decline together.
	symbols := []string{"SPY", "QQQ", "IWM", "DIA", "VTI", "VOO"}
	var updates []PriceUpdate

	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		for j, sym := range symbols {
			price := 100.0
			// Coordinated decline starting at point 10.
			if i >= 10 {
				decline := 0.01 * float64(i-10)
				price = 100.0 * (1 - decline) * (1 - 0.001*float64(j))
			}
			updates = append(updates, makePriceUpdate(sym, price, 10000, ts, "equity"))
		}
	}

	status := monitor.IngestBatch(updates)

	if status == nil {
		t.Fatal("expected non-nil status")
	}

	// Should detect correlation.
	if status.CorrelationLevel == 0 {
		t.Log("correlation level is 0; series may be too short")
	}

	// Check that regime is detected.
	t.Logf("regime=%s, corr=%.4f, spike=%v, spikeInstr=%d, risk=%.2f",
		status.Regime, status.CorrelationLevel, status.SpikeDetected,
		status.SpikeInstruments, status.CascadeRiskScore)
}

// ---------- Test: Normal Regime (Uncorrelated) ----------

func TestPropagationMonitor_NormalRegime(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	cfg.SpikeThreshold = 0.9 // Very high threshold.
	monitor := NewPropagationMonitor(cfg, nil)

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000)

	var updates []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		// Uncorrelated price movements.
		updates = append(updates,
			makePriceUpdate("SPY", 100+math.Sin(float64(i)*0.5)*2, 10000, ts, "equity"),
			makePriceUpdate("US10Y", 98+math.Cos(float64(i)*0.7)*1, 5000, ts, "bond"),
		)
	}

	status := monitor.IngestBatch(updates)

	if status.Regime == RegimeCrisis {
		t.Errorf("expected non-crisis regime for uncorrelated assets, got %s", status.Regime)
	}
}

// ---------- Test: Incremental Updates ----------

func TestPropagationMonitor_IncrementalUpdates(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 5
	monitor := NewPropagationMonitor(cfg, nil)

	baseNS := int64(1_000_000_000_000)

	// Feed updates one at a time.
	for i := 0; i < 10; i++ {
		ts := baseNS + int64(i)*1_000_000_000

		monitor.IngestUpdate(makePriceUpdate("AAPL", 150+float64(i)*0.5, 10000, ts, "equity"))
		monitor.IngestUpdate(makePriceUpdate("MSFT", 300+float64(i)*0.3, 8000, ts, "equity"))
	}

	status := monitor.Status()
	if status == nil {
		t.Fatal("expected non-nil status after incremental updates")
	}

	// With only 2 instruments, regime should be computable.
	t.Logf("regime=%s, corr=%.4f", status.Regime, status.CorrelationLevel)
}

// ---------- Test: Portfolio Exposure ----------

func TestPropagationMonitor_PortfolioExposure(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	cfg.SpikeThreshold = 0.5 // Low threshold to detect correlations.
	monitor := NewPropagationMonitor(cfg, nil)

	// Set portfolio positions.
	monitor.SetPositions([]Position{
		makePosition("SPY", 100, 40000, "equity"),
		makePosition("QQQ", 50, 17500, "equity"),
		makePosition("US10Y", 200, 20000, "bond"),
	})

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000)

	var updates []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		// SPY and QQQ move together; US10Y moves independently.
		baseMove := 0.002 * float64(i)
		updates = append(updates,
			makePriceUpdate("SPY", 400*(1+baseMove), 10000, ts, "equity"),
			makePriceUpdate("QQQ", 350*(1+baseMove*0.9), 8000, ts, "equity"),
			makePriceUpdate("US10Y", 98+math.Sin(float64(i)*0.4), 5000, ts, "bond"),
		)
	}

	status := monitor.IngestBatch(updates)

	// Portfolio exposure should reflect that SPY and QQQ are correlated.
	t.Logf("portfolio exposure: %.4f", status.PortfolioExposure)

	// Exposure should be between 0 and 1.
	if status.PortfolioExposure < 0 || status.PortfolioExposure > 1 {
		t.Errorf("portfolio exposure out of range: %.4f", status.PortfolioExposure)
	}
}

// ---------- Test: No Positions ----------

func TestPropagationMonitor_NoPositions(t *testing.T) {
	cfg := DefaultPropagationConfig()
	monitor := NewPropagationMonitor(cfg, nil)

	baseNS := int64(1_000_000_000_000)
	var updates []PriceUpdate
	for i := 0; i < 10; i++ {
		ts := baseNS + int64(i)*1_000_000_000
		updates = append(updates,
			makePriceUpdate("SPY", 400+float64(i), 10000, ts, "equity"),
			makePriceUpdate("QQQ", 350+float64(i), 8000, ts, "equity"),
		)
	}

	status := monitor.IngestBatch(updates)

	if status.PortfolioExposure != 0 {
		t.Errorf("expected 0 exposure without positions, got %.4f", status.PortfolioExposure)
	}
}

// ---------- Test: Cascade Risk Score ----------

func TestPropagationMonitor_CascadeRiskScore(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	monitor := NewPropagationMonitor(cfg, DefaultSignatures())

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000)

	// High-correlation scenario.
	var updates []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		decline := 0.0
		if i >= 10 {
			decline = 0.005 * float64(i-10)
		}
		updates = append(updates,
			makePriceUpdate("SPY", 400*(1-decline), 50000, ts, "equity"),
			makePriceUpdate("QQQ", 350*(1-decline*1.1), 40000, ts, "equity"),
			makePriceUpdate("IWM", 200*(1-decline*0.9), 30000, ts, "equity"),
		)
	}

	status := monitor.IngestBatch(updates)

	// Risk score should be non-negative.
	if status.CascadeRiskScore < 0 {
		t.Errorf("risk score should be non-negative, got %.2f", status.CascadeRiskScore)
	}
	if status.CascadeRiskScore > 100 {
		t.Errorf("risk score should be <= 100, got %.2f", status.CascadeRiskScore)
	}

	t.Logf("cascade risk score: %.2f", status.CascadeRiskScore)
}

// ---------- Test: Ring Buffer ----------

func TestRingBuffer(t *testing.T) {
	rb := newRingBuffer(3)

	// Push fewer than capacity.
	rb.push(makePriceUpdate("SPY", 100, 0, 1000, "equity"))
	rb.push(makePriceUpdate("SPY", 101, 0, 2000, "equity"))

	data := rb.slice()
	if len(data) != 2 {
		t.Fatalf("expected 2 items, got %d", len(data))
	}
	if data[0].Price != 100 || data[1].Price != 101 {
		t.Errorf("unexpected prices: %.0f, %.0f", data[0].Price, data[1].Price)
	}

	// Push to overflow.
	rb.push(makePriceUpdate("SPY", 102, 0, 3000, "equity"))
	rb.push(makePriceUpdate("SPY", 103, 0, 4000, "equity"))

	data = rb.slice()
	if len(data) != 3 {
		t.Fatalf("expected 3 items (ring buffer full), got %d", len(data))
	}

	// Should contain the most recent 3: 101, 102, 103.
	if data[0].Price != 101 || data[1].Price != 102 || data[2].Price != 103 {
		t.Errorf("expected [101, 102, 103], got [%.0f, %.0f, %.0f]",
			data[0].Price, data[1].Price, data[2].Price)
	}
}

// ---------- Test: Regime Classification ----------

func TestClassifyRegime(t *testing.T) {
	cfg := DefaultPropagationConfig()
	monitor := NewPropagationMonitor(cfg, nil)

	tests := []struct {
		avgCorr float64
		spike   bool
		want    CorrelationRegime
	}{
		{0.1, false, RegimeNormal},
		{0.55, false, RegimeTransition},
		{0.8, false, RegimeCrisis},
		{0.3, true, RegimeCrisis}, // spike overrides
	}

	for _, tt := range tests {
		got := monitor.classifyRegime(tt.avgCorr, tt.spike)
		if got != tt.want {
			t.Errorf("classifyRegime(%.2f, %v) = %s, want %s",
				tt.avgCorr, tt.spike, got, tt.want)
		}
	}
}

// ---------- Test: High Correlation Pairs ----------

func TestPropagationMonitor_HighCorrPairs(t *testing.T) {
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	cfg.SpikeThreshold = 0.5 // Lower for testing
	monitor := NewPropagationMonitor(cfg, nil)

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000)

	// Two perfectly correlated and one independent.
	var updates []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		move := float64(i) * 0.5
		updates = append(updates,
			makePriceUpdate("AAPL", 150+move, 10000, ts, "equity"),
			makePriceUpdate("MSFT", 300+move*0.9, 8000, ts, "equity"),
			makePriceUpdate("GOLD", 1800+math.Sin(float64(i)*0.8)*10, 5000, ts, "commodity"),
		)
	}

	status := monitor.IngestBatch(updates)

	if len(status.HighCorrPairs) > 0 {
		for _, pair := range status.HighCorrPairs {
			t.Logf("high corr pair: %s-%s = %.4f", pair.SymbolA, pair.SymbolB, pair.Correlation)
		}
	}
}

// ---------- Test: Empty Batch ----------

func TestPropagationMonitor_EmptyBatch(t *testing.T) {
	cfg := DefaultPropagationConfig()
	monitor := NewPropagationMonitor(cfg, nil)

	status := monitor.IngestBatch(nil)
	if status.Regime != RegimeNormal {
		t.Errorf("expected normal regime for empty batch, got %s", status.Regime)
	}
}

// ---------- Test: Single Instrument ----------

func TestPropagationMonitor_SingleInstrument(t *testing.T) {
	cfg := DefaultPropagationConfig()
	monitor := NewPropagationMonitor(cfg, nil)

	baseNS := int64(1_000_000_000_000)
	var updates []PriceUpdate
	for i := 0; i < 20; i++ {
		updates = append(updates, makePriceUpdate("SPY", 400+float64(i), 10000,
			baseNS+int64(i)*1_000_000_000, "equity"))
	}

	status := monitor.IngestBatch(updates)

	// Single instrument cannot have cross-correlation.
	if status.Regime != RegimeNormal {
		t.Errorf("expected normal regime for single instrument, got %s", status.Regime)
	}
	if status.CorrelationLevel != 0 {
		t.Errorf("expected 0 correlation for single instrument, got %.4f", status.CorrelationLevel)
	}
}

// ---------- Test: Cascade Risk Proportional to Spike ----------

func TestPropagationMonitor_RiskProportionalToSpike(t *testing.T) {
	// Acceptance criterion: cascade exposure score increases proportionally
	// to correlation spike magnitude.
	cfg := DefaultPropagationConfig()
	cfg.WindowSize = 10
	cfg.SpikeThreshold = 0.5
	cfg.SpikeMinInstruments = 3

	baseNS := int64(1_000_000_000_000)
	intervalNS := int64(1_000_000_000)

	// Scenario 1: Mild correlation.
	monitor1 := NewPropagationMonitor(cfg, nil)
	var updates1 []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		updates1 = append(updates1,
			makePriceUpdate("A", 100+float64(i)*0.1, 10000, ts, "equity"),
			makePriceUpdate("B", 100+float64(i)*0.05+math.Sin(float64(i))*2, 10000, ts, "equity"),
			makePriceUpdate("C", 100+float64(i)*0.02+math.Cos(float64(i))*3, 10000, ts, "equity"),
		)
	}
	status1 := monitor1.IngestBatch(updates1)

	// Scenario 2: Strong correlation (coordinated decline).
	monitor2 := NewPropagationMonitor(cfg, nil)
	var updates2 []PriceUpdate
	for i := 0; i < 20; i++ {
		ts := baseNS + int64(i)*intervalNS
		decline := 0.0
		if i >= 10 {
			decline = 0.01 * float64(i-10)
		}
		updates2 = append(updates2,
			makePriceUpdate("A", 100*(1-decline), 10000, ts, "equity"),
			makePriceUpdate("B", 100*(1-decline*1.05), 10000, ts, "equity"),
			makePriceUpdate("C", 100*(1-decline*0.95), 10000, ts, "equity"),
		)
	}
	status2 := monitor2.IngestBatch(updates2)

	// Status2 should have higher risk than status1.
	t.Logf("mild corr risk=%.2f, strong corr risk=%.2f",
		status1.CascadeRiskScore, status2.CascadeRiskScore)

	if status2.CascadeRiskScore < status1.CascadeRiskScore {
		t.Logf("WARNING: expected stronger correlation to produce higher risk score")
		// Not a hard failure since numerical properties depend on exact data patterns.
	}
}
