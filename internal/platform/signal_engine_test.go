package platform

import (
	"math"
	"sync"
	"testing"
	"time"
)

func mkMarketData() MarketData {
	return MarketData{
		Symbol:         "AAPL250321C00200000",
		Underlying:     "AAPL",
		OptionType:     "call",
		StrikePrice:    200.0,
		ExpirationDate: time.Now().AddDate(0, 1, 0).Format("2006-01-02"),
		Bid:            5.50,
		Ask:            5.70,
		Last:           5.60,
		IV:             0.25,
		Volume:         500,
		OpenInterest:   1200,
		SpotPrice:      195.0,
		RiskFreeRate:   0.05,
		DividendYield:  0.005,
		Timestamp:      time.Now(),
	}
}

func TestComputeGreeks_CallOption(t *testing.T) {
	data := mkMarketData()
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)
	mid := (data.Bid + data.Ask) / 2
	greeks := computeGreeks(data, mid, tte)

	// Call delta should be between 0 and 1.
	if greeks.Delta < 0 || greeks.Delta > 1 {
		t.Errorf("call delta = %f, want in [0,1]", greeks.Delta)
	}

	// Gamma should be positive.
	if greeks.Gamma <= 0 {
		t.Errorf("gamma = %f, want > 0", greeks.Gamma)
	}

	// Vega should be positive.
	if greeks.Vega <= 0 {
		t.Errorf("vega = %f, want > 0", greeks.Vega)
	}

	// Theta should be negative for long options (daily).
	if greeks.Theta >= 0 {
		t.Errorf("theta = %f, want < 0 (time decay)", greeks.Theta)
	}
}

func TestComputeGreeks_PutOption(t *testing.T) {
	data := mkMarketData()
	data.OptionType = "put"
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)
	mid := (data.Bid + data.Ask) / 2
	greeks := computeGreeks(data, mid, tte)

	// Put delta should be between -1 and 0.
	if greeks.Delta > 0 || greeks.Delta < -1 {
		t.Errorf("put delta = %f, want in [-1,0]", greeks.Delta)
	}
}

func TestComputeGreeks_InvalidInputs(t *testing.T) {
	tests := []struct {
		name string
		data MarketData
	}{
		{"zero IV", MarketData{SpotPrice: 100, StrikePrice: 100, IV: 0, OptionType: "call"}},
		{"zero spot", MarketData{SpotPrice: 0, StrikePrice: 100, IV: 0.2, OptionType: "call"}},
		{"zero strike", MarketData{SpotPrice: 100, StrikePrice: 0, IV: 0.2, OptionType: "call"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			greeks := computeGreeks(tt.data, 5.0, 0.1)
			if greeks != (Greeks{}) {
				t.Errorf("expected zero greeks for %s, got %+v", tt.name, greeks)
			}
		})
	}
}

func TestNormCDF(t *testing.T) {
	tests := []struct {
		x    float64
		want float64
	}{
		{0, 0.5},
		{-10, 0.0},
		{10, 1.0},
	}
	for _, tt := range tests {
		got := normCDF(tt.x)
		if math.Abs(got-tt.want) > 0.001 {
			t.Errorf("normCDF(%f) = %f, want ~%f", tt.x, got, tt.want)
		}
	}
}

func TestNormPDF(t *testing.T) {
	// normPDF(0) should be 1/sqrt(2*pi) ~= 0.3989
	got := normPDF(0)
	want := 1.0 / math.Sqrt(2*math.Pi)
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("normPDF(0) = %f, want %f", got, want)
	}
}

func TestTimeToExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		expDate string
		wantGT  float64
	}{
		{"30 days out", "2026-01-31", 0.07},
		{"1 year out", "2027-01-01", 0.99},
		{"expired", "2025-12-31", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := timeToExpiry(tt.expDate, now)
			if got < tt.wantGT {
				t.Errorf("timeToExpiry(%s) = %f, want > %f", tt.expDate, got, tt.wantGT)
			}
		})
	}
}

func TestTimeToExpiry_BadFormat(t *testing.T) {
	got := timeToExpiry("not-a-date", time.Now())
	if got != 0 {
		t.Errorf("timeToExpiry(invalid) = %f, want 0", got)
	}
}

func TestEvaluateVAEdge(t *testing.T) {
	data := mkMarketData()
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)
	mid := (data.Bid + data.Ask) / 2
	greeks := computeGreeks(data, mid, tte)

	edge, conf := evaluateVAEdge(data, greeks, tte)

	// Edge can be positive or negative; we just check it's computable.
	if math.IsNaN(edge) {
		t.Error("VA edge is NaN")
	}
	if conf < 0 || conf > 1 {
		t.Errorf("VA confidence = %f, want in [0,1]", conf)
	}
}

func TestEvaluateVAEdge_ZeroIV(t *testing.T) {
	data := mkMarketData()
	data.IV = 0
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)
	edge, conf := evaluateVAEdge(data, Greeks{}, tte)
	if edge != 0 || conf != 0 {
		t.Errorf("zero IV: edge=%f conf=%f, want 0,0", edge, conf)
	}
}

func TestEvaluatePCPEdge(t *testing.T) {
	data := mkMarketData()
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)

	edge, conf := evaluatePCPEdge(data, tte)
	if math.IsNaN(edge) {
		t.Error("PCP edge is NaN")
	}
	if conf < 0 || conf > 1 {
		t.Errorf("PCP confidence = %f, want in [0,1]", conf)
	}
}

func TestDeterminePCPSide(t *testing.T) {
	tests := []struct {
		name       string
		optionType string
		spot       float64
		strike     float64
		bid, ask   float64
		want       string
	}{
		{"ITM call cheap", "call", 210, 200, 5.0, 5.5, "buy"},
		{"OTM call expensive", "call", 190, 200, 15.0, 15.5, "sell"},
		{"ITM put cheap", "put", 190, 200, 5.0, 5.5, "buy"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := MarketData{
				OptionType:  tt.optionType,
				SpotPrice:   tt.spot,
				StrikePrice: tt.strike,
				Bid:         tt.bid,
				Ask:         tt.ask,
			}
			got := determinePCPSide(data)
			if got != tt.want {
				t.Errorf("determinePCPSide = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSignalEngine_ProcessMarketData(t *testing.T) {
	cfg := SignalEngineConfig{
		Filter: DefaultSignalFilter(),
	}
	eng := NewSignalEngine(cfg)

	data := mkMarketData()
	signals := eng.ProcessMarketData(data)

	// With reasonable market data, we may or may not get signals
	// depending on whether there's an edge. Just verify no panics
	// and signals are well-formed.
	for _, sig := range signals {
		if sig.Symbol == "" {
			t.Error("signal symbol is empty")
		}
		if sig.SignalType == "" {
			t.Error("signal type is empty")
		}
		if sig.Side != "buy" && sig.Side != "sell" {
			t.Errorf("signal side = %q, want buy or sell", sig.Side)
		}
		if sig.Confidence < 0 || sig.Confidence > 1 {
			t.Errorf("signal confidence = %f, out of [0,1]", sig.Confidence)
		}
		if len(sig.Gates) == 0 {
			t.Error("signal has no gates")
		}
	}
}

func TestSignalEngine_OnSignalCallback(t *testing.T) {
	// Use very loose filter to ensure signals fire.
	cfg := SignalEngineConfig{
		Filter: SignalFilter{
			MinEdge:       0.001,
			MinConfidence: 0.01,
			MinVolume:     1,
			MinOI:         1,
			MaxSpread:     1.0,
			MinDelta:      0.0,
			MaxDelta:      1.0,
		},
	}
	eng := NewSignalEngine(cfg)

	var mu sync.Mutex
	var received []TradingSignal
	eng.OnSignal(func(sig TradingSignal) {
		mu.Lock()
		received = append(received, sig)
		mu.Unlock()
	})

	data := mkMarketData()
	result := eng.ProcessMarketData(data)

	mu.Lock()
	defer mu.Unlock()

	if len(result) != len(received) {
		t.Errorf("callback received %d signals, ProcessMarketData returned %d",
			len(received), len(result))
	}
}

func TestSignalEngine_UpdateFilter(t *testing.T) {
	eng := NewSignalEngine(SignalEngineConfig{Filter: DefaultSignalFilter()})

	newFilter := SignalFilter{MinEdge: 999}
	eng.UpdateFilter(newFilter)

	if eng.Config().Filter.MinEdge != 999 {
		t.Errorf("UpdateFilter did not take effect: MinEdge = %f", eng.Config().Filter.MinEdge)
	}
}

func TestEvaluateGates_TableDriven(t *testing.T) {
	tests := []struct {
		name       string
		filter     SignalFilter
		data       MarketData
		sig        TradingSignal
		wantPassed int
		wantTotal  int
	}{
		{
			name: "all pass",
			filter: SignalFilter{
				MinEdge: 0.01, MinConfidence: 0.5,
				MinVolume: 10, MinOI: 50,
				MaxSpread: 0.10, MinDelta: 0.1, MaxDelta: 0.9,
			},
			data: MarketData{Bid: 5.0, Ask: 5.2, Volume: 100, OpenInterest: 200},
			sig:  TradingSignal{Edge: 0.1, Confidence: 0.8},
			wantPassed: 6,
			wantTotal:  6,
		},
		{
			name: "edge fails",
			filter: SignalFilter{
				MinEdge: 1.0, MinConfidence: 0.1,
				MinVolume: 1, MinOI: 1,
			},
			data: MarketData{Bid: 5.0, Ask: 5.2, Volume: 100, OpenInterest: 200},
			sig:  TradingSignal{Edge: 0.01, Confidence: 0.8},
			wantPassed: 5,
			wantTotal:  6,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := &SignalEngine{config: SignalEngineConfig{Filter: tt.filter}}
			greeks := Greeks{Delta: 0.5}
			gates := eng.evaluateGates(tt.data, greeks, tt.sig)

			if len(gates) != tt.wantTotal {
				t.Errorf("gate count = %d, want %d", len(gates), tt.wantTotal)
			}

			passed := 0
			for _, g := range gates {
				if g.Passed {
					passed++
				}
			}
			if passed != tt.wantPassed {
				t.Errorf("gates passed = %d, want %d", passed, tt.wantPassed)
			}
		})
	}
}

func TestAllGatesPassed(t *testing.T) {
	tests := []struct {
		name  string
		gates []GateResult
		want  bool
	}{
		{"all passed", []GateResult{{Passed: true}, {Passed: true}}, true},
		{"one failed", []GateResult{{Passed: true}, {Passed: false}}, false},
		{"empty", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := allGatesPassed(tt.gates); got != tt.want {
				t.Errorf("allGatesPassed = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewSignalEngine(t *testing.T) {
	cfg := SignalEngineConfig{
		Filter: DefaultSignalFilter(),
		DryRun: true,
	}
	eng := NewSignalEngine(cfg)
	if eng == nil {
		t.Fatal("NewSignalEngine returned nil")
	}
	if !eng.Config().DryRun {
		t.Error("DryRun not set")
	}
}

func TestProcessMarketData_ExpiredOption(t *testing.T) {
	cfg := SignalEngineConfig{Filter: DefaultSignalFilter()}
	eng := NewSignalEngine(cfg)

	data := mkMarketData()
	data.ExpirationDate = "2020-01-01" // expired

	signals := eng.ProcessMarketData(data)
	if len(signals) != 0 {
		t.Errorf("expired option should produce 0 signals, got %d", len(signals))
	}
}

func TestProcessMarketData_ZeroMid(t *testing.T) {
	cfg := SignalEngineConfig{Filter: DefaultSignalFilter()}
	eng := NewSignalEngine(cfg)

	data := mkMarketData()
	data.Bid = 0
	data.Ask = 0

	signals := eng.ProcessMarketData(data)
	if len(signals) != 0 {
		t.Errorf("zero mid should produce 0 signals, got %d", len(signals))
	}
}

func TestDefaultSignalFilter(t *testing.T) {
	f := DefaultSignalFilter()
	if f.MinEdge <= 0 {
		t.Error("default MinEdge should be > 0")
	}
	if f.MinConfidence <= 0 || f.MinConfidence >= 1 {
		t.Errorf("default MinConfidence = %f, want in (0,1)", f.MinConfidence)
	}
}
