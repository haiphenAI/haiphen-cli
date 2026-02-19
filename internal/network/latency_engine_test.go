package network

import (
	"math"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Tests: Histogram — basic
// ---------------------------------------------------------------------------

func TestHistogram_Basic(t *testing.T) {
	h := NewHistogram()

	// Add 100 samples: 1.0, 2.0, ..., 100.0
	for i := 1; i <= 100; i++ {
		h.Add(float64(i))
	}

	if h.Count() != 100 {
		t.Fatalf("Count: got %d, want 100", h.Count())
	}

	tests := []struct {
		name string
		fn   func() float64
		want float64
		tol  float64
	}{
		{"Mean", h.Mean, 50.5, 0.01},
		{"Min", h.Min, 1.0, 0},
		{"Max", h.Max, 100.0, 0},
		{"P50", func() float64 { return h.Percentile(50) }, 50.0, 1.0},
		{"P95", func() float64 { return h.Percentile(95) }, 95.0, 1.0},
		{"P99", func() float64 { return h.Percentile(99) }, 99.0, 1.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.fn()
			if math.Abs(got-tt.want) > tt.tol {
				t.Errorf("%s: got %f, want %f (tol %f)", tt.name, got, tt.want, tt.tol)
			}
		})
	}
}

func TestHistogram_Empty(t *testing.T) {
	h := NewHistogram()
	if h.Count() != 0 {
		t.Errorf("Count: got %d", h.Count())
	}
	if h.Mean() != 0 {
		t.Errorf("Mean: got %f", h.Mean())
	}
	if h.Percentile(50) != 0 {
		t.Errorf("P50: got %f", h.Percentile(50))
	}
	if h.StdDev() != 0 {
		t.Errorf("StdDev: got %f", h.StdDev())
	}
}

func TestHistogram_SingleSample(t *testing.T) {
	h := NewHistogram()
	h.Add(42.0)

	if h.Mean() != 42.0 {
		t.Errorf("Mean: got %f", h.Mean())
	}
	if h.Percentile(99) != 42.0 {
		t.Errorf("P99: got %f", h.Percentile(99))
	}
	if h.Min() != 42.0 {
		t.Errorf("Min: got %f", h.Min())
	}
	if h.Max() != 42.0 {
		t.Errorf("Max: got %f", h.Max())
	}
}

func TestHistogram_StdDev(t *testing.T) {
	h := NewHistogram()
	// Samples: 2, 4, 4, 4, 5, 5, 7, 9
	// Mean = 5, StdDev = 2.0
	vals := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	for _, v := range vals {
		h.Add(v)
	}

	mean := h.Mean()
	if math.Abs(mean-5.0) > 0.001 {
		t.Errorf("Mean: got %f, want 5.0", mean)
	}

	sd := h.StdDev()
	if math.Abs(sd-2.0) > 0.01 {
		t.Errorf("StdDev: got %f, want ~2.0", sd)
	}
}

func TestHistogram_Jitter(t *testing.T) {
	h := NewHistogram()
	for i := 1; i <= 100; i++ {
		h.Add(float64(i))
	}
	jitter := h.Jitter()
	// IQR for 1..100: p75 ~ 75, p25 ~ 25, jitter ~ 50
	if jitter < 45 || jitter > 55 {
		t.Errorf("Jitter: got %f, want ~50", jitter)
	}
}

// ---------------------------------------------------------------------------
// Tests: LatencyEngine — event pairing
// ---------------------------------------------------------------------------

func TestLatencyEngine_EventPairing(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())
	baseTime := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// Record order sent.
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-001",
		EventType: "order_sent",
		Venue:     "NYSE",
		Timestamp: baseTime,
	})

	if le.PendingCount() != 1 {
		t.Fatalf("PendingCount: got %d, want 1", le.PendingCount())
	}

	// Record fill received 500 microseconds later.
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-001",
		EventType: "fill_received",
		Venue:     "NYSE",
		Timestamp: baseTime.Add(500 * time.Microsecond),
	})

	if le.PendingCount() != 0 {
		t.Fatalf("PendingCount after pair: got %d, want 0", le.PendingCount())
	}

	report, err := le.Report("NYSE", "order_sent_to_fill_received")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report.Stats.Count != 1 {
		t.Fatalf("Count: got %d, want 1", report.Stats.Count)
	}
	if math.Abs(report.Stats.Mean-500.0) > 1.0 {
		t.Errorf("Mean latency: got %f us, want ~500", report.Stats.Mean)
	}
}

func TestLatencyEngine_DirectRecord(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())

	// Directly record latencies.
	for i := 0; i < 200; i++ {
		le.RecordLatency("NASDAQ", "tick_to_trade", float64(100+i))
	}

	report, err := le.Report("NASDAQ", "tick_to_trade")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report.Stats.Count != 200 {
		t.Fatalf("Count: got %d, want 200", report.Stats.Count)
	}
	if report.Stats.Min != 100.0 {
		t.Errorf("Min: got %f, want 100", report.Stats.Min)
	}
	if report.Stats.Max != 299.0 {
		t.Errorf("Max: got %f, want 299", report.Stats.Max)
	}
}

func TestLatencyEngine_ReportNotFound(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())
	_, err := le.Report("UNKNOWN", "xxx")
	if err == nil {
		t.Fatal("expected error for unknown venue")
	}
}

// ---------------------------------------------------------------------------
// Tests: LatencyEngine — degradation detection
// ---------------------------------------------------------------------------

func TestLatencyEngine_DegradationDetection(t *testing.T) {
	cfg := DefaultLatencyEngineConfig()
	cfg.BaselineWindowSize = 10 // small for testing
	cfg.DegradationMultiplier = 2.0
	le := NewLatencyEngine(cfg)

	// Phase 1: establish baseline (10 samples at ~100us).
	for i := 0; i < 10; i++ {
		le.RecordLatency("NYSE", "order_to_fill", 100.0+float64(i))
	}

	// Baseline should now be established.
	alerts := le.Alerts()
	if len(alerts) != 0 {
		t.Fatalf("expected 0 alerts after baseline, got %d", len(alerts))
	}

	// Phase 2: inject high-latency samples that push p99 above 2x baseline.
	for i := 0; i < 50; i++ {
		le.RecordLatency("NYSE", "order_to_fill", 5000.0+float64(i*100))
	}

	alerts = le.Alerts()
	if len(alerts) == 0 {
		t.Fatal("expected degradation alerts, got 0")
	}

	// Verify alert details.
	found := false
	for _, a := range alerts {
		if a.Venue == "NYSE" && a.Metric == "p99" && a.Ratio >= 2.0 {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected NYSE p99 degradation alert with ratio >= 2.0")
	}
}

func TestLatencyEngine_NoDegradationBelowThreshold(t *testing.T) {
	cfg := DefaultLatencyEngineConfig()
	cfg.BaselineWindowSize = 10
	cfg.DegradationMultiplier = 2.0
	le := NewLatencyEngine(cfg)

	// Establish baseline.
	for i := 0; i < 10; i++ {
		le.RecordLatency("NYSE", "order_to_fill", 100.0)
	}

	// Add more samples at similar latency — no degradation.
	for i := 0; i < 50; i++ {
		le.RecordLatency("NYSE", "order_to_fill", 110.0)
	}

	alerts := le.Alerts()
	if len(alerts) != 0 {
		t.Fatalf("expected 0 alerts for stable latency, got %d", len(alerts))
	}
}

// ---------------------------------------------------------------------------
// Tests: LatencyEngine — cross-venue comparison
// ---------------------------------------------------------------------------

func TestLatencyEngine_CompareVenues(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())

	// NYSE: lower latency.
	for i := 0; i < 100; i++ {
		le.RecordLatency("NYSE", "order_to_fill", float64(50+i%10))
	}

	// NASDAQ: higher latency.
	for i := 0; i < 100; i++ {
		le.RecordLatency("NASDAQ", "order_to_fill", float64(200+i%20))
	}

	cmp, err := le.CompareVenues("NYSE", "NASDAQ", "order_to_fill")
	if err != nil {
		t.Fatalf("CompareVenues: %v", err)
	}

	if cmp.FasterVenueP50 != "NYSE" {
		t.Errorf("FasterVenueP50: got %s, want NYSE", cmp.FasterVenueP50)
	}
	if cmp.FasterVenueP99 != "NYSE" {
		t.Errorf("FasterVenueP99: got %s, want NYSE", cmp.FasterVenueP99)
	}
	if cmp.DeltaP50US <= 0 {
		t.Errorf("DeltaP50: got %f, want > 0", cmp.DeltaP50US)
	}
}

func TestLatencyEngine_CompareVenues_MissingVenue(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())
	le.RecordLatency("NYSE", "order_to_fill", 100.0)

	_, err := le.CompareVenues("NYSE", "MISSING", "order_to_fill")
	if err == nil {
		t.Fatal("expected error for missing venue")
	}
}

// ---------------------------------------------------------------------------
// Tests: LatencyEngine — multiple measurement types
// ---------------------------------------------------------------------------

func TestLatencyEngine_MultipleMeasurementTypes(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())

	le.RecordLatency("NYSE", "order_to_fill", 500.0)
	le.RecordLatency("NYSE", "tick_to_order", 100.0)

	reports := le.AllReports()
	if len(reports) != 2 {
		t.Fatalf("expected 2 reports, got %d", len(reports))
	}

	// Both should have 1 sample each.
	for _, r := range reports {
		if r.Stats.Count != 1 {
			t.Errorf("%s:%s count: got %d", r.Venue, r.MeasurementType, r.Stats.Count)
		}
	}
}

// ---------------------------------------------------------------------------
// Tests: LatencyEngine — edge cases
// ---------------------------------------------------------------------------

func TestLatencyEngine_DuplicateEvents(t *testing.T) {
	le := NewLatencyEngine(DefaultLatencyEngineConfig())
	baseTime := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// Two events with the same ID — the second should pair with the first.
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-DUP",
		EventType: "sent",
		Venue:     "NYSE",
		Timestamp: baseTime,
	})
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-DUP",
		EventType: "received",
		Venue:     "NYSE",
		Timestamp: baseTime.Add(200 * time.Microsecond),
	})

	// Third event with same ID — goes to pending.
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-DUP",
		EventType: "sent",
		Venue:     "NYSE",
		Timestamp: baseTime.Add(1 * time.Second),
	})

	if le.PendingCount() != 1 {
		t.Errorf("PendingCount: got %d, want 1", le.PendingCount())
	}
}

func TestLatencyEngine_ReverseTimestamps(t *testing.T) {
	// Events received in reverse chronological order — engine handles absolute delta.
	le := NewLatencyEngine(DefaultLatencyEngineConfig())
	baseTime := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	le.RecordEvent(LatencyEvent{
		ID:        "ORD-REV",
		EventType: "fill",
		Venue:     "NYSE",
		Timestamp: baseTime.Add(300 * time.Microsecond),
	})
	le.RecordEvent(LatencyEvent{
		ID:        "ORD-REV",
		EventType: "sent",
		Venue:     "NYSE",
		Timestamp: baseTime,
	})

	report, err := le.Report("NYSE", "fill_to_sent")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if math.Abs(report.Stats.Mean-300.0) > 1.0 {
		t.Errorf("Mean: got %f, want ~300", report.Stats.Mean)
	}
}
