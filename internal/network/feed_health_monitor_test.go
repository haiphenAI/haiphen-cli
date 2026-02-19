package network

import (
	"math"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — basic update recording
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_BasicUpdates(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC) // during market hours

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(1*time.Second), 2)
	fhm.RecordUpdate("NYSE", "MSFT", base.Add(2*time.Second), 3)

	health := fhm.Health("NYSE", base.Add(3*time.Second))
	if health.Vendor != "NYSE" {
		t.Errorf("Vendor: got %s, want NYSE", health.Vendor)
	}
	if health.TotalUpdates != 3 {
		t.Errorf("TotalUpdates: got %d, want 3", health.TotalUpdates)
	}
	if health.SymbolCount != 2 {
		t.Errorf("SymbolCount: got %d, want 2", health.SymbolCount)
	}
}

func TestFeedHealthMonitor_UnknownVendor(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	health := fhm.Health("UNKNOWN", time.Now())
	if health.SLAStatus != "unknown" {
		t.Errorf("SLAStatus: got %s, want unknown", health.SLAStatus)
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — stale price detection
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_StaleDetection(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.StaleThreshold = 5 * time.Second // 5s for testing
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC) // market hours

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NYSE", "MSFT", base, 2)

	// Check at +3s: not stale yet.
	stale := fhm.CheckStaleness("NYSE", base.Add(3*time.Second))
	if len(stale) != 0 {
		t.Errorf("expected 0 stale at +3s, got %d", len(stale))
	}

	// Check at +6s: both should be stale.
	stale = fhm.CheckStaleness("NYSE", base.Add(6*time.Second))
	if len(stale) != 2 {
		t.Fatalf("expected 2 stale at +6s, got %d", len(stale))
	}

	// Update AAPL.
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(6*time.Second), 3)

	// Check at +8s: only MSFT stale.
	stale = fhm.CheckStaleness("NYSE", base.Add(8*time.Second))
	if len(stale) != 1 {
		t.Fatalf("expected 1 stale at +8s, got %d", len(stale))
	}
	if stale[0] != "MSFT" {
		t.Errorf("stale symbol: got %s, want MSFT", stale[0])
	}
}

func TestFeedHealthMonitor_StaleOutsideMarketHours(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.StaleThreshold = 5 * time.Second
	cfg.MarketOpenHour = 14
	cfg.MarketCloseHour = 20
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)
	fhm.RecordUpdate("NYSE", "AAPL", base, 1)

	// Check outside market hours (UTC 10:00).
	checkTime := time.Date(2024, 6, 15, 10, 0, 0, 0, time.UTC)
	stale := fhm.CheckStaleness("NYSE", checkTime)
	if len(stale) != 0 {
		t.Errorf("expected 0 stale outside market hours, got %d", len(stale))
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — sequence gap detection
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_SequenceGap(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(1*time.Second), 2)
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(2*time.Second), 3)
	// Gap: jump from 3 to 8.
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(3*time.Second), 8)

	health := fhm.Health("NYSE", base.Add(4*time.Second))
	if len(health.SeqGaps) != 1 {
		t.Fatalf("SeqGaps: got %d, want 1", len(health.SeqGaps))
	}

	gap := health.SeqGaps[0]
	if gap.From != 4 || gap.To != 7 {
		t.Errorf("SeqGap range: got %d-%d, want 4-7", gap.From, gap.To)
	}
	if gap.Count != 4 {
		t.Errorf("SeqGap count: got %d, want 4", gap.Count)
	}
}

func TestFeedHealthMonitor_NoSequenceGap(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	for i := int64(1); i <= 100; i++ {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), i)
	}

	health := fhm.Health("NYSE", base.Add(101*time.Second))
	if len(health.SeqGaps) != 0 {
		t.Errorf("expected 0 sequence gaps, got %d", len(health.SeqGaps))
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — time-based gap detection
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_TimeGap(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	// 15s gap.
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(15*time.Second), 2)

	health := fhm.Health("NYSE", base.Add(16*time.Second))
	if len(health.Gaps) != 1 {
		t.Fatalf("Gaps: got %d, want 1", len(health.Gaps))
	}
	if health.Gaps[0].Duration != 15*time.Second {
		t.Errorf("Gap duration: got %v, want 15s", health.Gaps[0].Duration)
	}
}

func TestFeedHealthMonitor_NoTimeGap(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	// Regular 1s updates — no gap.
	for i := 0; i < 10; i++ {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), int64(i+1))
	}

	health := fhm.Health("NYSE", base.Add(10*time.Second))
	if len(health.Gaps) != 0 {
		t.Errorf("expected 0 gaps, got %d", len(health.Gaps))
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — SLA compliance
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_SLACompliant(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	cfg.SLATarget = 99.0
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	// 100 seconds of continuous updates.
	for i := 0; i < 100; i++ {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), int64(i+1))
	}

	health := fhm.Health("NYSE", base.Add(100*time.Second))
	if health.SLAStatus != "compliant" {
		t.Errorf("SLAStatus: got %s, want compliant", health.SLAStatus)
	}
	if health.UptimePct < 99.0 {
		t.Errorf("UptimePct: got %f, want >= 99.0", health.UptimePct)
	}
}

func TestFeedHealthMonitor_SLAViolation(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	cfg.SLATarget = 99.9
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	// 10 seconds of updates.
	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	// Then a 50-second gap (well over threshold).
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(60*time.Second), 2)

	health := fhm.Health("NYSE", base.Add(60*time.Second))
	if health.SLAStatus != "violation" {
		t.Errorf("SLAStatus: got %s, want violation", health.SLAStatus)
	}
	// Uptime should be well below 99.9% (only ~17% uptime with 50s gap in 60s).
	if health.UptimePct > 50.0 {
		t.Errorf("UptimePct: got %f, want < 50.0", health.UptimePct)
	}
}

func TestFeedHealthMonitor_UptimeCalculation(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	// Phase 1: regular 1s updates for first 40 seconds (no gaps).
	seq := int64(1)
	for i := 0; i < 40; i++ {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), seq)
		seq++
	}
	// Phase 2: 10s gap (from t=39s to t=49s).
	// Phase 3: resume regular updates from t=49s to t=100s.
	for i := 49; i <= 100; i++ {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), seq)
		seq++
	}

	health := fhm.Health("NYSE", base.Add(100*time.Second))
	// Expected: 100s total, 10s gap -> 90% uptime.
	if math.Abs(health.UptimePct-90.0) > 2.0 {
		t.Errorf("UptimePct: got %f, want ~90.0", health.UptimePct)
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — alerts
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_Alerts(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 5 * time.Second
	cfg.StaleThreshold = 5 * time.Second
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(1*time.Second), 2)
	// Sequence gap.
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(2*time.Second), 10)
	// Time gap.
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(20*time.Second), 11)

	// Check staleness to trigger stale alert.
	fhm.CheckStaleness("NYSE", base.Add(30*time.Second))

	alerts := fhm.Alerts()
	if len(alerts) < 2 {
		t.Fatalf("expected >= 2 alerts, got %d", len(alerts))
	}

	// Should have sequence gap and data gap alerts.
	typeMap := make(map[FeedHealthAlertType]int)
	for _, a := range alerts {
		typeMap[a.Type]++
	}
	if typeMap[AlertSequenceGap] < 1 {
		t.Error("expected at least 1 sequence gap alert")
	}
	if typeMap[AlertDataGap] < 1 {
		t.Error("expected at least 1 data gap alert")
	}
}

func TestFeedHealthMonitor_ClearAlerts(t *testing.T) {
	cfg := DefaultFeedHealthConfig()
	cfg.GapAlertThreshold = 1 * time.Second
	fhm := NewFeedHealthMonitor(cfg)

	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)
	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(5*time.Second), 5) // gap

	if len(fhm.Alerts()) == 0 {
		t.Fatal("expected alerts before clear")
	}

	fhm.ClearAlerts()
	if len(fhm.Alerts()) != 0 {
		t.Errorf("expected 0 alerts after clear, got %d", len(fhm.Alerts()))
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — multiple vendors
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_MultipleVendors(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)
	fhm.RecordUpdate("NASDAQ", "MSFT", base, 1)
	fhm.RecordUpdate("BATS", "GOOG", base, 1)

	vendors := fhm.Vendors()
	if len(vendors) != 3 {
		t.Fatalf("Vendors: got %d, want 3", len(vendors))
	}
}

// ---------------------------------------------------------------------------
// Tests: FeedHealthMonitor — edge cases
// ---------------------------------------------------------------------------

func TestFeedHealthMonitor_SingleUpdate(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 1)

	health := fhm.Health("NYSE", base.Add(1*time.Second))
	if health.TotalUpdates != 1 {
		t.Errorf("TotalUpdates: got %d, want 1", health.TotalUpdates)
	}
	if health.SymbolCount != 1 {
		t.Errorf("SymbolCount: got %d, want 1", health.SymbolCount)
	}
}

func TestFeedHealthMonitor_ZeroSequenceNum(t *testing.T) {
	// Sequence number 0 should not trigger gap detection.
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	fhm.RecordUpdate("NYSE", "AAPL", base, 0) // seq 0
	fhm.RecordUpdate("NYSE", "AAPL", base.Add(1*time.Second), 0) // seq 0

	health := fhm.Health("NYSE", base.Add(2*time.Second))
	if len(health.SeqGaps) != 0 {
		t.Errorf("expected 0 seq gaps with zero seq nums, got %d", len(health.SeqGaps))
	}
}

func TestFeedHealthMonitor_MultipleSequenceGaps(t *testing.T) {
	fhm := NewFeedHealthMonitor(DefaultFeedHealthConfig())
	base := time.Date(2024, 6, 15, 14, 0, 0, 0, time.UTC)

	seqs := []int64{1, 2, 5, 6, 10}
	for i, seq := range seqs {
		fhm.RecordUpdate("NYSE", "AAPL", base.Add(time.Duration(i)*time.Second), seq)
	}

	health := fhm.Health("NYSE", base.Add(5*time.Second))
	if len(health.SeqGaps) != 2 {
		t.Fatalf("SeqGaps: got %d, want 2", len(health.SeqGaps))
	}
	// First gap: 3-4, second gap: 7-9.
	if health.SeqGaps[0].From != 3 || health.SeqGaps[0].To != 4 {
		t.Errorf("Gap 1: got %d-%d, want 3-4", health.SeqGaps[0].From, health.SeqGaps[0].To)
	}
	if health.SeqGaps[1].From != 7 || health.SeqGaps[1].To != 9 {
		t.Errorf("Gap 2: got %d-%d, want 7-9", health.SeqGaps[1].From, health.SeqGaps[1].To)
	}
}
