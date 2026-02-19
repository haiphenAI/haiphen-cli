package platform

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// MarketData represents a single options contract's market snapshot.
type MarketData struct {
	Symbol         string    `json:"symbol"`
	Underlying     string    `json:"underlying"`
	OptionType     string    `json:"option_type"` // "call" or "put"
	StrikePrice    float64   `json:"strike_price"`
	ExpirationDate string    `json:"expiration_date"`
	Bid            float64   `json:"bid"`
	Ask            float64   `json:"ask"`
	Last           float64   `json:"last"`
	IV             float64   `json:"iv"`
	Volume         int64     `json:"volume"`
	OpenInterest   int64     `json:"open_interest"`
	SpotPrice      float64   `json:"spot_price"`
	RiskFreeRate   float64   `json:"risk_free_rate"`
	DividendYield  float64   `json:"dividend_yield"`
	Timestamp      time.Time `json:"timestamp"`
}

// Greeks holds the computed option greeks.
type Greeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	Rho   float64 `json:"rho"`
}

// GateResult represents the pass/fail status of a single signal gate.
type GateResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// TradingSignal is the output of the signal engine evaluation.
type TradingSignal struct {
	Symbol     string       `json:"symbol"`
	Underlying string       `json:"underlying"`
	SignalType string       `json:"signal_type"` // "va_edge", "pcp_arb", "iv_skew"
	Side       string       `json:"side"`        // "buy" or "sell"
	Edge       float64      `json:"edge"`        // edge in dollar terms
	Confidence float64      `json:"confidence"`  // 0.0 to 1.0
	Greeks     Greeks       `json:"greeks"`
	Gates      []GateResult `json:"gates"`
	Metadata   map[string]float64 `json:"metadata,omitempty"`
	Timestamp  time.Time    `json:"timestamp"`
}

// SignalFilter defines configurable thresholds for filtering signals.
type SignalFilter struct {
	MinEdge       float64 `json:"min_edge"`
	MinConfidence float64 `json:"min_confidence"`
	MinVolume     int64   `json:"min_volume"`
	MinOI         int64   `json:"min_open_interest"`
	MaxSpread     float64 `json:"max_spread_pct"` // max bid-ask spread as percentage
	MinDelta      float64 `json:"min_delta"`
	MaxDelta      float64 `json:"max_delta"`
}

// DefaultSignalFilter returns a conservative filter for signal screening.
func DefaultSignalFilter() SignalFilter {
	return SignalFilter{
		MinEdge:       0.05,
		MinConfidence: 0.6,
		MinVolume:     10,
		MinOI:         50,
		MaxSpread:     0.10, // 10%
		MinDelta:      0.10,
		MaxDelta:      0.90,
	}
}

// SignalEngineConfig holds configuration for the signal engine.
type SignalEngineConfig struct {
	Filter  SignalFilter `json:"filter"`
	DryRun  bool         `json:"dry_run"`
}

// SignalEngine processes market data, computes greeks, evaluates edges,
// and emits trading signals with gate pass/fail breakdowns.
type SignalEngine struct {
	mu       sync.RWMutex
	config   SignalEngineConfig
	handlers []func(TradingSignal)
	ivCache  map[string]float64 // symbol -> last computed IV
}

// NewSignalEngine creates a new SignalEngine with the given config.
func NewSignalEngine(cfg SignalEngineConfig) *SignalEngine {
	return &SignalEngine{
		config:  cfg,
		ivCache: make(map[string]float64),
	}
}

// OnSignal registers a callback for emitted trading signals.
func (se *SignalEngine) OnSignal(fn func(TradingSignal)) {
	se.mu.Lock()
	defer se.mu.Unlock()
	se.handlers = append(se.handlers, fn)
}

// Config returns a copy of the current engine config.
func (se *SignalEngine) Config() SignalEngineConfig {
	se.mu.RLock()
	defer se.mu.RUnlock()
	return se.config
}

// UpdateFilter atomically replaces the signal filter.
func (se *SignalEngine) UpdateFilter(f SignalFilter) {
	se.mu.Lock()
	defer se.mu.Unlock()
	se.config.Filter = f
}

// ProcessMarketData evaluates a market data snapshot and returns any
// trading signals that pass all gates. Signals are also dispatched
// to registered handlers.
func (se *SignalEngine) ProcessMarketData(data MarketData) []TradingSignal {
	se.mu.Lock()
	defer se.mu.Unlock()

	var signals []TradingSignal

	// Compute time to expiration in years.
	tte := timeToExpiry(data.ExpirationDate, data.Timestamp)
	if tte <= 0 {
		return nil
	}

	// Mid-price for greeks calculation.
	mid := (data.Bid + data.Ask) / 2
	if mid <= 0 {
		return nil
	}

	// Compute greeks.
	greeks := computeGreeks(data, mid, tte)

	// Cache IV for surface analysis.
	se.ivCache[data.Symbol] = data.IV

	// Evaluate value area (VA) edge.
	vaEdge, vaConf := evaluateVAEdge(data, greeks, tte)
	if vaEdge != 0 {
		side := "buy"
		if vaEdge < 0 {
			side = "sell"
			vaEdge = -vaEdge
		}

		sig := TradingSignal{
			Symbol:     data.Symbol,
			Underlying: data.Underlying,
			SignalType: "va_edge",
			Side:       side,
			Edge:       vaEdge,
			Confidence: vaConf,
			Greeks:     greeks,
			Timestamp:  data.Timestamp,
			Metadata: map[string]float64{
				"mid":  mid,
				"iv":   data.IV,
				"spot": data.SpotPrice,
				"tte":  tte,
			},
		}

		sig.Gates = se.evaluateGates(data, greeks, sig)
		if allGatesPassed(sig.Gates) {
			signals = append(signals, sig)
		}
	}

	// Evaluate put-call parity arbitrage.
	pcpEdge, pcpConf := evaluatePCPEdge(data, tte)
	if pcpEdge > 0 {
		sig := TradingSignal{
			Symbol:     data.Symbol,
			Underlying: data.Underlying,
			SignalType: "pcp_arb",
			Side:       determinePCPSide(data),
			Edge:       pcpEdge,
			Confidence: pcpConf,
			Greeks:     greeks,
			Timestamp:  data.Timestamp,
			Metadata: map[string]float64{
				"mid":        mid,
				"pcp_spread": pcpEdge,
				"spot":       data.SpotPrice,
			},
		}

		sig.Gates = se.evaluateGates(data, greeks, sig)
		if allGatesPassed(sig.Gates) {
			signals = append(signals, sig)
		}
	}

	// Dispatch to handlers.
	for _, sig := range signals {
		for _, fn := range se.handlers {
			fn(sig)
		}
	}

	return signals
}

// evaluateGates runs all filter gates and returns results.
func (se *SignalEngine) evaluateGates(data MarketData, greeks Greeks, sig TradingSignal) []GateResult {
	f := se.config.Filter
	var gates []GateResult

	// Edge gate
	gates = append(gates, GateResult{
		Name:   "min_edge",
		Passed: sig.Edge >= f.MinEdge,
		Detail: fmt.Sprintf("edge=%.4f min=%.4f", sig.Edge, f.MinEdge),
	})

	// Confidence gate
	gates = append(gates, GateResult{
		Name:   "min_confidence",
		Passed: sig.Confidence >= f.MinConfidence,
		Detail: fmt.Sprintf("conf=%.4f min=%.4f", sig.Confidence, f.MinConfidence),
	})

	// Volume gate
	gates = append(gates, GateResult{
		Name:   "min_volume",
		Passed: data.Volume >= f.MinVolume,
		Detail: fmt.Sprintf("vol=%d min=%d", data.Volume, f.MinVolume),
	})

	// Open interest gate
	gates = append(gates, GateResult{
		Name:   "min_oi",
		Passed: data.OpenInterest >= f.MinOI,
		Detail: fmt.Sprintf("oi=%d min=%d", data.OpenInterest, f.MinOI),
	})

	// Spread gate
	spreadPct := 0.0
	if data.Ask > 0 {
		spreadPct = (data.Ask - data.Bid) / data.Ask
	}
	gates = append(gates, GateResult{
		Name:   "max_spread",
		Passed: f.MaxSpread <= 0 || spreadPct <= f.MaxSpread,
		Detail: fmt.Sprintf("spread=%.4f max=%.4f", spreadPct, f.MaxSpread),
	})

	// Delta gate
	absDelta := math.Abs(greeks.Delta)
	deltaOk := (f.MinDelta <= 0 || absDelta >= f.MinDelta) &&
		(f.MaxDelta <= 0 || absDelta <= f.MaxDelta)
	gates = append(gates, GateResult{
		Name:   "delta_range",
		Passed: deltaOk,
		Detail: fmt.Sprintf("delta=%.4f range=[%.4f,%.4f]", absDelta, f.MinDelta, f.MaxDelta),
	})

	return gates
}

// allGatesPassed returns true if every gate passed.
func allGatesPassed(gates []GateResult) bool {
	for _, g := range gates {
		if !g.Passed {
			return false
		}
	}
	return true
}

// computeGreeks calculates option greeks using Black-Scholes approximations.
func computeGreeks(data MarketData, mid, tte float64) Greeks {
	S := data.SpotPrice
	K := data.StrikePrice
	r := data.RiskFreeRate
	q := data.DividendYield
	sigma := data.IV

	if sigma <= 0 || S <= 0 || K <= 0 || tte <= 0 {
		return Greeks{}
	}

	sqrtT := math.Sqrt(tte)
	d1 := (math.Log(S/K) + (r-q+0.5*sigma*sigma)*tte) / (sigma * sqrtT)
	d2 := d1 - sigma*sqrtT

	nd1 := normCDF(d1)
	npd1 := normPDF(d1)
	nd2 := normCDF(d2)

	expQT := math.Exp(-q * tte)
	expRT := math.Exp(-r * tte)

	var delta, theta, rho float64

	if data.OptionType == "call" {
		delta = expQT * nd1
		theta = (-S*expQT*npd1*sigma)/(2*sqrtT) -
			r*K*expRT*nd2 +
			q*S*expQT*nd1
		rho = K * tte * expRT * nd2 / 100
	} else {
		delta = -expQT * (1 - nd1)
		nd2neg := normCDF(-d2)
		theta = (-S*expQT*npd1*sigma)/(2*sqrtT) +
			r*K*expRT*nd2neg -
			q*S*expQT*(1-nd1)
		rho = -K * tte * expRT * nd2neg / 100
	}

	gamma := expQT * npd1 / (S * sigma * sqrtT)
	vega := S * expQT * npd1 * sqrtT / 100

	return Greeks{
		Delta: delta,
		Gamma: gamma,
		Theta: theta / 365, // daily theta
		Vega:  vega,
		Rho:   rho,
	}
}

// evaluateVAEdge computes the value-area edge: difference between
// theoretical BS price and mid-market price, normalized by mid.
func evaluateVAEdge(data MarketData, greeks Greeks, tte float64) (edge, confidence float64) {
	S := data.SpotPrice
	K := data.StrikePrice
	r := data.RiskFreeRate
	q := data.DividendYield
	sigma := data.IV

	if sigma <= 0 || S <= 0 || K <= 0 || tte <= 0 {
		return 0, 0
	}

	mid := (data.Bid + data.Ask) / 2
	if mid <= 0 {
		return 0, 0
	}

	// Black-Scholes theoretical price.
	sqrtT := math.Sqrt(tte)
	d1 := (math.Log(S/K) + (r-q+0.5*sigma*sigma)*tte) / (sigma * sqrtT)
	d2 := d1 - sigma*sqrtT

	var bsPrice float64
	if data.OptionType == "call" {
		bsPrice = S*math.Exp(-q*tte)*normCDF(d1) - K*math.Exp(-r*tte)*normCDF(d2)
	} else {
		bsPrice = K*math.Exp(-r*tte)*normCDF(-d2) - S*math.Exp(-q*tte)*normCDF(-d1)
	}

	if bsPrice <= 0 {
		return 0, 0
	}

	// Edge: positive means option is cheap (buy), negative means expensive (sell).
	edge = bsPrice - mid

	// Confidence based on spread tightness and volume.
	spreadRatio := 1.0
	if data.Ask > 0 {
		spreadRatio = 1.0 - (data.Ask-data.Bid)/data.Ask
	}
	volFactor := math.Min(float64(data.Volume)/100, 1.0)
	oiFactor := math.Min(float64(data.OpenInterest)/500, 1.0)

	confidence = 0.4*spreadRatio + 0.3*volFactor + 0.3*oiFactor
	confidence = math.Max(0, math.Min(1, confidence))

	return edge, confidence
}

// evaluatePCPEdge checks put-call parity: C - P = S*e^(-qT) - K*e^(-rT).
// Returns the absolute deviation and confidence.
func evaluatePCPEdge(data MarketData, tte float64) (edge, confidence float64) {
	// Put-call parity only applies to European-style. We use it as a
	// heuristic for American options, which gives approximate edges.
	if data.OptionType != "call" && data.OptionType != "put" {
		return 0, 0
	}

	S := data.SpotPrice
	K := data.StrikePrice
	r := data.RiskFreeRate
	q := data.DividendYield

	if S <= 0 || K <= 0 || tte <= 0 {
		return 0, 0
	}

	mid := (data.Bid + data.Ask) / 2
	if mid <= 0 {
		return 0, 0
	}

	// The parity relationship: C - P = S*e^(-qT) - K*e^(-rT)
	// We can check if the option's price implies an edge vs parity.
	parityRHS := S*math.Exp(-q*tte) - K*math.Exp(-r*tte)

	// For calls, implied P = C - parityRHS; for puts, implied C = P + parityRHS.
	// Edge exists when actual mid deviates from parity-implied value.
	var deviation float64
	if data.OptionType == "call" {
		// If we had the put price, we could compute parity. Without the
		// counterpart, we measure whether the call is mispriced vs BS.
		deviation = math.Abs(mid - (parityRHS + math.Max(K*math.Exp(-r*tte)-S*math.Exp(-q*tte), 0)))
	} else {
		deviation = math.Abs(mid - math.Max(K*math.Exp(-r*tte)-S*math.Exp(-q*tte), 0))
	}

	if deviation < 0.01 {
		return 0, 0
	}

	// Confidence reduces with higher deviation (likely model error if too large).
	confidence = math.Max(0, 1.0-deviation/mid)
	confidence = math.Min(confidence, 0.8) // cap at 80% for single-leg PCP

	return deviation, confidence
}

// determinePCPSide decides whether to buy or sell based on PCP relationship.
func determinePCPSide(data MarketData) string {
	S := data.SpotPrice
	K := data.StrikePrice
	mid := (data.Bid + data.Ask) / 2
	if mid <= 0 {
		return "buy"
	}

	// Intrinsic value check.
	var intrinsic float64
	if data.OptionType == "call" {
		intrinsic = math.Max(S-K, 0)
	} else {
		intrinsic = math.Max(K-S, 0)
	}

	if mid < intrinsic {
		return "buy" // option is cheap
	}
	return "sell"
}

// timeToExpiry parses expiration_date and computes years to expiry.
func timeToExpiry(expirationDate string, now time.Time) float64 {
	exp, err := time.Parse("2006-01-02", expirationDate)
	if err != nil {
		return 0
	}
	diff := exp.Sub(now)
	if diff <= 0 {
		return 0
	}
	return diff.Hours() / (365.25 * 24)
}

// normCDF computes the cumulative distribution function for the standard normal.
func normCDF(x float64) float64 {
	return 0.5 * math.Erfc(-x/math.Sqrt2)
}

// normPDF computes the probability density function for the standard normal.
func normPDF(x float64) float64 {
	return math.Exp(-0.5*x*x) / math.Sqrt(2*math.Pi)
}
