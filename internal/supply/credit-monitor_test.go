package supply

import (
	"testing"
	"time"
)

// ---------- acceptance criteria ----------

func TestCreditMonitor_AcceptanceCriteria_Downgrade(t *testing.T) {
	// Custodian downgraded from A to A- -> alert fires.
	cm := NewCreditMonitor()

	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// Initial state: A rating.
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Custodian1",
		Agency:       AgencySP,
		Rating:       "A",
		CDSSpread:    80,
		Timestamp:    baseTime,
	})

	// Downgrade to A-.
	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Custodian1",
		Agency:       AgencySP,
		Rating:       "A-",
		CDSSpread:    95,
		Timestamp:    baseTime.Add(24 * time.Hour),
	})

	if len(alerts) == 0 {
		t.Fatal("expected at least one alert for downgrade")
	}

	found := false
	for _, a := range alerts {
		if a.EventType == "downgrade" {
			found = true
			if a.OldValue != "A" || a.NewValue != "A-" {
				t.Errorf("downgrade alert: want A -> A-, got %s -> %s", a.OldValue, a.NewValue)
			}
			if a.Severity != "warning" {
				t.Errorf("single-notch downgrade: want severity=warning, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no downgrade alert found")
	}
}

func TestCreditMonitor_AcceptanceCriteria_CDSWidening(t *testing.T) {
	// CDS spread widens 50bp in 1 week -> warning alert.
	cm := NewCreditMonitor()

	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "BrokerX",
		Agency:       AgencyMoodys,
		Rating:       "BBB",
		CDSSpread:    100,
		Timestamp:    baseTime,
	})

	// 5 days later, CDS widens by 50bp.
	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "BrokerX",
		Agency:       AgencyMoodys,
		Rating:       "BBB",
		CDSSpread:    150,
		Timestamp:    baseTime.Add(5 * 24 * time.Hour),
	})

	found := false
	for _, a := range alerts {
		if a.EventType == "cds_widening" {
			found = true
			if a.Severity != "warning" {
				t.Errorf("50bp widening: want severity=warning, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no CDS widening alert found")
	}
}

func TestCreditMonitor_AcceptanceCriteria_ConsecutiveDelays(t *testing.T) {
	// Three consecutive settlement delays -> operational alert.
	cm := NewCreditMonitor()

	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// First two delays: no alert yet (threshold=3).
	alerts1 := cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "CustodianY", SettlementDelayed: true, Timestamp: baseTime,
	})
	if len(alerts1) != 0 {
		t.Errorf("first delay: want 0 alerts, got %d", len(alerts1))
	}

	alerts2 := cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "CustodianY", SettlementDelayed: true, Timestamp: baseTime.Add(24 * time.Hour),
	})
	if len(alerts2) != 0 {
		t.Errorf("second delay: want 0 alerts, got %d", len(alerts2))
	}

	// Third delay triggers alert.
	alerts3 := cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "CustodianY", SettlementDelayed: true, Timestamp: baseTime.Add(48 * time.Hour),
	})

	found := false
	for _, a := range alerts3 {
		if a.EventType == "operational" {
			found = true
			if a.Severity != "warning" {
				t.Errorf("3 consecutive delays: want severity=warning, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no operational alert for 3 consecutive delays")
	}
}

// ---------- rating change detection ----------

func TestCreditMonitor_RatingUpgrade(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "ImproverCo",
		Agency:       AgencySP,
		Rating:       "BBB",
		Timestamp:    baseTime,
	})

	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "ImproverCo",
		Agency:       AgencySP,
		Rating:       "BBB+",
		Timestamp:    baseTime.Add(30 * 24 * time.Hour),
	})

	found := false
	for _, a := range alerts {
		if a.EventType == "upgrade" {
			found = true
			if a.Severity != "info" {
				t.Errorf("upgrade: want severity=info, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no upgrade alert found")
	}
}

func TestCreditMonitor_MultiNotchDowngrade(t *testing.T) {
	// 3+ notch downgrade should be critical.
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "FallenAngel",
		Agency:       AgencyFitch,
		Rating:       "A",
		Timestamp:    baseTime,
	})

	// A(16) -> BB+(11) = 5 notches.
	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "FallenAngel",
		Agency:       AgencyFitch,
		Rating:       "BB+",
		Timestamp:    baseTime.Add(24 * time.Hour),
	})

	found := false
	for _, a := range alerts {
		if a.EventType == "downgrade" {
			found = true
			if a.Severity != "critical" {
				t.Errorf("5-notch downgrade: want severity=critical, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no downgrade alert for multi-notch drop")
	}
}

// ---------- watch list ----------

func TestCreditMonitor_WatchList(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "WatchedCo",
		Agency:       AgencySP,
		Rating:       "BBB",
		OnWatchList:  false,
		Timestamp:    baseTime,
	})

	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "WatchedCo",
		Agency:       AgencySP,
		Rating:       "BBB",
		OnWatchList:  true,
		Timestamp:    baseTime.Add(24 * time.Hour),
	})

	found := false
	for _, a := range alerts {
		if a.EventType == "watch_list" {
			found = true
			if a.Severity != "warning" {
				t.Errorf("watch list: want severity=warning, got %s", a.Severity)
			}
		}
	}
	if !found {
		t.Error("no watch list alert")
	}
}

// ---------- CDS severity ----------

func TestCDSWideningSeverity(t *testing.T) {
	tests := []struct {
		bp   float64
		want string
	}{
		{50, "warning"},
		{99, "warning"},
		{100, "warning"},
		{200, "critical"},
		{500, "critical"},
	}

	for _, tt := range tests {
		got := cdsWideningSeverity(tt.bp)
		if got != tt.want {
			t.Errorf("cdsWideningSeverity(%.0f): got %s, want %s", tt.bp, got, tt.want)
		}
	}
}

// ---------- operational severity ----------

func TestOperationalSeverity(t *testing.T) {
	tests := []struct {
		delays int
		want   string
	}{
		{1, "info"},
		{2, "info"},
		{3, "warning"},
		{4, "warning"},
		{5, "critical"},
		{10, "critical"},
	}

	for _, tt := range tests {
		got := operationalSeverity(tt.delays)
		if got != tt.want {
			t.Errorf("operationalSeverity(%d): got %s, want %s", tt.delays, got, tt.want)
		}
	}
}

// ---------- rating ordinal ----------

func TestRatingToOrdinal(t *testing.T) {
	tests := []struct {
		rating string
		want   int
	}{
		{"AAA", 21},
		{"A+", 17},
		{"A", 16},
		{"A-", 15},
		{"BBB", 13},
		{"BB+", 11},
		{"BB", 10},
		{"D", 0},
		{"INVALID", -1},
	}

	for _, tt := range tests {
		got := ratingToOrdinal(tt.rating)
		if got != tt.want {
			t.Errorf("ratingToOrdinal(%s): got %d, want %d", tt.rating, got, tt.want)
		}
	}
}

// ---------- alert queries ----------

func TestAlerts_SortedByTimestamp(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// Generate multiple alerts across time.
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "A", Agency: AgencySP, Rating: "A", Timestamp: baseTime,
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "A", Agency: AgencySP, Rating: "A-", Timestamp: baseTime.Add(24 * time.Hour),
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "A", Agency: AgencySP, Rating: "BBB+", Timestamp: baseTime.Add(48 * time.Hour),
	})

	alerts := cm.Alerts()
	if len(alerts) < 2 {
		t.Fatalf("want >= 2 alerts, got %d", len(alerts))
	}

	// Verify sorted descending by timestamp.
	for i := 1; i < len(alerts); i++ {
		if alerts[i].Timestamp.After(alerts[i-1].Timestamp) {
			t.Errorf("alerts not sorted descending: [%d]=%v after [%d]=%v",
				i, alerts[i].Timestamp, i-1, alerts[i-1].Timestamp)
		}
	}
}

func TestAlertsBySeverity(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "A", Agency: AgencySP, Rating: "A", Timestamp: baseTime,
	})
	// Multi-notch downgrade = critical.
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "A", Agency: AgencySP, Rating: "BB", Timestamp: baseTime.Add(24 * time.Hour),
	})

	criticals := cm.AlertsBySeverity("critical")
	if len(criticals) == 0 {
		t.Error("expected at least 1 critical alert")
	}
	for _, a := range criticals {
		if a.Severity != "critical" {
			t.Errorf("filtered alert has severity=%s, want critical", a.Severity)
		}
	}
}

// ---------- credit trend ----------

func TestCreditTrend(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// No history -> stable.
	if trend := cm.CreditTrend("Empty"); trend != "stable" {
		t.Errorf("no history: want stable, got %s", trend)
	}

	// Deteriorating: A -> A- -> BBB+.
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Declining", Agency: AgencySP, Rating: "A", Timestamp: baseTime,
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Declining", Agency: AgencySP, Rating: "A-", Timestamp: baseTime.Add(24 * time.Hour),
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Declining", Agency: AgencySP, Rating: "BBB+", Timestamp: baseTime.Add(48 * time.Hour),
	})

	if trend := cm.CreditTrend("Declining"); trend != "deteriorating" {
		t.Errorf("declining: want deteriorating, got %s", trend)
	}

	// Improving: BBB -> BBB+ -> A-.
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Rising", Agency: AgencySP, Rating: "BBB", Timestamp: baseTime,
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Rising", Agency: AgencySP, Rating: "A-", Timestamp: baseTime.Add(48 * time.Hour),
	})

	if trend := cm.CreditTrend("Rising"); trend != "improving" {
		t.Errorf("rising: want improving, got %s", trend)
	}
}

// ---------- latest credit ----------

func TestLatestCredit(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// No data.
	_, ok := cm.LatestCredit("NoData")
	if ok {
		t.Error("expected no data")
	}

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "X", Agency: AgencySP, Rating: "A", CDSSpread: 80, Timestamp: baseTime,
	})
	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "X", Agency: AgencySP, Rating: "A-", CDSSpread: 95, Timestamp: baseTime.Add(24 * time.Hour),
	})

	latest, ok := cm.LatestCredit("X")
	if !ok {
		t.Fatal("expected data")
	}
	if latest.Rating != "A-" {
		t.Errorf("latest rating: want A-, got %s", latest.Rating)
	}
	if latest.CDSSpread != 95 {
		t.Errorf("latest CDS: want 95, got %.0f", latest.CDSSpread)
	}
}

// ---------- uptime degradation ----------

func TestUptimeDegradation(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "UptimeCo",
		UptimePct:    99.9,
		Timestamp:    baseTime,
	})

	alerts := cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "UptimeCo",
		UptimePct:    98.5,
		Timestamp:    baseTime.Add(24 * time.Hour),
	})

	found := false
	for _, a := range alerts {
		if a.EventType == "operational" {
			found = true
		}
	}
	if !found {
		t.Error("expected uptime degradation alert")
	}
}

// ---------- no alert for same rating ----------

func TestNoAlertForSameRating(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Stable", Agency: AgencySP, Rating: "A", Timestamp: baseTime,
	})

	alerts := cm.IngestCreditSnapshot(CreditSnapshot{
		Counterparty: "Stable", Agency: AgencySP, Rating: "A", Timestamp: baseTime.Add(24 * time.Hour),
	})

	for _, a := range alerts {
		if a.EventType == "downgrade" || a.EventType == "upgrade" {
			t.Errorf("unexpected rating change alert: %s", a.EventType)
		}
	}
}

// ---------- delay reset ----------

func TestConsecutiveDelayReset(t *testing.T) {
	cm := NewCreditMonitor()
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// Two delays.
	cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "ResetCo", SettlementDelayed: true, Timestamp: baseTime,
	})
	cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "ResetCo", SettlementDelayed: true, Timestamp: baseTime.Add(24 * time.Hour),
	})

	// On-time: resets the streak.
	cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "ResetCo", SettlementDelayed: false, Timestamp: baseTime.Add(48 * time.Hour),
	})

	// Two more delays: total consecutive is 2, not 4.
	cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "ResetCo", SettlementDelayed: true, Timestamp: baseTime.Add(72 * time.Hour),
	})
	alerts := cm.IngestOperationalSnapshot(OperationalSnapshot{
		Counterparty: "ResetCo", SettlementDelayed: true, Timestamp: baseTime.Add(96 * time.Hour),
	})

	// Should NOT trigger (only 2 consecutive after reset, threshold=3).
	for _, a := range alerts {
		if a.EventType == "operational" && a.Counterparty == "ResetCo" {
			t.Error("unexpected operational alert: streak should have been reset")
		}
	}
}
