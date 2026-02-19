package causal

import (
	"math"
	"sort"
	"sync"
	"time"
)

// ---------- Propagation Types ----------

// CorrelationRegime classifies the current market correlation state.
type CorrelationRegime string

const (
	RegimeNormal     CorrelationRegime = "normal"
	RegimeTransition CorrelationRegime = "transition"
	RegimeCrisis     CorrelationRegime = "crisis"
)

// Position represents a portfolio holding.
type Position struct {
	Symbol     string  `json:"symbol"`
	Quantity   float64 `json:"quantity"`
	MarketVal  float64 `json:"market_value"`
	AssetClass string  `json:"asset_class"`
}

// MatchedPattern represents a historical pattern match from the cascade detector.
type MatchedPattern struct {
	SignatureName string  `json:"signature_name"`
	Similarity    float64 `json:"similarity"`
	LeadTimeS     float64 `json:"lead_time_s"`
}

// PropagationStatus is the real-time output of the propagation monitor.
type PropagationStatus struct {
	Regime             CorrelationRegime `json:"regime"`
	CorrelationLevel   float64           `json:"correlation_level"`    // avg pairwise correlation
	CascadeRiskScore   float64           `json:"cascade_risk_score"`   // 0..100
	MatchedPatterns    []MatchedPattern  `json:"matched_patterns"`
	PortfolioExposure  float64           `json:"portfolio_exposure"`   // 0..1 fraction at risk
	SpikeDetected      bool              `json:"spike_detected"`
	SpikeInstruments   int               `json:"spike_instruments"`
	HighCorrPairs      []CorrPair        `json:"high_corr_pairs"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

// CorrPair is a pair of instruments with their current correlation.
type CorrPair struct {
	SymbolA     string  `json:"symbol_a"`
	SymbolB     string  `json:"symbol_b"`
	Correlation float64 `json:"correlation"`
}

// PropagationConfig controls the monitor behavior.
type PropagationConfig struct {
	// WindowSize is the number of returns used for correlation estimation.
	WindowSize int
	// SpikeThreshold is the correlation level that constitutes a "spike".
	SpikeThreshold float64
	// SpikeMinInstruments is the minimum instruments above SpikeThreshold for alert.
	SpikeMinInstruments int
	// CrisisThreshold is the average correlation that signals crisis regime.
	CrisisThreshold float64
	// TransitionThreshold is the average correlation for transition regime.
	TransitionThreshold float64
	// CascadeConfig is passed to the embedded cascade detector.
	CascadeConfig CascadeConfig
}

// DefaultPropagationConfig returns sensible defaults.
func DefaultPropagationConfig() PropagationConfig {
	return PropagationConfig{
		WindowSize:          30,
		SpikeThreshold:      0.8,
		SpikeMinInstruments: 5,
		CrisisThreshold:     0.7,
		TransitionThreshold: 0.5,
		CascadeConfig:       DefaultCascadeConfig(),
	}
}

// PropagationMonitor continuously tracks cross-instrument correlation and
// alerts when cascade risk increases.
type PropagationMonitor struct {
	config     PropagationConfig
	cascade    *CascadeDetector
	mu         sync.RWMutex
	// Rolling price buffers per instrument.
	priceBuffers map[string]*ringBuffer
	// Current positions.
	positions []Position
	// Latest status.
	lastStatus *PropagationStatus
}

// NewPropagationMonitor creates a monitor with the given config and cascade signatures.
func NewPropagationMonitor(cfg PropagationConfig, signatures []CascadeSignature) *PropagationMonitor {
	return &PropagationMonitor{
		config:       cfg,
		cascade:      NewCascadeDetector(cfg.CascadeConfig, signatures),
		priceBuffers: make(map[string]*ringBuffer),
	}
}

// ---------- Ring Buffer for Rolling Window ----------

type ringBuffer struct {
	data       []PriceUpdate
	size       int
	head       int
	count      int
	assetClass string
}

func newRingBuffer(size int) *ringBuffer {
	return &ringBuffer{
		data: make([]PriceUpdate, size),
		size: size,
	}
}

func (rb *ringBuffer) push(u PriceUpdate) {
	rb.data[rb.head] = u
	rb.head = (rb.head + 1) % rb.size
	if rb.count < rb.size {
		rb.count++
	}
	rb.assetClass = u.AssetClass
}

func (rb *ringBuffer) slice() []PriceUpdate {
	if rb.count == 0 {
		return nil
	}
	result := make([]PriceUpdate, rb.count)
	if rb.count < rb.size {
		copy(result, rb.data[:rb.count])
	} else {
		// Ordered from oldest to newest.
		start := rb.head
		for i := 0; i < rb.size; i++ {
			result[i] = rb.data[(start+i)%rb.size]
		}
	}
	return result
}

// ---------- Public API ----------

// SetPositions updates the current portfolio positions.
func (pm *PropagationMonitor) SetPositions(positions []Position) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.positions = positions
}

// IngestUpdate processes a single price update and returns the current status.
// This is designed to be called in real-time as prices stream in.
func (pm *PropagationMonitor) IngestUpdate(update PriceUpdate) *PropagationStatus {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Add to rolling buffer.
	buf, ok := pm.priceBuffers[update.Symbol]
	if !ok {
		buf = newRingBuffer(pm.config.WindowSize + 1) // +1 for return computation
		pm.priceBuffers[update.Symbol] = buf
	}
	buf.push(update)

	// Recompute status.
	pm.lastStatus = pm.computeStatus()
	return pm.lastStatus
}

// IngestBatch processes multiple price updates at once.
func (pm *PropagationMonitor) IngestBatch(updates []PriceUpdate) *PropagationStatus {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	for _, u := range updates {
		buf, ok := pm.priceBuffers[u.Symbol]
		if !ok {
			buf = newRingBuffer(pm.config.WindowSize + 1)
			pm.priceBuffers[u.Symbol] = buf
		}
		buf.push(u)
	}

	pm.lastStatus = pm.computeStatus()
	return pm.lastStatus
}

// Status returns the current propagation status without ingesting new data.
func (pm *PropagationMonitor) Status() *PropagationStatus {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if pm.lastStatus == nil {
		return &PropagationStatus{
			Regime:    RegimeNormal,
			UpdatedAt: time.Now(),
		}
	}
	return pm.lastStatus
}

// ---------- Internal ----------

// computeStatus recalculates the full propagation status.
func (pm *PropagationMonitor) computeStatus() *PropagationStatus {
	status := &PropagationStatus{
		UpdatedAt: time.Now(),
	}

	// Collect all symbols with sufficient data.
	symbols := pm.symbolsWithData()
	if len(symbols) < 2 {
		status.Regime = RegimeNormal
		return status
	}

	// Compute return series for each instrument.
	returnSeries := make(map[string][]float64)
	for _, sym := range symbols {
		buf := pm.priceBuffers[sym]
		prices := buf.slice()
		rets := computeReturns(prices)
		if len(rets) >= pm.config.WindowSize/2 {
			returnSeries[sym] = rets
		}
	}

	// Filter to only symbols with returns.
	activeSymbols := make([]string, 0, len(returnSeries))
	for sym := range returnSeries {
		activeSymbols = append(activeSymbols, sym)
	}
	sort.Strings(activeSymbols)

	if len(activeSymbols) < 2 {
		status.Regime = RegimeNormal
		return status
	}

	// Compute pairwise correlations.
	corrMatrix, highCorrPairs := pm.computeCorrelationMatrix(activeSymbols, returnSeries)

	// Average correlation level.
	avgCorr := pm.averageCorrelation(corrMatrix, len(activeSymbols))
	status.CorrelationLevel = avgCorr
	status.HighCorrPairs = highCorrPairs

	// Detect correlation spike.
	spikeInstruments := pm.countSpikeInstruments(corrMatrix, activeSymbols)
	status.SpikeInstruments = spikeInstruments
	status.SpikeDetected = spikeInstruments >= pm.config.SpikeMinInstruments

	// Determine regime.
	status.Regime = pm.classifyRegime(avgCorr, status.SpikeDetected)

	// Run cascade detection.
	var allUpdates []PriceUpdate
	for _, sym := range activeSymbols {
		buf := pm.priceBuffers[sym]
		allUpdates = append(allUpdates, buf.slice()...)
	}
	cascadeAlerts := pm.cascade.Detect(allUpdates)

	for _, alert := range cascadeAlerts {
		status.MatchedPatterns = append(status.MatchedPatterns, MatchedPattern{
			SignatureName: alert.MatchedSignature,
			Similarity:    alert.SimilarityToHistoric,
			LeadTimeS:     alert.LeadTimeS,
		})
	}

	// Cascade risk score.
	status.CascadeRiskScore = pm.computeCascadeRisk(avgCorr, spikeInstruments, len(cascadeAlerts), len(activeSymbols))

	// Portfolio exposure.
	status.PortfolioExposure = pm.computePortfolioExposure(corrMatrix, activeSymbols)

	return status
}

// symbolsWithData returns symbols with at least 3 data points.
func (pm *PropagationMonitor) symbolsWithData() []string {
	var symbols []string
	for sym, buf := range pm.priceBuffers {
		if buf.count >= 3 {
			symbols = append(symbols, sym)
		}
	}
	sort.Strings(symbols)
	return symbols
}

// computeCorrelationMatrix builds an NxN correlation matrix and returns high pairs.
func (pm *PropagationMonitor) computeCorrelationMatrix(
	symbols []string,
	returnSeries map[string][]float64,
) ([][]float64, []CorrPair) {
	n := len(symbols)
	matrix := make([][]float64, n)
	for i := range matrix {
		matrix[i] = make([]float64, n)
		matrix[i][i] = 1.0 // self-correlation
	}

	var highPairs []CorrPair

	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			retsA := returnSeries[symbols[i]]
			retsB := returnSeries[symbols[j]]

			// Align lengths.
			minLen := len(retsA)
			if len(retsB) < minLen {
				minLen = len(retsB)
			}

			corr := crossCorrelation(retsA[:minLen], retsB[:minLen], 0, minLen)
			matrix[i][j] = corr
			matrix[j][i] = corr

			if math.Abs(corr) >= pm.config.SpikeThreshold {
				highPairs = append(highPairs, CorrPair{
					SymbolA:     symbols[i],
					SymbolB:     symbols[j],
					Correlation: corr,
				})
			}
		}
	}

	// Sort high pairs by absolute correlation descending.
	sort.Slice(highPairs, func(i, j int) bool {
		return math.Abs(highPairs[i].Correlation) > math.Abs(highPairs[j].Correlation)
	})

	return matrix, highPairs
}

// averageCorrelation computes the average absolute pairwise correlation.
func (pm *PropagationMonitor) averageCorrelation(matrix [][]float64, n int) float64 {
	if n < 2 {
		return 0
	}
	sum := 0.0
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			sum += math.Abs(matrix[i][j])
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// countSpikeInstruments counts how many instruments have at least one correlation
// above the spike threshold.
func (pm *PropagationMonitor) countSpikeInstruments(matrix [][]float64, symbols []string) int {
	n := len(symbols)
	spiked := make(map[int]bool)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if math.Abs(matrix[i][j]) >= pm.config.SpikeThreshold {
				spiked[i] = true
				spiked[j] = true
			}
		}
	}
	return len(spiked)
}

// classifyRegime determines the current correlation regime.
func (pm *PropagationMonitor) classifyRegime(avgCorr float64, spikeDetected bool) CorrelationRegime {
	if spikeDetected || avgCorr >= pm.config.CrisisThreshold {
		return RegimeCrisis
	}
	if avgCorr >= pm.config.TransitionThreshold {
		return RegimeTransition
	}
	return RegimeNormal
}

// computeCascadeRisk produces a 0-100 risk score.
func (pm *PropagationMonitor) computeCascadeRisk(
	avgCorr float64,
	spikeInstruments, cascadeAlerts, totalInstruments int,
) float64 {
	if totalInstruments == 0 {
		return 0
	}

	// Component 1: Average correlation contribution (0-30).
	corrScore := avgCorr * 30

	// Component 2: Spike breadth (0-30).
	spikeFraction := float64(spikeInstruments) / float64(totalInstruments)
	spikeScore := spikeFraction * 30

	// Component 3: Cascade alert count (0-20).
	alertScore := math.Min(float64(cascadeAlerts)*5, 20)

	// Component 4: Regime bonus (0-20).
	regimeBonus := 0.0
	if avgCorr >= pm.config.CrisisThreshold {
		regimeBonus = 20
	} else if avgCorr >= pm.config.TransitionThreshold {
		regimeBonus = 10
	}

	score := corrScore + spikeScore + alertScore + regimeBonus
	return math.Min(score, 100)
}

// computePortfolioExposure calculates what fraction of portfolio value
// is exposed to cascade risk, based on positions and correlation.
func (pm *PropagationMonitor) computePortfolioExposure(
	corrMatrix [][]float64,
	symbols []string,
) float64 {
	if len(pm.positions) == 0 {
		return 0
	}

	// Map symbols to matrix indices.
	symIdx := make(map[string]int, len(symbols))
	for i, s := range symbols {
		symIdx[s] = i
	}

	totalPortfolioValue := 0.0
	exposedValue := 0.0

	for _, pos := range pm.positions {
		totalPortfolioValue += math.Abs(pos.MarketVal)

		idx, ok := symIdx[pos.Symbol]
		if !ok {
			continue
		}

		// A position is "exposed" if it's correlated above threshold with
		// other positions in the portfolio.
		maxCorr := 0.0
		for _, other := range pm.positions {
			if other.Symbol == pos.Symbol {
				continue
			}
			otherIdx, ok := symIdx[other.Symbol]
			if !ok {
				continue
			}
			corr := math.Abs(corrMatrix[idx][otherIdx])
			if corr > maxCorr {
				maxCorr = corr
			}
		}

		if maxCorr >= pm.config.SpikeThreshold {
			exposedValue += math.Abs(pos.MarketVal)
		}
	}

	if totalPortfolioValue == 0 {
		return 0
	}
	return exposedValue / totalPortfolioValue
}
