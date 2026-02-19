package network

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// LatencyEvent: timestamped event for latency measurement
// ---------------------------------------------------------------------------

// LatencyEvent represents a single timestamped event that participates in
// latency measurement (e.g. order sent, fill received).
type LatencyEvent struct {
	ID        string    // correlation ID (e.g. ClOrdID)
	EventType string    // "order_sent", "fill_received", "quote_received", etc.
	Venue     string    // exchange or venue name
	Timestamp time.Time // event timestamp (microsecond precision)
}

// ---------------------------------------------------------------------------
// Histogram: percentile-aware latency histogram
// ---------------------------------------------------------------------------

// Histogram stores a collection of latency samples and computes statistics.
type Histogram struct {
	mu      sync.Mutex
	samples []float64 // latency in microseconds
	sorted  bool
}

// NewHistogram creates a new empty histogram.
func NewHistogram() *Histogram {
	return &Histogram{}
}

// Add records a latency sample in microseconds.
func (h *Histogram) Add(us float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.samples = append(h.samples, us)
	h.sorted = false
}

// Count returns the number of samples.
func (h *Histogram) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.samples)
}

// ensureSorted sorts the samples if needed. Caller must hold the lock.
func (h *Histogram) ensureSorted() {
	if !h.sorted {
		sort.Float64s(h.samples)
		h.sorted = true
	}
}

// Percentile returns the given percentile (0-100) of the latency distribution.
// Returns 0 if no samples.
func (h *Histogram) Percentile(p float64) float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == 0 {
		return 0
	}
	h.ensureSorted()
	idx := int(math.Ceil(p/100.0*float64(len(h.samples)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(h.samples) {
		idx = len(h.samples) - 1
	}
	return h.samples[idx]
}

// Mean returns the arithmetic mean of all samples.
func (h *Histogram) Mean() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range h.samples {
		sum += v
	}
	return sum / float64(len(h.samples))
}

// StdDev returns the standard deviation.
func (h *Histogram) StdDev() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) < 2 {
		return 0
	}
	var sum, sumSq float64
	for _, v := range h.samples {
		sum += v
		sumSq += v * v
	}
	n := float64(len(h.samples))
	mean := sum / n
	variance := (sumSq / n) - (mean * mean)
	if variance < 0 {
		variance = 0 // numerical stability
	}
	return math.Sqrt(variance)
}

// Min returns the minimum sample.
func (h *Histogram) Min() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == 0 {
		return 0
	}
	h.ensureSorted()
	return h.samples[0]
}

// Max returns the maximum sample.
func (h *Histogram) Max() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.samples) == 0 {
		return 0
	}
	h.ensureSorted()
	return h.samples[len(h.samples)-1]
}

// Jitter returns the interquartile range (p75 - p25) as a measure of jitter.
func (h *Histogram) Jitter() float64 {
	return h.Percentile(75) - h.Percentile(25)
}

// ---------------------------------------------------------------------------
// LatencyReport: per-venue summary
// ---------------------------------------------------------------------------

// LatencyStats contains computed statistics for a latency distribution.
type LatencyStats struct {
	P50    float64 `json:"p50"`
	P95    float64 `json:"p95"`
	P99    float64 `json:"p99"`
	P999   float64 `json:"p999"`
	Mean   float64 `json:"mean"`
	StdDev float64 `json:"stddev"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	Jitter float64 `json:"jitter"`
	Count  int     `json:"count"`
}

// DegradationAlert signals when latency exceeds a threshold.
type DegradationAlert struct {
	Venue     string    `json:"venue"`
	Metric    string    `json:"metric"`      // e.g. "p99"
	Current   float64   `json:"current_us"`  // current value in microseconds
	Baseline  float64   `json:"baseline_us"` // baseline value
	Ratio     float64   `json:"ratio"`       // current / baseline
	Timestamp time.Time `json:"timestamp"`
}

// LatencyReport is the full output of the latency engine.
type LatencyReport struct {
	Venue               string             `json:"venue"`
	MeasurementType     string             `json:"measurement_type"` // e.g. "order_to_fill"
	Stats               LatencyStats       `json:"stats"`
	DegradationAlerts   []DegradationAlert `json:"degradation_alerts,omitempty"`
}

// ---------------------------------------------------------------------------
// LatencyEngine: the main engine
// ---------------------------------------------------------------------------

// LatencyEngineConfig configures the latency engine.
type LatencyEngineConfig struct {
	// DegradationMultiplier is the factor by which current p99 must exceed
	// the baseline to trigger an alert. Default: 2.0 (i.e. 2x baseline).
	DegradationMultiplier float64

	// BaselineWindowSize is the number of initial samples used to establish
	// the baseline. Default: 100.
	BaselineWindowSize int
}

// DefaultLatencyEngineConfig returns sensible defaults.
func DefaultLatencyEngineConfig() LatencyEngineConfig {
	return LatencyEngineConfig{
		DegradationMultiplier: 2.0,
		BaselineWindowSize:    100,
	}
}

// LatencyEngine measures microsecond-precision latencies, computes percentile
// histograms, and detects degradation.
type LatencyEngine struct {
	mu     sync.Mutex
	config LatencyEngineConfig

	// Per-venue histograms, keyed by "venue:measurement_type".
	histograms map[string]*Histogram

	// Per-venue baselines (once enough samples are collected).
	baselines map[string]LatencyStats

	// Pending events: correlation ID -> first event.
	pending map[string]LatencyEvent

	// Collected alerts.
	alerts []DegradationAlert
}

// NewLatencyEngine creates a new latency engine with the given config.
func NewLatencyEngine(cfg LatencyEngineConfig) *LatencyEngine {
	if cfg.DegradationMultiplier <= 0 {
		cfg.DegradationMultiplier = 2.0
	}
	if cfg.BaselineWindowSize <= 0 {
		cfg.BaselineWindowSize = 100
	}
	return &LatencyEngine{
		config:     cfg,
		histograms: make(map[string]*Histogram),
		baselines:  make(map[string]LatencyStats),
		pending:    make(map[string]LatencyEvent),
	}
}

// RecordEvent records a latency event. If this event completes a pair
// (e.g. order_sent -> fill_received), the latency is computed and added
// to the appropriate histogram.
func (le *LatencyEngine) RecordEvent(evt LatencyEvent) {
	le.mu.Lock()
	defer le.mu.Unlock()

	key := evt.ID
	if prev, ok := le.pending[key]; ok {
		// Compute latency: microseconds between the two events.
		var latencyUS float64
		if evt.Timestamp.After(prev.Timestamp) {
			latencyUS = float64(evt.Timestamp.Sub(prev.Timestamp).Microseconds())
		} else {
			latencyUS = float64(prev.Timestamp.Sub(evt.Timestamp).Microseconds())
		}

		venue := evt.Venue
		if venue == "" {
			venue = prev.Venue
		}
		measType := prev.EventType + "_to_" + evt.EventType

		histKey := venue + ":" + measType
		hist, ok := le.histograms[histKey]
		if !ok {
			hist = NewHistogram()
			le.histograms[histKey] = hist
		}
		hist.Add(latencyUS)

		// Check for baseline establishment or degradation.
		le.checkDegradation(histKey, venue, measType, evt.Timestamp)

		delete(le.pending, key)
	} else {
		le.pending[key] = evt
	}
}

// RecordLatency directly records a latency measurement in microseconds
// for a given venue and measurement type.
func (le *LatencyEngine) RecordLatency(venue, measurementType string, latencyUS float64) {
	le.mu.Lock()
	defer le.mu.Unlock()

	histKey := venue + ":" + measurementType
	hist, ok := le.histograms[histKey]
	if !ok {
		hist = NewHistogram()
		le.histograms[histKey] = hist
	}
	hist.Add(latencyUS)
	le.checkDegradation(histKey, venue, measurementType, time.Now())
}

// checkDegradation checks if p99 exceeds baseline * multiplier.
// Caller must hold le.mu.
func (le *LatencyEngine) checkDegradation(histKey, venue, measType string, ts time.Time) {
	hist := le.histograms[histKey]
	if hist == nil {
		return
	}

	count := hist.Count()
	if count < le.config.BaselineWindowSize {
		return // not enough samples yet
	}

	// Establish baseline on first threshold crossing.
	if _, ok := le.baselines[histKey]; !ok {
		le.baselines[histKey] = computeStats(hist)
		return
	}

	baseline := le.baselines[histKey]
	currentP99 := hist.Percentile(99)

	if baseline.P99 > 0 {
		ratio := currentP99 / baseline.P99
		if ratio >= le.config.DegradationMultiplier {
			le.alerts = append(le.alerts, DegradationAlert{
				Venue:     venue,
				Metric:    "p99",
				Current:   currentP99,
				Baseline:  baseline.P99,
				Ratio:     ratio,
				Timestamp: ts,
			})
		}
	}
}

// Report generates a latency report for a specific venue and measurement type.
func (le *LatencyEngine) Report(venue, measurementType string) (LatencyReport, error) {
	le.mu.Lock()
	defer le.mu.Unlock()

	histKey := venue + ":" + measurementType
	hist, ok := le.histograms[histKey]
	if !ok {
		return LatencyReport{}, fmt.Errorf("no data for %s", histKey)
	}

	stats := computeStats(hist)

	var alerts []DegradationAlert
	for _, a := range le.alerts {
		if a.Venue == venue {
			alerts = append(alerts, a)
		}
	}

	return LatencyReport{
		Venue:             venue,
		MeasurementType:   measurementType,
		Stats:             stats,
		DegradationAlerts: alerts,
	}, nil
}

// AllReports generates reports for all tracked venue/measurement pairs.
func (le *LatencyEngine) AllReports() []LatencyReport {
	le.mu.Lock()
	defer le.mu.Unlock()

	var reports []LatencyReport
	for histKey, hist := range le.histograms {
		// Parse "venue:measurement" from key.
		parts := splitHistKey(histKey)
		stats := computeStats(hist)

		var alerts []DegradationAlert
		for _, a := range le.alerts {
			if a.Venue == parts[0] {
				alerts = append(alerts, a)
			}
		}

		reports = append(reports, LatencyReport{
			Venue:             parts[0],
			MeasurementType:   parts[1],
			Stats:             stats,
			DegradationAlerts: alerts,
		})
	}
	return reports
}

// Alerts returns all degradation alerts.
func (le *LatencyEngine) Alerts() []DegradationAlert {
	le.mu.Lock()
	defer le.mu.Unlock()
	out := make([]DegradationAlert, len(le.alerts))
	copy(out, le.alerts)
	return out
}

// PendingCount returns the number of events waiting for their pair.
func (le *LatencyEngine) PendingCount() int {
	le.mu.Lock()
	defer le.mu.Unlock()
	return len(le.pending)
}

// computeStats builds LatencyStats from a histogram.
func computeStats(h *Histogram) LatencyStats {
	return LatencyStats{
		P50:    h.Percentile(50),
		P95:    h.Percentile(95),
		P99:    h.Percentile(99),
		P999:   h.Percentile(99.9),
		Mean:   h.Mean(),
		StdDev: h.StdDev(),
		Min:    h.Min(),
		Max:    h.Max(),
		Jitter: h.Jitter(),
		Count:  h.Count(),
	}
}

func splitHistKey(key string) [2]string {
	for i := 0; i < len(key); i++ {
		if key[i] == ':' {
			return [2]string{key[:i], key[i+1:]}
		}
	}
	return [2]string{key, ""}
}

// ---------------------------------------------------------------------------
// Cross-venue comparison
// ---------------------------------------------------------------------------

// VenueComparison compares latency between two venues.
type VenueComparison struct {
	VenueA          string       `json:"venue_a"`
	VenueB          string       `json:"venue_b"`
	MeasurementType string       `json:"measurement_type"`
	StatsA          LatencyStats `json:"stats_a"`
	StatsB          LatencyStats `json:"stats_b"`
	DeltaP50US      float64      `json:"delta_p50_us"`
	DeltaP99US      float64      `json:"delta_p99_us"`
	FasterVenueP50  string       `json:"faster_venue_p50"`
	FasterVenueP99  string       `json:"faster_venue_p99"`
}

// CompareVenues compares latency between two venues for the same measurement type.
func (le *LatencyEngine) CompareVenues(venueA, venueB, measurementType string) (VenueComparison, error) {
	le.mu.Lock()
	defer le.mu.Unlock()

	keyA := venueA + ":" + measurementType
	keyB := venueB + ":" + measurementType

	histA, okA := le.histograms[keyA]
	histB, okB := le.histograms[keyB]

	if !okA {
		return VenueComparison{}, fmt.Errorf("no data for %s", keyA)
	}
	if !okB {
		return VenueComparison{}, fmt.Errorf("no data for %s", keyB)
	}

	statsA := computeStats(histA)
	statsB := computeStats(histB)

	fasterP50 := venueA
	if statsB.P50 < statsA.P50 {
		fasterP50 = venueB
	}

	fasterP99 := venueA
	if statsB.P99 < statsA.P99 {
		fasterP99 = venueB
	}

	return VenueComparison{
		VenueA:          venueA,
		VenueB:          venueB,
		MeasurementType: measurementType,
		StatsA:          statsA,
		StatsB:          statsB,
		DeltaP50US:      math.Abs(statsA.P50 - statsB.P50),
		DeltaP99US:      math.Abs(statsA.P99 - statsB.P99),
		FasterVenueP50:  fasterP50,
		FasterVenueP99:  fasterP99,
	}, nil
}
