package causal

import (
	"math"
	"sort"
	"time"
)

// ---------- Cascade Types ----------

// CascadeType classifies the kind of cross-asset cascade.
type CascadeType string

const (
	CascadeBondEquity    CascadeType = "bond_equity"
	CascadeCreditSpread  CascadeType = "credit_spread"
	CascadeFXEquity      CascadeType = "fx_equity"
	CascadeCommodity     CascadeType = "commodity"
	CascadeVolatility    CascadeType = "volatility"
	CascadeLiquidity     CascadeType = "liquidity"
	CascadeContagion     CascadeType = "contagion"
	CascadeUnknown       CascadeType = "unknown"
)

// SeverityLevel indicates cascade urgency.
type SeverityLevel string

const (
	SeverityCritical SeverityLevel = "critical"
	SeverityHigh     SeverityLevel = "high"
	SeverityMedium   SeverityLevel = "medium"
	SeverityLow      SeverityLevel = "low"
)

// PriceUpdate represents a single price observation for an instrument.
type PriceUpdate struct {
	Symbol      string  `json:"symbol"`
	Price       float64 `json:"price"`
	Volume      float64 `json:"volume"`
	TimestampNS int64   `json:"timestamp_ns"`
	AssetClass  string  `json:"asset_class"` // "equity", "bond", "fx", "commodity"
}

// CascadeSignature represents a historical cascade pattern to match against.
type CascadeSignature struct {
	Name              string             `json:"name"`
	Description       string             `json:"description"`
	TriggerClass      string             `json:"trigger_class"`
	AffectedClasses   []string           `json:"affected_classes"`
	CorrelationThresh float64            `json:"correlation_threshold"`
	LeadLagMS         int64              `json:"lead_lag_ms"`
	ReturnPattern     map[string]float64 `json:"return_pattern"` // asset_class → typical return
}

// CascadeAlert is emitted when a cascade pattern is detected.
type CascadeAlert struct {
	Type                  CascadeType   `json:"type"`
	Severity              SeverityLevel `json:"severity"`
	TriggerAsset          string        `json:"trigger_asset"`
	TriggerClass          string        `json:"trigger_class"`
	AffectedAssets        []string      `json:"affected_assets"`
	LeadTimeS             float64       `json:"lead_time_s"`
	SimilarityToHistoric  float64       `json:"similarity_to_historical"`
	MatchedSignature      string        `json:"matched_signature"`
	CrossCorrelation      float64       `json:"cross_correlation"`
	ContagionChain        []string      `json:"contagion_chain"`
	DetectedAt            time.Time     `json:"detected_at"`
}

// CascadeConfig controls the cascade detector parameters.
type CascadeConfig struct {
	// CorrelationWindowSize is the number of returns to use for correlation.
	CorrelationWindowSize int
	// CorrelationThreshold triggers an alert when cross-correlation exceeds this.
	CorrelationThreshold float64
	// LeadLagMaxMS is the maximum lead-lag to test in milliseconds.
	LeadLagMaxMS int64
	// MinReturnMagnitude filters out noise (minimum absolute return to consider).
	MinReturnMagnitude float64
	// ContagionMinAssets is the minimum number of correlated assets for contagion alert.
	ContagionMinAssets int
}

// DefaultCascadeConfig returns sensible defaults.
func DefaultCascadeConfig() CascadeConfig {
	return CascadeConfig{
		CorrelationWindowSize: 30,
		CorrelationThreshold:  0.7,
		LeadLagMaxMS:          60_000, // 60 seconds
		MinReturnMagnitude:    0.0001, // 1bp
		ContagionMinAssets:    3,
	}
}

// CascadeDetector detects cross-asset contagion chains and matches
// historical cascade signatures.
type CascadeDetector struct {
	config     CascadeConfig
	signatures []CascadeSignature
}

// NewCascadeDetector creates a detector with the given config and signatures.
func NewCascadeDetector(cfg CascadeConfig, signatures []CascadeSignature) *CascadeDetector {
	return &CascadeDetector{
		config:     cfg,
		signatures: signatures,
	}
}

// ---------- Historical Signatures ----------

// DefaultSignatures returns a set of known cascade patterns.
func DefaultSignatures() []CascadeSignature {
	return []CascadeSignature{
		{
			Name:              "2020_march_covid",
			Description:       "COVID-19 March 2020: bond yield collapse → equity sell-off → credit spread blow-out",
			TriggerClass:      "bond",
			AffectedClasses:   []string{"equity", "commodity"},
			CorrelationThresh: 0.75,
			LeadLagMS:         30_000,
			ReturnPattern:     map[string]float64{"bond": -0.05, "equity": -0.08, "commodity": -0.10},
		},
		{
			Name:              "2015_flash_crash",
			Description:       "August 2015 flash crash: FX devaluation → equity circuit breakers",
			TriggerClass:      "fx",
			AffectedClasses:   []string{"equity"},
			CorrelationThresh: 0.80,
			LeadLagMS:         10_000,
			ReturnPattern:     map[string]float64{"fx": -0.02, "equity": -0.05},
		},
		{
			Name:              "bond_equity_rotation",
			Description:       "Classic bond-equity rotation: yield spike → equity sell-off",
			TriggerClass:      "bond",
			AffectedClasses:   []string{"equity"},
			CorrelationThresh: 0.70,
			LeadLagMS:         60_000,
			ReturnPattern:     map[string]float64{"bond": 0.02, "equity": -0.03},
		},
		{
			Name:              "commodity_inflation_cascade",
			Description:       "Commodity price shock → equity sector rotation",
			TriggerClass:      "commodity",
			AffectedClasses:   []string{"equity", "bond"},
			CorrelationThresh: 0.65,
			LeadLagMS:         120_000,
			ReturnPattern:     map[string]float64{"commodity": 0.05, "equity": -0.02, "bond": -0.01},
		},
	}
}

// ---------- Detection ----------

// Detect analyzes price streams for cascade patterns and returns any alerts.
func (cd *CascadeDetector) Detect(updates []PriceUpdate) []CascadeAlert {
	if len(updates) < 2 {
		return nil
	}

	// Group updates by symbol.
	bySymbol := groupBySymbol(updates)
	if len(bySymbol) < 2 {
		return nil
	}

	// Compute returns for each symbol.
	returnSeries := make(map[string][]float64)
	symbolClass := make(map[string]string)
	for symbol, prices := range bySymbol {
		rets := computeReturns(prices)
		if len(rets) >= cd.config.CorrelationWindowSize/2 {
			returnSeries[symbol] = rets
			if len(prices) > 0 {
				symbolClass[symbol] = prices[0].AssetClass
			}
		}
	}

	if len(returnSeries) < 2 {
		return nil
	}

	var alerts []CascadeAlert

	// Step 1: Compute pairwise lead-lag correlations.
	symbols := sortedKeys(returnSeries)
	pairs := cd.findLeadLagPairs(symbols, returnSeries, bySymbol)

	// Step 2: Build contagion chains.
	chains := cd.buildContagionChains(pairs, symbols)

	// Step 3: Match against historical signatures.
	for _, chain := range chains {
		if len(chain) < 2 {
			continue
		}

		trigger := chain[0]
		affected := chain[1:]

		// Compute average cross-correlation for this chain.
		avgCorr := 0.0
		for _, p := range pairs {
			if p.from == trigger {
				avgCorr += p.correlation
			}
		}
		if len(affected) > 0 {
			avgCorr /= float64(len(affected))
		}

		// Determine cascade type from asset classes.
		cascadeType := cd.classifyCascade(symbolClass[trigger], affected, symbolClass)

		// Match against signatures.
		bestSig, similarity := cd.matchSignature(symbolClass, returnSeries, trigger, affected)

		// Determine severity.
		severity := cd.computeSeverity(avgCorr, len(affected), similarity)

		// Compute lead time.
		leadTimeS := 0.0
		for _, p := range pairs {
			if p.from == trigger && contains(affected, p.to) {
				lt := float64(p.lagMS) / 1000.0
				if lt > leadTimeS {
					leadTimeS = lt
				}
			}
		}

		alerts = append(alerts, CascadeAlert{
			Type:                  cascadeType,
			Severity:              severity,
			TriggerAsset:          trigger,
			TriggerClass:          symbolClass[trigger],
			AffectedAssets:        affected,
			LeadTimeS:             leadTimeS,
			SimilarityToHistoric:  similarity,
			MatchedSignature:      bestSig,
			CrossCorrelation:      avgCorr,
			ContagionChain:        chain,
			DetectedAt:            time.Now(),
		})
	}

	// Sort by severity.
	sort.Slice(alerts, func(i, j int) bool {
		return severityRank(alerts[i].Severity) > severityRank(alerts[j].Severity)
	})

	return alerts
}

// ---------- Internal Types ----------

type leadLagPair struct {
	from        string
	to          string
	correlation float64
	lagMS       int64
}

// ---------- Internal Methods ----------

// groupBySymbol organizes updates by symbol, sorted by time.
func groupBySymbol(updates []PriceUpdate) map[string][]PriceUpdate {
	m := make(map[string][]PriceUpdate)
	for _, u := range updates {
		m[u.Symbol] = append(m[u.Symbol], u)
	}
	// Sort each symbol's updates by timestamp.
	for _, v := range m {
		sort.Slice(v, func(i, j int) bool {
			return v[i].TimestampNS < v[j].TimestampNS
		})
	}
	return m
}

// computeReturns computes log returns from a sorted price series.
func computeReturns(prices []PriceUpdate) []float64 {
	if len(prices) < 2 {
		return nil
	}
	rets := make([]float64, len(prices)-1)
	for i := 1; i < len(prices); i++ {
		if prices[i-1].Price > 0 && prices[i].Price > 0 {
			rets[i-1] = math.Log(prices[i].Price / prices[i-1].Price)
		}
	}
	return rets
}

// findLeadLagPairs computes pairwise lead-lag correlations.
func (cd *CascadeDetector) findLeadLagPairs(
	symbols []string,
	returnSeries map[string][]float64,
	bySymbol map[string][]PriceUpdate,
) []leadLagPair {
	var pairs []leadLagPair

	for i := 0; i < len(symbols); i++ {
		for j := 0; j < len(symbols); j++ {
			if i == j {
				continue
			}

			symA := symbols[i]
			symB := symbols[j]
			retsA := returnSeries[symA]
			retsB := returnSeries[symB]

			// Compute cross-correlation at various lags.
			bestCorr := 0.0
			bestLag := int64(0)

			// Align series to same length.
			n := len(retsA)
			if len(retsB) < n {
				n = len(retsB)
			}
			if n < 3 {
				continue
			}

			maxLagSteps := n / 3
			if maxLagSteps > cd.config.CorrelationWindowSize {
				maxLagSteps = cd.config.CorrelationWindowSize
			}

			for lag := 0; lag <= maxLagSteps; lag++ {
				corr := crossCorrelation(retsA, retsB, lag, n)
				absCorr := math.Abs(corr)
				if absCorr > math.Abs(bestCorr) {
					bestCorr = corr
					// Estimate lag in ms from timestamps.
					if lag > 0 && len(bySymbol[symA]) > lag {
						updatesA := bySymbol[symA]
						avgIntervalNS := (updatesA[len(updatesA)-1].TimestampNS - updatesA[0].TimestampNS) / int64(len(updatesA)-1)
						bestLag = (avgIntervalNS * int64(lag)) / 1_000_000
					}
				}
			}

			if math.Abs(bestCorr) >= cd.config.CorrelationThreshold {
				pairs = append(pairs, leadLagPair{
					from:        symA,
					to:          symB,
					correlation: bestCorr,
					lagMS:       bestLag,
				})
			}
		}
	}

	return pairs
}

// crossCorrelation computes Pearson correlation between x[t] and y[t+lag].
func crossCorrelation(x, y []float64, lag, maxN int) float64 {
	n := maxN - lag
	if n <= 2 {
		return 0
	}

	sumX, sumY, sumXY, sumX2, sumY2 := 0.0, 0.0, 0.0, 0.0, 0.0
	for t := 0; t < n; t++ {
		if t >= len(x) || t+lag >= len(y) {
			break
		}
		xv := x[t]
		yv := y[t+lag]
		sumX += xv
		sumY += yv
		sumXY += xv * yv
		sumX2 += xv * xv
		sumY2 += yv * yv
	}

	nf := float64(n)
	num := nf*sumXY - sumX*sumY
	den := math.Sqrt((nf*sumX2 - sumX*sumX) * (nf*sumY2 - sumY*sumY))
	if den < 1e-15 {
		return 0
	}
	return num / den
}

// buildContagionChains finds connected components of correlated assets.
// Uses a greedy approach: start from the strongest lead-lag pair and extend.
func (cd *CascadeDetector) buildContagionChains(pairs []leadLagPair, symbols []string) [][]string {
	if len(pairs) == 0 {
		return nil
	}

	// Sort pairs by absolute correlation descending.
	sort.Slice(pairs, func(i, j int) bool {
		return math.Abs(pairs[i].correlation) > math.Abs(pairs[j].correlation)
	})

	used := make(map[string]bool)
	var chains [][]string

	for _, p := range pairs {
		if used[p.from] && used[p.to] {
			continue
		}

		chain := []string{p.from}
		used[p.from] = true

		// Extend chain: find all symbols correlated with the trigger.
		for _, q := range pairs {
			if q.from == p.from && !used[q.to] {
				chain = append(chain, q.to)
				used[q.to] = true
			}
		}

		if len(chain) >= 2 {
			chains = append(chains, chain)
		}
	}

	return chains
}

// classifyCascade determines the CascadeType from asset classes.
func (cd *CascadeDetector) classifyCascade(triggerClass string, affected []string, classes map[string]string) CascadeType {
	affectedClasses := make(map[string]bool)
	for _, a := range affected {
		affectedClasses[classes[a]] = true
	}

	switch triggerClass {
	case "bond":
		if affectedClasses["equity"] {
			return CascadeBondEquity
		}
		return CascadeCreditSpread
	case "fx":
		if affectedClasses["equity"] {
			return CascadeFXEquity
		}
	case "commodity":
		return CascadeCommodity
	}

	if len(affected) >= cd.config.ContagionMinAssets {
		return CascadeContagion
	}

	return CascadeUnknown
}

// matchSignature finds the best-matching historical signature.
func (cd *CascadeDetector) matchSignature(
	symbolClass map[string]string,
	returnSeries map[string][]float64,
	trigger string,
	affected []string,
) (sigName string, similarity float64) {
	triggerClass := symbolClass[trigger]

	// Compute average recent returns by asset class.
	classReturns := make(map[string]float64)
	classCounts := make(map[string]int)

	allSymbols := append([]string{trigger}, affected...)
	for _, sym := range allSymbols {
		cls := symbolClass[sym]
		rets := returnSeries[sym]
		if len(rets) == 0 {
			continue
		}
		// Use average of last few returns.
		n := len(rets)
		window := 5
		if n < window {
			window = n
		}
		sum := 0.0
		for i := n - window; i < n; i++ {
			sum += rets[i]
		}
		avgRet := sum / float64(window)
		classReturns[cls] += avgRet
		classCounts[cls]++
	}
	for cls := range classReturns {
		if classCounts[cls] > 0 {
			classReturns[cls] /= float64(classCounts[cls])
		}
	}

	bestSim := 0.0
	bestName := ""

	for _, sig := range cd.signatures {
		if sig.TriggerClass != triggerClass {
			continue
		}

		// Check affected class overlap.
		affectedClassSet := make(map[string]bool)
		for _, a := range affected {
			affectedClassSet[symbolClass[a]] = true
		}
		classOverlap := 0
		for _, ac := range sig.AffectedClasses {
			if affectedClassSet[ac] {
				classOverlap++
			}
		}
		if classOverlap == 0 {
			continue
		}

		// Compute similarity: cosine similarity of return patterns.
		sim := cosineSimilarity(sig.ReturnPattern, classReturns)

		// Boost by class overlap ratio.
		overlapRatio := float64(classOverlap) / float64(len(sig.AffectedClasses))
		sim = sim*0.7 + overlapRatio*0.3

		if sim > bestSim {
			bestSim = sim
			bestName = sig.Name
		}
	}

	return bestName, bestSim
}

// cosineSimilarity computes cosine similarity between two maps.
func cosineSimilarity(a, b map[string]float64) float64 {
	dot := 0.0
	normA := 0.0
	normB := 0.0

	// Union of keys.
	keys := make(map[string]bool)
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}

	for k := range keys {
		va := a[k]
		vb := b[k]
		dot += va * vb
		normA += va * va
		normB += vb * vb
	}

	if normA < 1e-15 || normB < 1e-15 {
		return 0
	}

	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// computeSeverity determines alert severity from correlation, breadth, and signature match.
func (cd *CascadeDetector) computeSeverity(correlation float64, affectedCount int, similarity float64) SeverityLevel {
	score := math.Abs(correlation)*40 + float64(affectedCount)*10 + similarity*30

	if score >= 80 {
		return SeverityCritical
	}
	if score >= 60 {
		return SeverityHigh
	}
	if score >= 40 {
		return SeverityMedium
	}
	return SeverityLow
}

// ---------- Utility ----------

func sortedKeys(m map[string][]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

func severityRank(s SeverityLevel) int {
	switch s {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	}
	return 0
}
