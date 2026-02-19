package causal

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"sync/atomic"
	"time"
)

// ---------- Core Types ----------

// Event represents a single event from a heterogeneous event stream.
type Event struct {
	TimestampNS int64          `json:"timestamp_ns"`
	Source      string         `json:"source"`
	EventType   string         `json:"event_type"`
	ID          string         `json:"id"`
	Payload     map[string]any `json:"payload,omitempty"`
}

// DAGNode wraps an Event with in/out degree counters for the causal graph.
type DAGNode struct {
	Event     Event
	InDegree  int
	OutDegree int
}

// EdgeType identifies the kind of causal relationship.
type EdgeType string

const (
	EdgeTemporal EdgeType = "temporal"
	EdgeGranger  EdgeType = "granger"
	EdgeDomain   EdgeType = "domain"
)

// DAGEdge represents a directed causal link between two events.
type DAGEdge struct {
	FromID     string   `json:"from_id"`
	ToID       string   `json:"to_id"`
	Type       EdgeType `json:"type"`
	Confidence float64  `json:"confidence"`
	LagUS      int64    `json:"lag_us"` // microseconds
}

// CausalDAG is the constructed directed acyclic graph of causal relationships.
type CausalDAG struct {
	Nodes          map[string]*DAGNode `json:"nodes"`
	Edges          []DAGEdge           `json:"edges"`
	RootCandidates []string            `json:"root_candidates"`
}

// Config controls the DAG construction parameters.
type Config struct {
	// MaxLagUS is the maximum lag in microseconds for temporal causality.
	MaxLagUS int64
	// MinConfidence is the minimum confidence threshold for edges.
	MinConfidence float64
	// ClockSkewUS is the maximum expected clock skew in microseconds.
	ClockSkewUS int64
	// GrangerMaxLag is the maximum lag steps for Granger causality test.
	GrangerMaxLag int
	// GrangerPThreshold is the p-value threshold for Granger significance.
	GrangerPThreshold float64
}

// DefaultConfig returns sensible defaults for DAG construction.
func DefaultConfig() Config {
	return Config{
		MaxLagUS:          10_000, // 10ms
		MinConfidence:     0.5,
		ClockSkewUS:       100, // 100μs
		GrangerMaxLag:     5,
		GrangerPThreshold: 0.05,
	}
}

// DAGConstructor builds a CausalDAG from event streams.
type DAGConstructor struct {
	config Config
}

// NewDAGConstructor creates a DAGConstructor with the given configuration.
func NewDAGConstructor(cfg Config) *DAGConstructor {
	return &DAGConstructor{config: cfg}
}

// ---------- Domain Rules ----------

// domainRule defines a priority causal pattern between event types.
type domainRule struct {
	from       string
	to         string
	confidence float64
}

// domainRules are the known causal patterns from the investigation pipeline.
var domainRules = []domainRule{
	{"order_submit", "order_ack", 0.95},
	{"order_ack", "order_fill", 0.95},
	{"order_submit", "order_fill", 0.85},
	{"price_update", "signal", 0.90},
	{"signal", "order_submit", 0.85},
	{"price_update", "order_submit", 0.75},
	{"market_halt", "order_reject", 0.95},
}

// domainRuleIndex maps (from_type, to_type) → confidence for O(1) lookup.
var domainRuleIndex map[[2]string]float64

func init() {
	domainRuleIndex = make(map[[2]string]float64, len(domainRules))
	for _, r := range domainRules {
		domainRuleIndex[[2]string{r.from, r.to}] = r.confidence
	}
}

// ---------- Construction Pipeline ----------

// Construct builds a CausalDAG from a slice of events.
func (dc *DAGConstructor) Construct(events []Event) *CausalDAG {
	if len(events) == 0 {
		return &CausalDAG{
			Nodes:          make(map[string]*DAGNode),
			RootCandidates: nil,
		}
	}

	// Assign IDs to events that lack them.
	events = dc.assignIDs(events)

	// Step 1: Sort events by timestamp.
	sorted := dc.sortEvents(events)

	// Step 2: Clock skew correction.
	sorted = dc.correctClockSkew(sorted)

	// Step 3: Build nodes.
	dag := &CausalDAG{
		Nodes: make(map[string]*DAGNode, len(sorted)),
	}
	for i := range sorted {
		dag.Nodes[sorted[i].ID] = &DAGNode{Event: sorted[i]}
	}

	// Step 4: Temporal and domain causality edges.
	dc.addTemporalAndDomainEdges(dag, sorted)

	// Step 5: Granger causality edges (time-series based).
	dc.addGrangerEdges(dag, sorted)

	// Step 6: Prune edges below confidence threshold.
	dc.pruneEdges(dag)

	// Step 7: Verify acyclicity (remove back edges).
	dc.ensureAcyclic(dag)

	// Step 8: Recompute degrees and find roots.
	dc.recomputeDegrees(dag)
	dag.RootCandidates = dc.findRoots(dag)

	return dag
}

// assignIDs generates deterministic IDs for events that have empty IDs.
func (dc *DAGConstructor) assignIDs(events []Event) []Event {
	out := make([]Event, len(events))
	copy(out, events)
	for i := range out {
		if out[i].ID == "" {
			out[i].ID = generateEventID(out[i])
		}
	}
	return out
}

var idSeq atomic.Int64

// generateEventID creates a deterministic ID from event fields.
func generateEventID(e Event) string {
	seq := idSeq.Add(1)
	h := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s:%d", e.TimestampNS, e.Source, e.EventType, seq)))
	return fmt.Sprintf("evt_%x", h[:8])
}

// sortEvents returns a copy of events sorted by TimestampNS (stable).
func (dc *DAGConstructor) sortEvents(events []Event) []Event {
	sorted := make([]Event, len(events))
	copy(sorted, events)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].TimestampNS < sorted[j].TimestampNS
	})
	return sorted
}

// ---------- Clock Skew Correction ----------

// correctClockSkew adjusts timestamps by computing per-source offsets
// from known-paired events (domain rules). Uses median offset per source
// pair to be robust against outliers.
func (dc *DAGConstructor) correctClockSkew(events []Event) []Event {
	if dc.config.ClockSkewUS == 0 {
		return events
	}

	// Build per-source offset observations.
	// For each domain-rule pair (A→B), if A.Source != B.Source, the
	// expected relationship is A.Timestamp < B.Timestamp. The offset
	// for B.Source relative to A.Source is observed as:
	//   offset_B_relative_to_A = (B.ts - A.ts) - expected_lag
	// We use 0 as expected_lag and just compute pairwise offsets.
	type sourcePair struct{ from, to string }
	offsets := make(map[sourcePair][]int64)

	// Index events by type for efficient lookup.
	byType := make(map[string][]int)
	for i, e := range events {
		byType[e.EventType] = append(byType[e.EventType], i)
	}

	for _, rule := range domainRules {
		fromIdxs := byType[rule.from]
		toIdxs := byType[rule.to]
		if len(fromIdxs) == 0 || len(toIdxs) == 0 {
			continue
		}

		// For each "from" event, find the closest "to" event that follows.
		for _, fi := range fromIdxs {
			fromEvt := events[fi]
			for _, ti := range toIdxs {
				toEvt := events[ti]
				if toEvt.TimestampNS <= fromEvt.TimestampNS {
					continue
				}
				lagNS := toEvt.TimestampNS - fromEvt.TimestampNS
				lagUS := lagNS / 1000
				if lagUS > dc.config.MaxLagUS {
					continue
				}
				if fromEvt.Source == toEvt.Source {
					continue // Same source, no skew to measure.
				}
				pair := sourcePair{from: fromEvt.Source, to: toEvt.Source}
				offsets[pair] = append(offsets[pair], lagNS)
				break // Only closest match.
			}
		}
	}

	if len(offsets) == 0 {
		return events
	}

	// Compute per-source correction relative to a reference source.
	// Choose the source with the most events as reference.
	sourceCount := make(map[string]int)
	for _, e := range events {
		sourceCount[e.Source]++
	}
	refSource := ""
	maxCount := 0
	for s, c := range sourceCount {
		if c > maxCount {
			maxCount = c
			refSource = s
		}
	}

	// Build correction map: source → offset_ns to subtract from timestamps.
	corrections := make(map[string]int64)
	corrections[refSource] = 0

	// Minimum number of observations required to infer clock skew.
	const minObservations = 2
	// Only apply corrections that are at least 10% of ClockSkewUS to
	// avoid micro-corrections that reorder closely spaced events.
	minCorrUS := dc.config.ClockSkewUS / 10
	if minCorrUS < 1 {
		minCorrUS = 1
	}

	for pair, obs := range offsets {
		if len(obs) < minObservations {
			continue
		}
		med := medianInt64(obs)
		// If from is reference, to needs correction: its timestamps are
		// shifted by the median observed lag minus the "true" lag.
		// We approximate: if median lag is suspiciously large or negative,
		// the correction brings the to-source closer.
		if pair.from == refSource {
			// to-source is ahead by (med - typical_lag). We correct the
			// to-source by half the median to split the difference.
			corr := med / 2
			corrUS := abs64(corr) / 1000
			if corrUS >= minCorrUS && corrUS <= dc.config.ClockSkewUS {
				corrections[pair.to] = corr
			}
		} else if pair.to == refSource {
			corr := -med / 2
			corrUS := abs64(corr) / 1000
			if corrUS >= minCorrUS && corrUS <= dc.config.ClockSkewUS {
				corrections[pair.from] = corr
			}
		}
	}

	// Apply corrections.
	corrected := make([]Event, len(events))
	copy(corrected, events)
	for i := range corrected {
		if corr, ok := corrections[corrected[i].Source]; ok && corr != 0 {
			corrected[i].TimestampNS -= corr
		}
	}

	// Re-sort after correction.
	sort.SliceStable(corrected, func(i, j int) bool {
		return corrected[i].TimestampNS < corrected[j].TimestampNS
	})

	return corrected
}

// medianInt64 computes the median of a sorted-in-place int64 slice.
func medianInt64(vals []int64) int64 {
	sorted := make([]int64, len(vals))
	copy(sorted, vals)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	if n%2 == 0 {
		return (sorted[n/2-1] + sorted[n/2]) / 2
	}
	return sorted[n/2]
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---------- Temporal & Domain Edge Construction ----------

// addTemporalAndDomainEdges adds edges based on temporal proximity and domain rules.
func (dc *DAGConstructor) addTemporalAndDomainEdges(dag *CausalDAG, sorted []Event) {
	maxLagNS := dc.config.MaxLagUS * 1000

	// Track which (from, to) pairs already have domain edges to avoid duplicates.
	domainEdgeSet := make(map[[2]string]bool)

	for i := 0; i < len(sorted); i++ {
		a := sorted[i]

		for j := i + 1; j < len(sorted); j++ {
			b := sorted[j]
			lagNS := b.TimestampNS - a.TimestampNS

			// Beyond max lag window: no more candidates for event a.
			if lagNS > maxLagNS {
				break
			}

			lagUS := lagNS / 1000

			// Check domain rule first (highest priority).
			key := [2]string{a.EventType, b.EventType}
			if conf, ok := domainRuleIndex[key]; ok && !domainEdgeSet[[2]string{a.ID, b.ID}] {
				dag.Edges = append(dag.Edges, DAGEdge{
					FromID:     a.ID,
					ToID:       b.ID,
					Type:       EdgeDomain,
					Confidence: conf,
					LagUS:      lagUS,
				})
				domainEdgeSet[[2]string{a.ID, b.ID}] = true
				continue
			}

			// Temporal edge: same source, sequential.
			if a.Source == b.Source {
				// Confidence decays with lag.
				conf := 1.0 - float64(lagUS)/float64(dc.config.MaxLagUS)
				if conf < dc.config.MinConfidence {
					continue
				}
				dag.Edges = append(dag.Edges, DAGEdge{
					FromID:     a.ID,
					ToID:       b.ID,
					Type:       EdgeTemporal,
					Confidence: conf,
					LagUS:      lagUS,
				})
			}
		}
	}
}

// ---------- Granger Causality ----------

// GrangerResult holds the output of a simplified Granger causality test.
type GrangerResult struct {
	SourceA   string
	SourceB   string
	BestLag   int
	FStatistic float64
	PValue    float64
	Significant bool
}

// addGrangerEdges computes simplified Granger causality between time series
// grouped by (Source, EventType) and adds edges for significant relationships.
func (dc *DAGConstructor) addGrangerEdges(dag *CausalDAG, sorted []Event) {
	if dc.config.GrangerMaxLag <= 0 {
		return
	}

	// Build time series keyed by (source, event_type).
	type seriesKey struct{ source, eventType string }
	series := make(map[seriesKey][]int64) // timestamps in NS
	for _, e := range sorted {
		k := seriesKey{e.Source, e.EventType}
		series[k] = append(series[k], e.TimestampNS)
	}

	// For each pair of distinct series, test Granger causality.
	keys := make([]seriesKey, 0, len(series))
	for k := range series {
		keys = append(keys, k)
	}

	// Stable ordering for deterministic results.
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].source != keys[j].source {
			return keys[i].source < keys[j].source
		}
		return keys[i].eventType < keys[j].eventType
	})

	for i := 0; i < len(keys); i++ {
		for j := 0; j < len(keys); j++ {
			if i == j {
				continue
			}
			result := dc.grangerTest(series[keys[i]], series[keys[j]])
			if result == nil || !result.Significant {
				continue
			}

			// Find representative event pairs to link.
			dc.addGrangerEdgesForSeries(dag, sorted, keys[i], keys[j], result)
		}
	}
}

// grangerTest performs a simplified Granger causality test.
// Tests whether series X "Granger-causes" series Y by checking if lagged
// values of X improve prediction of Y's inter-arrival times.
//
// Method:
//  1. Convert timestamp series to inter-arrival time series.
//  2. For each lag k, compute correlation between X[t-k] and Y[t].
//  3. Compare restricted model (Y autoregression) vs unrestricted (Y + lagged X).
//  4. F-test approximation for significance.
func (dc *DAGConstructor) grangerTest(xTimestamps, yTimestamps []int64) *GrangerResult {
	// Need sufficient data for meaningful test.
	minLen := dc.config.GrangerMaxLag + 3
	if len(xTimestamps) < minLen || len(yTimestamps) < minLen {
		return nil
	}

	// Convert to inter-arrival times (microseconds).
	xIAT := interArrivalTimes(xTimestamps)
	yIAT := interArrivalTimes(yTimestamps)

	// Align series to same length.
	n := len(xIAT)
	if len(yIAT) < n {
		n = len(yIAT)
	}
	if n <= dc.config.GrangerMaxLag+1 {
		return nil
	}

	xIAT = xIAT[:n]
	yIAT = yIAT[:n]

	// Normalize series (zero mean, unit variance).
	xNorm := normalize(xIAT)
	yNorm := normalize(yIAT)
	if xNorm == nil || yNorm == nil {
		return nil // Zero variance series.
	}

	// Restricted model: Y[t] ~ Y[t-1] + ... + Y[t-p]
	// Unrestricted model: Y[t] ~ Y[t-1] + ... + Y[t-p] + X[t-1] + ... + X[t-p]
	bestLag := 0
	bestF := 0.0
	bestP := 1.0

	for lag := 1; lag <= dc.config.GrangerMaxLag; lag++ {
		if n-lag < 3 {
			break
		}

		// Compute RSS for restricted model (auto-correlation of Y).
		rssR := restrictedRSS(yNorm, lag)

		// Compute RSS for unrestricted model (Y + lagged X).
		rssU := unrestrictedRSS(yNorm, xNorm, lag)

		if rssU >= rssR || rssU <= 0 {
			continue // Unrestricted model is not better.
		}

		// F-statistic: ((RSS_r - RSS_u) / p) / (RSS_u / (n - 2p - 1))
		nObs := float64(n - lag)
		p := float64(lag)
		denom := rssU / (nObs - 2*p - 1)
		if denom <= 0 {
			continue
		}
		fStat := ((rssR - rssU) / p) / denom

		// Approximate p-value from F-distribution using the relationship
		// to the Beta distribution. For large samples, F ~ chi-squared/df.
		pValue := fTestPValue(fStat, lag, int(nObs)-2*lag-1)

		if fStat > bestF {
			bestF = fStat
			bestLag = lag
			bestP = pValue
		}
	}

	if bestLag == 0 {
		return nil
	}

	return &GrangerResult{
		BestLag:     bestLag,
		FStatistic:  bestF,
		PValue:      bestP,
		Significant: bestP < dc.config.GrangerPThreshold,
	}
}

// interArrivalTimes converts a sorted timestamp series to inter-arrival times (microseconds).
func interArrivalTimes(ts []int64) []float64 {
	if len(ts) < 2 {
		return nil
	}
	iat := make([]float64, len(ts)-1)
	for i := 1; i < len(ts); i++ {
		iat[i-1] = float64(ts[i]-ts[i-1]) / 1000.0 // ns to μs
	}
	return iat
}

// normalize returns a zero-mean, unit-variance copy of the series.
// Returns nil if the series has zero variance.
func normalize(s []float64) []float64 {
	if len(s) == 0 {
		return nil
	}
	mean := 0.0
	for _, v := range s {
		mean += v
	}
	mean /= float64(len(s))

	variance := 0.0
	for _, v := range s {
		d := v - mean
		variance += d * d
	}
	variance /= float64(len(s))

	if variance < 1e-15 {
		return nil
	}

	sd := math.Sqrt(variance)
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = (v - mean) / sd
	}
	return out
}

// restrictedRSS computes the residual sum of squares for the restricted
// autoregressive model: Y[t] ~ Y[t-1] + ... + Y[t-lag].
func restrictedRSS(y []float64, lag int) float64 {
	n := len(y)
	if n <= lag {
		return math.Inf(1)
	}

	// Simple lagged correlation predictor.
	// Use average of lagged values as prediction.
	rss := 0.0
	for t := lag; t < n; t++ {
		pred := 0.0
		for k := 1; k <= lag; k++ {
			pred += y[t-k]
		}
		pred /= float64(lag)
		residual := y[t] - pred
		rss += residual * residual
	}
	return rss
}

// unrestrictedRSS computes the RSS for the unrestricted model that includes
// both lagged Y and lagged X as predictors.
func unrestrictedRSS(y, x []float64, lag int) float64 {
	n := len(y)
	if n <= lag || len(x) <= lag {
		return math.Inf(1)
	}

	// Use length of shorter series.
	if len(x) < n {
		n = len(x)
	}

	// Weighted combination: prediction = avg(Y lags) + beta * avg(X lags)
	// where beta is the lagged cross-correlation.
	beta := laggedCorrelation(x, y, lag)

	rss := 0.0
	for t := lag; t < n; t++ {
		predY := 0.0
		predX := 0.0
		for k := 1; k <= lag; k++ {
			predY += y[t-k]
			predX += x[t-k]
		}
		predY /= float64(lag)
		predX /= float64(lag)
		pred := predY + beta*predX
		residual := y[t] - pred
		rss += residual * residual
	}
	return rss
}

// laggedCorrelation computes the Pearson correlation between x[t-lag] and y[t].
func laggedCorrelation(x, y []float64, lag int) float64 {
	n := len(y)
	if len(x) < n {
		n = len(x)
	}
	if n <= lag {
		return 0
	}

	count := n - lag
	if count <= 0 {
		return 0
	}

	sumXY := 0.0
	sumX := 0.0
	sumY := 0.0
	sumX2 := 0.0
	sumY2 := 0.0

	for t := lag; t < n; t++ {
		xv := x[t-lag]
		yv := y[t]
		sumXY += xv * yv
		sumX += xv
		sumY += yv
		sumX2 += xv * xv
		sumY2 += yv * yv
	}

	nf := float64(count)
	numerator := nf*sumXY - sumX*sumY
	denominator := math.Sqrt((nf*sumX2 - sumX*sumX) * (nf*sumY2 - sumY*sumY))

	if denominator < 1e-15 {
		return 0
	}
	return numerator / denominator
}

// fTestPValue approximates the p-value of an F-statistic using the
// regularized incomplete beta function approximation.
// df1 = numerator degrees of freedom, df2 = denominator degrees of freedom.
func fTestPValue(f float64, df1, df2 int) float64 {
	if df1 <= 0 || df2 <= 0 || f <= 0 {
		return 1.0
	}

	// Use the relationship: P(F > f) = I_x(df2/2, df1/2)
	// where x = df2 / (df2 + df1 * f)
	d1 := float64(df1)
	d2 := float64(df2)
	x := d2 / (d2 + d1*f)

	return regularizedIncompleteBeta(x, d2/2, d1/2)
}

// regularizedIncompleteBeta computes I_x(a, b) using a continued fraction
// approximation (Lentz's algorithm). This is the standard method used in
// numerical recipes for computing beta distribution CDFs.
func regularizedIncompleteBeta(x, a, b float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}

	// For numerical stability, use the identity:
	// I_x(a,b) = 1 - I_{1-x}(b,a) when x > (a+1)/(a+b+2)
	if x > (a+1)/(a+b+2) {
		return 1.0 - regularizedIncompleteBeta(1-x, b, a)
	}

	// Continued fraction (Lentz's method).
	const maxIter = 200
	const epsilon = 1e-14

	lnBeta := lgamma(a) + lgamma(b) - lgamma(a+b)
	front := math.Exp(math.Log(x)*a + math.Log(1-x)*b - lnBeta) / a

	// Modified Lentz's algorithm.
	f := 1.0
	c := 1.0
	d := 1.0 - (a+b)*x/(a+1)
	if math.Abs(d) < 1e-30 {
		d = 1e-30
	}
	d = 1.0 / d
	f = d

	for i := 1; i <= maxIter; i++ {
		m := float64(i)
		// Even step.
		numerator := m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m))
		d = 1.0 + numerator*d
		if math.Abs(d) < 1e-30 {
			d = 1e-30
		}
		c = 1.0 + numerator/c
		if math.Abs(c) < 1e-30 {
			c = 1e-30
		}
		d = 1.0 / d
		f *= c * d

		// Odd step.
		numerator = -((a + m) * (a + b + m) * x) / ((a + 2*m) * (a + 2*m + 1))
		d = 1.0 + numerator*d
		if math.Abs(d) < 1e-30 {
			d = 1e-30
		}
		c = 1.0 + numerator/c
		if math.Abs(c) < 1e-30 {
			c = 1e-30
		}
		d = 1.0 / d
		delta := c * d
		f *= delta

		if math.Abs(delta-1.0) < epsilon {
			break
		}
	}

	return front * f
}

// lgamma wraps math.Lgamma, discarding the sign.
func lgamma(x float64) float64 {
	v, _ := math.Lgamma(x)
	return v
}

// addGrangerEdgesForSeries links representative events from two series
// that have a significant Granger-causal relationship.
func (dc *DAGConstructor) addGrangerEdgesForSeries(
	dag *CausalDAG,
	sorted []Event,
	from, to struct{ source, eventType string },
	result *GrangerResult,
) {
	// Collect events for each series.
	var fromEvents, toEvents []Event
	for _, e := range sorted {
		if e.Source == from.source && e.EventType == from.eventType {
			fromEvents = append(fromEvents, e)
		}
		if e.Source == to.source && e.EventType == to.eventType {
			toEvents = append(toEvents, e)
		}
	}

	// Link pairs: for each to-event, find the closest preceding from-event
	// within the Granger lag window.
	lagWindowNS := int64(result.BestLag) * medianIAT(fromEvents)
	if lagWindowNS <= 0 {
		lagWindowNS = dc.config.MaxLagUS * 1000
	}

	// Confidence is 1 - pValue, clamped.
	conf := 1.0 - result.PValue
	if conf < dc.config.MinConfidence {
		return
	}
	if conf > 0.99 {
		conf = 0.99
	}

	fi := 0
	for _, te := range toEvents {
		// Advance from-index to the latest event before te.
		for fi < len(fromEvents)-1 && fromEvents[fi+1].TimestampNS < te.TimestampNS {
			fi++
		}
		if fi >= len(fromEvents) {
			break
		}
		fe := fromEvents[fi]
		if fe.TimestampNS >= te.TimestampNS {
			continue
		}
		lagNS := te.TimestampNS - fe.TimestampNS
		if lagNS > lagWindowNS {
			continue
		}

		dag.Edges = append(dag.Edges, DAGEdge{
			FromID:     fe.ID,
			ToID:       te.ID,
			Type:       EdgeGranger,
			Confidence: conf,
			LagUS:      lagNS / 1000,
		})
	}
}

// medianIAT computes the median inter-arrival time in nanoseconds.
func medianIAT(events []Event) int64 {
	if len(events) < 2 {
		return 0
	}
	iats := make([]int64, len(events)-1)
	for i := 1; i < len(events); i++ {
		iats[i-1] = events[i].TimestampNS - events[i-1].TimestampNS
	}
	return medianInt64(iats)
}

// ---------- Edge Pruning & Acyclicity ----------

// pruneEdges removes edges below the minimum confidence threshold.
func (dc *DAGConstructor) pruneEdges(dag *CausalDAG) {
	kept := dag.Edges[:0]
	for _, e := range dag.Edges {
		if e.Confidence >= dc.config.MinConfidence {
			kept = append(kept, e)
		}
	}
	dag.Edges = kept
}

// ensureAcyclic removes back edges to guarantee the DAG is acyclic.
// Uses DFS-based cycle detection with topological ordering.
func (dc *DAGConstructor) ensureAcyclic(dag *CausalDAG) {
	// Build adjacency list.
	adj := make(map[string][]int) // node_id → edge indices
	for i, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], i)
	}

	// DFS states.
	const (
		white = 0 // unvisited
		gray  = 1 // in current path
		black = 2 // fully processed
	)
	color := make(map[string]int)
	backEdges := make(map[int]bool) // edge indices to remove

	var dfs func(nodeID string)
	dfs = func(nodeID string) {
		color[nodeID] = gray
		for _, ei := range adj[nodeID] {
			toID := dag.Edges[ei].ToID
			switch color[toID] {
			case gray:
				// Back edge found: mark for removal.
				backEdges[ei] = true
			case white:
				dfs(toID)
			}
		}
		color[nodeID] = black
	}

	for nodeID := range dag.Nodes {
		if color[nodeID] == white {
			dfs(nodeID)
		}
	}

	if len(backEdges) == 0 {
		return
	}

	// Remove back edges.
	kept := make([]DAGEdge, 0, len(dag.Edges)-len(backEdges))
	for i, e := range dag.Edges {
		if !backEdges[i] {
			kept = append(kept, e)
		}
	}
	dag.Edges = kept
}

// ---------- Degree Computation & Root Finding ----------

// recomputeDegrees recalculates InDegree and OutDegree for all nodes.
func (dc *DAGConstructor) recomputeDegrees(dag *CausalDAG) {
	for _, n := range dag.Nodes {
		n.InDegree = 0
		n.OutDegree = 0
	}
	for _, e := range dag.Edges {
		if n, ok := dag.Nodes[e.FromID]; ok {
			n.OutDegree++
		}
		if n, ok := dag.Nodes[e.ToID]; ok {
			n.InDegree++
		}
	}
}

// findRoots returns IDs of nodes with InDegree == 0, sorted by timestamp.
func (dc *DAGConstructor) findRoots(dag *CausalDAG) []string {
	var roots []string
	for id, n := range dag.Nodes {
		if n.InDegree == 0 {
			roots = append(roots, id)
		}
	}
	// Sort roots by timestamp for deterministic output.
	sort.Slice(roots, func(i, j int) bool {
		return dag.Nodes[roots[i]].Event.TimestampNS < dag.Nodes[roots[j]].Event.TimestampNS
	})
	return roots
}

// ---------- Utility ----------

// Ancestors returns all transitive ancestors of the given node ID.
func (dag *CausalDAG) Ancestors(nodeID string) []string {
	// Build reverse adjacency.
	rev := make(map[string][]string)
	for _, e := range dag.Edges {
		rev[e.ToID] = append(rev[e.ToID], e.FromID)
	}

	visited := make(map[string]bool)
	var result []string
	var walk func(string)
	walk = func(id string) {
		for _, parent := range rev[id] {
			if !visited[parent] {
				visited[parent] = true
				result = append(result, parent)
				walk(parent)
			}
		}
	}
	walk(nodeID)

	sort.Slice(result, func(i, j int) bool {
		return dag.Nodes[result[i]].Event.TimestampNS < dag.Nodes[result[j]].Event.TimestampNS
	})
	return result
}

// Descendants returns all transitive descendants of the given node ID.
func (dag *CausalDAG) Descendants(nodeID string) []string {
	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
	}

	visited := make(map[string]bool)
	var result []string
	var walk func(string)
	walk = func(id string) {
		for _, child := range adj[id] {
			if !visited[child] {
				visited[child] = true
				result = append(result, child)
				walk(child)
			}
		}
	}
	walk(nodeID)

	sort.Slice(result, func(i, j int) bool {
		return dag.Nodes[result[i]].Event.TimestampNS < dag.Nodes[result[j]].Event.TimestampNS
	})
	return result
}

// TopologicalSort returns node IDs in topological order (Kahn's algorithm).
func (dag *CausalDAG) TopologicalSort() []string {
	inDeg := make(map[string]int)
	for id := range dag.Nodes {
		inDeg[id] = 0
	}
	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
		inDeg[e.ToID]++
	}

	var queue []string
	for id, d := range inDeg {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	// Sort initial queue by timestamp for deterministic output.
	sort.Slice(queue, func(i, j int) bool {
		return dag.Nodes[queue[i]].Event.TimestampNS < dag.Nodes[queue[j]].Event.TimestampNS
	})

	var order []string
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		order = append(order, node)

		children := adj[node]
		sort.Slice(children, func(i, j int) bool {
			return dag.Nodes[children[i]].Event.TimestampNS < dag.Nodes[children[j]].Event.TimestampNS
		})
		for _, child := range children {
			inDeg[child]--
			if inDeg[child] == 0 {
				queue = append(queue, child)
			}
		}
	}

	return order
}

// nowNS returns the current time in nanoseconds (used for benchmarks/tests).
func nowNS() int64 {
	return time.Now().UnixNano()
}
