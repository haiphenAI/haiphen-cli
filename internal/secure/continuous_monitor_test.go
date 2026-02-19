package secure

import (
	"sync"
	"testing"
	"time"
)

// ---------- basic tests ----------

func TestContinuousMonitor_Basic(t *testing.T) {
	baseline := RedisSecurityBaseline()
	monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

	t.Run("compliant snapshot produces no alerts", func(t *testing.T) {
		snapshot := InfraSnapshot{
			Timestamp: time.Now(),
			Source:    "redis",
			Controls:  baseline.Controls, // Exact match.
		}
		alerts := monitor.RecordSnapshot(snapshot)
		if len(alerts) != 0 {
			t.Errorf("compliant snapshot should produce 0 alerts, got %d", len(alerts))
		}
	})

	t.Run("drift detected when protected-mode changes", func(t *testing.T) {
		controls := copyMap(baseline.Controls)
		controls["protected-mode"] = "no" // Drift!

		snapshot := InfraSnapshot{
			Timestamp: time.Now(),
			Source:    "redis",
			Controls:  controls,
		}
		alerts := monitor.RecordSnapshot(snapshot)
		if len(alerts) == 0 {
			t.Fatal("expected drift alert for protected-mode change")
		}

		found := false
		for _, a := range alerts {
			if a.Control == "protected-mode" {
				found = true
				if a.Baseline != "yes" {
					t.Errorf("baseline = %q, want yes", a.Baseline)
				}
				if a.Current != "no" {
					t.Errorf("current = %q, want no", a.Current)
				}
				if a.Severity != "CRITICAL" {
					t.Errorf("severity = %q, want CRITICAL", a.Severity)
				}
			}
		}
		if !found {
			t.Error("expected alert for protected-mode control")
		}
	})
}

// ---------- edge case tests ----------

func TestContinuousMonitor_EdgeCase(t *testing.T) {
	t.Run("multiple baselines checked simultaneously", func(t *testing.T) {
		monitor := NewContinuousMonitor([]SecurityBaseline{
			RedisSecurityBaseline(),
			TLSSecurityBaseline(),
		})

		controls := make(map[string]string)
		// Redis drift.
		controls["protected-mode"] = "no"
		// TLS drift.
		controls["min-tls-version"] = "1.0"

		snapshot := InfraSnapshot{
			Timestamp: time.Now(),
			Controls:  controls,
		}
		alerts := monitor.RecordSnapshot(snapshot)
		if len(alerts) < 2 {
			t.Errorf("expected at least 2 drift alerts, got %d", len(alerts))
		}
	})

	t.Run("empty snapshot produces no alerts for missing controls", func(t *testing.T) {
		monitor := NewContinuousMonitor([]SecurityBaseline{RedisSecurityBaseline()})
		snapshot := InfraSnapshot{
			Timestamp: time.Now(),
			Controls:  map[string]string{},
		}
		alerts := monitor.RecordSnapshot(snapshot)
		if len(alerts) != 0 {
			t.Errorf("empty snapshot should produce 0 alerts, got %d (only drift, not missing)", len(alerts))
		}
	})

	t.Run("alert callback invoked on drift", func(t *testing.T) {
		baseline := RedisSecurityBaseline()
		monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

		var callbackAlerts []DriftAlert
		var mu sync.Mutex
		monitor.AlertCallback = func(alert DriftAlert) {
			mu.Lock()
			defer mu.Unlock()
			callbackAlerts = append(callbackAlerts, alert)
		}

		controls := copyMap(baseline.Controls)
		controls["protected-mode"] = "no"

		monitor.RecordSnapshot(InfraSnapshot{
			Timestamp: time.Now(),
			Controls:  controls,
		})

		mu.Lock()
		count := len(callbackAlerts)
		mu.Unlock()

		if count == 0 {
			t.Error("callback should have been invoked")
		}
	})

	t.Run("snapshot history capped at max", func(t *testing.T) {
		monitor := NewContinuousMonitor(nil)
		monitor.maxHistory = 5

		for i := 0; i < 10; i++ {
			monitor.RecordSnapshot(InfraSnapshot{
				Timestamp: time.Now(),
				Controls:  map[string]string{"key": "value"},
			})
		}

		snaps := monitor.GetSnapshots()
		if len(snaps) > 5 {
			t.Errorf("snapshots = %d, should be capped at 5", len(snaps))
		}
	})
}

// ---------- compliance check ----------

func TestCheckCompliance(t *testing.T) {
	baseline := RedisSecurityBaseline()
	monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

	t.Run("fully compliant", func(t *testing.T) {
		report := monitor.CheckCompliance(InfraSnapshot{
			Timestamp: time.Now(),
			Controls:  baseline.Controls,
		})
		if !report.Compliant {
			t.Error("fully compliant snapshot should report Compliant=true")
		}
		if report.TotalDrifted != 0 {
			t.Errorf("TotalDrifted = %d, want 0", report.TotalDrifted)
		}
	})

	t.Run("drifted report", func(t *testing.T) {
		controls := copyMap(baseline.Controls)
		controls["protected-mode"] = "no"
		controls["requirepass"] = "unset"

		report := monitor.CheckCompliance(InfraSnapshot{
			Timestamp: time.Now(),
			Controls:  controls,
		})
		if report.Compliant {
			t.Error("drifted snapshot should report Compliant=false")
		}
		if report.TotalDrifted < 2 {
			t.Errorf("TotalDrifted = %d, want >= 2", report.TotalDrifted)
		}
	})
}

// ---------- evidence report ----------

func TestGenerateEvidenceReport(t *testing.T) {
	baseline := RedisSecurityBaseline()
	monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

	controls := copyMap(baseline.Controls)
	controls["protected-mode"] = "no" // Drift.

	report := monitor.GenerateEvidenceReport(InfraSnapshot{
		Timestamp: time.Now(),
		Controls:  controls,
	})

	if report.GeneratedAt == "" {
		t.Error("GeneratedAt should be set")
	}
	if report.SnapshotHash == "" {
		t.Error("SnapshotHash should be set")
	}
	if len(report.ControlChecks) == 0 {
		t.Error("expected control checks")
	}

	// Find the drift entry.
	var driftFound bool
	for _, cc := range report.ControlChecks {
		if cc.ControlID == "protected-mode" {
			driftFound = true
			if cc.Status != "drift" {
				t.Errorf("protected-mode status = %q, want drift", cc.Status)
			}
			if cc.Expected != "yes" {
				t.Errorf("protected-mode expected = %q, want yes", cc.Expected)
			}
			if cc.Actual != "no" {
				t.Errorf("protected-mode actual = %q, want no", cc.Actual)
			}
		}
	}
	if !driftFound {
		t.Error("expected protected-mode drift in evidence report")
	}

	if report.CompliancePct == 100 {
		t.Error("CompliancePct should be < 100 with drift")
	}
}

// ---------- severity tests ----------

func TestDriftSeverity(t *testing.T) {
	tests := []struct {
		control  string
		expected string
		current  string
		want     string
	}{
		{"protected-mode", "yes", "no", "CRITICAL"},
		{"requirepass", "set", "unset", "CRITICAL"},
		{"anonymous-auth", "false", "true", "CRITICAL"},
		{"encryption-at-rest", "enabled", "disabled", "CRITICAL"},
		{"audit-log-enabled", "true", "false", "HIGH"},
		{"maxmemory-policy", "noeviction", "allkeys-lru", "MEDIUM"},
	}

	for _, tt := range tests {
		t.Run(tt.control, func(t *testing.T) {
			got := driftSeverity(tt.control, tt.expected, tt.current)
			if got != tt.want {
				t.Errorf("driftSeverity(%q, %q, %q) = %q, want %q",
					tt.control, tt.expected, tt.current, got, tt.want)
			}
		})
	}
}

// ---------- baselines ----------

func TestRedisSecurityBaseline(t *testing.T) {
	b := RedisSecurityBaseline()
	if b.Name != "redis-security" {
		t.Errorf("Name = %q", b.Name)
	}
	if len(b.Controls) == 0 {
		t.Error("should have controls")
	}
	if b.Controls["protected-mode"] != "yes" {
		t.Error("protected-mode baseline should be yes")
	}
}

func TestKubernetesSecurityBaseline(t *testing.T) {
	b := KubernetesSecurityBaseline()
	if b.Name != "kubernetes-security" {
		t.Errorf("Name = %q", b.Name)
	}
	if len(b.Controls) == 0 {
		t.Error("should have controls")
	}
}

func TestTLSSecurityBaseline(t *testing.T) {
	b := TLSSecurityBaseline()
	if b.Name != "tls-security" {
		t.Errorf("Name = %q", b.Name)
	}
	if b.Controls["min-tls-version"] != "1.2" {
		t.Error("min-tls-version baseline should be 1.2")
	}
}

// ---------- acceptance criteria ----------

func TestAcceptance_DetectRedisConfigChange(t *testing.T) {
	baseline := RedisSecurityBaseline()
	monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

	// Simulate config change: protected-mode=yes -> protected-mode=no.
	controls := copyMap(baseline.Controls)
	controls["protected-mode"] = "no"

	alerts := monitor.RecordSnapshot(InfraSnapshot{
		Timestamp: time.Now(),
		Controls:  controls,
	})

	if len(alerts) == 0 {
		t.Fatal("should detect protected-mode change")
	}

	var alert *DriftAlert
	for i, a := range alerts {
		if a.Control == "protected-mode" {
			alert = &alerts[i]
			break
		}
	}
	if alert == nil {
		t.Fatal("expected alert for protected-mode")
	}
	if alert.Baseline != "yes" {
		t.Errorf("baseline = %q, want yes", alert.Baseline)
	}
	if alert.Current != "no" {
		t.Errorf("current = %q, want no", alert.Current)
	}
	if alert.Remediation == "" {
		t.Error("remediation should not be empty")
	}
}

func TestAcceptance_GenerateComplianceDriftReport(t *testing.T) {
	baseline := RedisSecurityBaseline()
	monitor := NewContinuousMonitor([]SecurityBaseline{baseline})

	before := copyMap(baseline.Controls) // Compliant state.
	after := copyMap(baseline.Controls)
	after["protected-mode"] = "no" // Drift!

	// Record compliant state.
	compliantAlerts := monitor.RecordSnapshot(InfraSnapshot{
		Timestamp: time.Now(),
		Controls:  before,
	})
	if len(compliantAlerts) != 0 {
		t.Errorf("compliant state should produce 0 alerts, got %d", len(compliantAlerts))
	}

	// Record drifted state.
	driftAlerts := monitor.RecordSnapshot(InfraSnapshot{
		Timestamp: time.Now(),
		Controls:  after,
	})
	if len(driftAlerts) == 0 {
		t.Fatal("drifted state should produce alerts")
	}

	// Generate evidence report.
	evidence := monitor.GenerateEvidenceReport(InfraSnapshot{
		Timestamp: time.Now(),
		Controls:  after,
	})
	if evidence.CompliancePct >= 100 {
		t.Error("should show less than 100% compliance with drift")
	}
}

// ---------- helper ----------

func copyMap(m map[string]string) map[string]string {
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
