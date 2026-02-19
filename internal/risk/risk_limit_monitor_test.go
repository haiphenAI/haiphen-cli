package risk

import (
	"sync"
	"testing"
)

// ---------- Risk Limit Monitor tests ----------

func TestRiskLimitMonitor_Basic(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR 95%", Threshold: 100000, WarningPct: 0.80},
		{Type: LimitPositionConcentration, Name: "Max Position", Threshold: 0.25, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	positions := []Position{
		{Symbol: "AAPL", Weight: 0.4, Volatility: 0.25, CurrentValue: 40000, Sector: "tech"},
		{Symbol: "MSFT", Weight: 0.3, Volatility: 0.20, CurrentValue: 30000, Sector: "tech"},
		{Symbol: "XOM", Weight: 0.3, Volatility: 0.18, CurrentValue: 30000, Sector: "energy"},
	}
	varReport := &VaRReport{VaR: 50000} // Under limit.

	result := monitor.UpdatePositions(positions, varReport)

	if len(result.Limits) != 2 {
		t.Errorf("expected 2 limits, got %d", len(result.Limits))
	}

	// VaR 50000 / 100000 = 50%, should be OK.
	if result.Limits[0].Status != "OK" {
		t.Errorf("VaR limit status = %s, expected OK", result.Limits[0].Status)
	}

	// Max position weight: 40000/100000 = 0.40, threshold 0.25 -> HARD LIMIT.
	if result.Limits[1].Status != "HARD_LIMIT" {
		t.Errorf("Position concentration status = %s, expected HARD_LIMIT", result.Limits[1].Status)
	}

	if !result.AnyBreached {
		t.Error("expected AnyBreached to be true")
	}
	if !result.AnyHard {
		t.Error("expected AnyHard to be true (position concentration)")
	}
}

func TestRiskLimitMonitor_WarningThreshold(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR", Threshold: 100000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	// VaR at 82000 = 82% -> WARNING.
	positions := []Position{
		{Symbol: "X", Weight: 1.0, Volatility: 0.20, CurrentValue: 100000},
	}
	result := monitor.UpdatePositions(positions, &VaRReport{VaR: 82000})

	if result.Limits[0].Status != "WARNING" {
		t.Errorf("expected WARNING, got %s", result.Limits[0].Status)
	}
	if len(result.Alerts) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(result.Alerts))
	}
	if result.Alerts[0].Type != AlertWarning {
		t.Errorf("alert type = %v, expected WARNING", result.Alerts[0].Type)
	}
}

func TestRiskLimitMonitor_HardLimit(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR", Threshold: 100000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	// VaR at 101000 = 101% -> HARD LIMIT.
	positions := []Position{
		{Symbol: "X", Weight: 1.0, Volatility: 0.20, CurrentValue: 100000},
	}
	result := monitor.UpdatePositions(positions, &VaRReport{VaR: 101000})

	if result.Limits[0].Status != "HARD_LIMIT" {
		t.Errorf("expected HARD_LIMIT, got %s", result.Limits[0].Status)
	}
	if !result.AnyHard {
		t.Error("expected AnyHard = true")
	}
	if len(result.Alerts) != 1 {
		t.Errorf("expected 1 alert, got %d", len(result.Alerts))
	}
}

func TestRiskLimitMonitor_AlertEscalation(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR", Threshold: 100000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)
	positions := []Position{
		{Symbol: "X", Weight: 1.0, Volatility: 0.20, CurrentValue: 100000},
	}

	// First: warning at 82000.
	r1 := monitor.UpdatePositions(positions, &VaRReport{VaR: 82000})
	if len(r1.Alerts) != 1 {
		t.Fatalf("expected 1 alert on first warning, got %d", len(r1.Alerts))
	}

	// Second: still at warning level (no new alert since level unchanged).
	r2 := monitor.UpdatePositions(positions, &VaRReport{VaR: 85000})
	if len(r2.Alerts) != 0 {
		t.Errorf("expected 0 new alerts (same level), got %d", len(r2.Alerts))
	}

	// Third: escalate to hard limit.
	r3 := monitor.UpdatePositions(positions, &VaRReport{VaR: 101000})
	if len(r3.Alerts) != 1 {
		t.Fatalf("expected 1 alert on escalation, got %d", len(r3.Alerts))
	}
	if r3.Alerts[0].Type != AlertHard {
		t.Errorf("expected HARD_LIMIT alert, got %v", r3.Alerts[0].Type)
	}
}

func TestRiskLimitMonitor_ResetAfterReduction(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR", Threshold: 100000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)
	positions := []Position{
		{Symbol: "X", Weight: 1.0, Volatility: 0.20, CurrentValue: 100000},
	}

	// Trigger hard limit.
	monitor.UpdatePositions(positions, &VaRReport{VaR: 105000})

	// Reset (simulating position reduction).
	monitor.Reset()

	// Now back to OK.
	r := monitor.UpdatePositions(positions, &VaRReport{VaR: 50000})
	if r.Limits[0].Status != "OK" {
		t.Errorf("expected OK after reset, got %s", r.Limits[0].Status)
	}
}

func TestRiskLimitMonitor_SectorExposure(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitSectorExposure, Name: "Tech Exposure", Threshold: 0.40, WarningPct: 0.80, Sector: "tech"},
	}
	monitor := NewRiskLimitMonitor(limits)

	positions := []Position{
		{Symbol: "AAPL", Weight: 0.3, Volatility: 0.25, CurrentValue: 30000, Sector: "tech"},
		{Symbol: "MSFT", Weight: 0.3, Volatility: 0.20, CurrentValue: 30000, Sector: "tech"},
		{Symbol: "XOM", Weight: 0.4, Volatility: 0.18, CurrentValue: 40000, Sector: "energy"},
	}

	result := monitor.UpdatePositions(positions, nil)

	// Tech sector = (30000 + 30000) / 100000 = 0.60, threshold 0.40 -> HARD LIMIT.
	if result.Limits[0].Status != "HARD_LIMIT" {
		t.Errorf("expected HARD_LIMIT for tech sector, got %s", result.Limits[0].Status)
	}
}

func TestRiskLimitMonitor_GrossExposure(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitGrossExposure, Name: "Gross Exposure", Threshold: 200000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	positions := []Position{
		{Symbol: "AAPL", CurrentValue: 100000, Sector: "tech"},
		{Symbol: "SPY_SHORT", CurrentValue: -50000, Sector: "index"},
	}

	result := monitor.UpdatePositions(positions, nil)

	// Gross = |100000| + |-50000| = 150000. 150000/200000 = 75% -> OK.
	if result.Limits[0].Status != "OK" {
		t.Errorf("expected OK, got %s (value: %f)", result.Limits[0].Status, result.Limits[0].CurrentValue)
	}
}

func TestRiskLimitMonitor_CallbackFired(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "VaR Limit", Threshold: 100000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	var mu sync.Mutex
	var receivedAlerts []Alert
	monitor.OnAlert(func(a Alert) {
		mu.Lock()
		receivedAlerts = append(receivedAlerts, a)
		mu.Unlock()
	})

	positions := []Position{
		{Symbol: "X", Weight: 1.0, Volatility: 0.20, CurrentValue: 100000},
	}
	monitor.UpdatePositions(positions, &VaRReport{VaR: 105000})

	mu.Lock()
	defer mu.Unlock()
	if len(receivedAlerts) != 1 {
		t.Errorf("expected callback to fire once, fired %d times", len(receivedAlerts))
	}
	if receivedAlerts[0].Type != AlertHard {
		t.Errorf("expected HARD_LIMIT alert in callback, got %v", receivedAlerts[0].Type)
	}
}

func TestRiskLimitMonitor_MultipleLimits(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "Portfolio VaR", Threshold: 100000, WarningPct: 0.80},
		{Type: LimitPositionConcentration, Name: "Max Position", Threshold: 0.30, WarningPct: 0.80},
		{Type: LimitGrossExposure, Name: "Gross", Threshold: 500000, WarningPct: 0.80},
	}
	monitor := NewRiskLimitMonitor(limits)

	positions := []Position{
		{Symbol: "A", Weight: 0.5, Volatility: 0.20, CurrentValue: 200000, Sector: "tech"},
		{Symbol: "B", Weight: 0.5, Volatility: 0.15, CurrentValue: 200000, Sector: "finance"},
	}

	result := monitor.UpdatePositions(positions, &VaRReport{VaR: 85000})

	// VaR: 85000/100000 = 85% -> WARNING
	// Concentration: 0.50 / 0.30 = 167% -> HARD
	// Gross: 400000/500000 = 80% -> WARNING (exactly at threshold)
	statuses := map[string]string{}
	for _, l := range result.Limits {
		statuses[l.Name] = l.Status
	}

	if statuses["Portfolio VaR"] != "WARNING" {
		t.Errorf("VaR status = %s, expected WARNING", statuses["Portfolio VaR"])
	}
	if statuses["Max Position"] != "HARD_LIMIT" {
		t.Errorf("Position status = %s, expected HARD_LIMIT", statuses["Max Position"])
	}
	if statuses["Gross"] != "WARNING" {
		t.Errorf("Gross status = %s, expected WARNING (80%%)", statuses["Gross"])
	}
}

func TestRiskLimitMonitor_DefaultWarningPct(t *testing.T) {
	// WarningPct of 0 should default to 0.80.
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "VaR", Threshold: 100000, WarningPct: 0},
	}
	monitor := NewRiskLimitMonitor(limits)

	if monitor.limits[0].WarningPct != 0.80 {
		t.Errorf("default WarningPct = %f, expected 0.80", monitor.limits[0].WarningPct)
	}
}

func TestRiskLimitMonitor_GetAlerts(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "VaR", Threshold: 100000},
	}
	monitor := NewRiskLimitMonitor(limits)
	pos := []Position{{Symbol: "X", Volatility: 0.2, CurrentValue: 100000}}

	monitor.UpdatePositions(pos, &VaRReport{VaR: 85000})
	monitor.UpdatePositions(pos, &VaRReport{VaR: 105000})

	alerts := monitor.GetAlerts()
	if len(alerts) != 2 {
		t.Errorf("expected 2 historical alerts, got %d", len(alerts))
	}
}

func TestRiskLimitMonitor_EdgeCase_ZeroThreshold(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "VaR", Threshold: 0},
	}
	monitor := NewRiskLimitMonitor(limits)
	pos := []Position{{Symbol: "X", Volatility: 0.2, CurrentValue: 100000}}

	// Should not panic with zero threshold.
	result := monitor.UpdatePositions(pos, &VaRReport{VaR: 1000})
	if result == nil {
		t.Error("result should not be nil")
	}
}

func TestRiskLimitMonitor_EdgeCase_NoPositions(t *testing.T) {
	limits := []RiskLimit{
		{Type: LimitVaR, Name: "VaR", Threshold: 100000},
	}
	monitor := NewRiskLimitMonitor(limits)

	result := monitor.UpdatePositions(nil, nil)
	if result == nil {
		t.Error("result should not be nil")
	}
	if result.Limits[0].CurrentValue != 0 {
		t.Errorf("expected 0 VaR with no positions, got %f", result.Limits[0].CurrentValue)
	}
}
