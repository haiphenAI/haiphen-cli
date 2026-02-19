package secure

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- domain types ----------

// ControlState represents the current value of a security control.
type ControlState struct {
	ControlID string `json:"control_id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
}

// SecurityBaseline is the expected configuration for a set of controls.
type SecurityBaseline struct {
	Name     string            `json:"name"`
	Version  string            `json:"version"`
	Controls map[string]string `json:"controls"` // key -> expected value
}

// MonitorConfig configures the continuous monitor.
type MonitorConfig struct {
	PollInterval time.Duration `json:"poll_interval"`
	AlertOnDrift bool          `json:"alert_on_drift"`
	Baselines    []SecurityBaseline `json:"baselines"`
}

// DriftAlert is emitted when a control drifts from its baseline.
type DriftAlert struct {
	AlertID      string    `json:"alert_id"`
	Control      string    `json:"control"`
	Baseline     string    `json:"baseline"`
	Current      string    `json:"current"`
	Severity     string    `json:"severity"`
	Remediation  string    `json:"remediation"`
	DetectedAt   time.Time `json:"detected_at"`
	BaselineName string    `json:"baseline_name"`
}

// DriftReport is the aggregate output of a drift detection scan.
type DriftReport struct {
	Alerts       []DriftAlert `json:"alerts"`
	TotalChecked int          `json:"total_checked"`
	TotalDrifted int          `json:"total_drifted"`
	Compliant    bool         `json:"compliant"`
	GeneratedAt  string       `json:"generated_at"`
	BaselineName string       `json:"baseline_name"`
}

// InfraSnapshot is a point-in-time capture of infrastructure state.
type InfraSnapshot struct {
	Timestamp time.Time         `json:"timestamp"`
	Controls  map[string]string `json:"controls"` // key -> current value
	Source    string            `json:"source"`    // e.g. "redis", "k8s", "tls"
}

// ---------- built-in baselines ----------

// RedisSecurityBaseline returns a security baseline for Redis.
func RedisSecurityBaseline() SecurityBaseline {
	return SecurityBaseline{
		Name:    "redis-security",
		Version: "1.0.0",
		Controls: map[string]string{
			"protected-mode":       "yes",
			"requirepass":          "set",
			"bind":                 "127.0.0.1",
			"rename-command-DEBUG": "disabled",
			"rename-command-FLUSHALL": "disabled",
			"rename-command-FLUSHDB":  "disabled",
			"maxmemory-policy":     "noeviction",
			"tls-port":            "6380",
		},
	}
}

// KubernetesSecurityBaseline returns a security baseline for Kubernetes.
func KubernetesSecurityBaseline() SecurityBaseline {
	return SecurityBaseline{
		Name:    "kubernetes-security",
		Version: "1.0.0",
		Controls: map[string]string{
			"anonymous-auth":          "false",
			"audit-log-enabled":       "true",
			"encryption-at-rest":      "enabled",
			"pod-security-policy":     "restricted",
			"network-policy":          "enabled",
			"rbac-enabled":            "true",
			"service-account-automount": "false",
			"seccomp-default":         "RuntimeDefault",
		},
	}
}

// TLSSecurityBaseline returns a security baseline for TLS configuration.
func TLSSecurityBaseline() SecurityBaseline {
	return SecurityBaseline{
		Name:    "tls-security",
		Version: "1.0.0",
		Controls: map[string]string{
			"min-tls-version":  "1.2",
			"hsts-enabled":     "true",
			"hsts-max-age":     "31536000",
			"cert-valid":       "true",
			"cipher-strength":  "strong",
			"ocsp-stapling":    "enabled",
		},
	}
}

// ---------- monitor ----------

// ContinuousMonitor tracks configuration drift from security baselines.
// It stores historical snapshots and detects changes between current state
// and the defined baselines.
type ContinuousMonitor struct {
	mu        sync.RWMutex
	baselines []SecurityBaseline
	snapshots []InfraSnapshot
	alerts    []DriftAlert
	maxHistory int

	// AlertCallback is invoked when drift is detected.
	AlertCallback func(alert DriftAlert)
}

// NewContinuousMonitor creates a continuous monitor with the given baselines.
func NewContinuousMonitor(baselines []SecurityBaseline) *ContinuousMonitor {
	return &ContinuousMonitor{
		baselines:  baselines,
		maxHistory: 100,
	}
}

// AddBaseline adds a security baseline to the monitor.
func (cm *ContinuousMonitor) AddBaseline(baseline SecurityBaseline) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.baselines = append(cm.baselines, baseline)
}

// RecordSnapshot records a new infrastructure state snapshot and checks for drift.
func (cm *ContinuousMonitor) RecordSnapshot(snapshot InfraSnapshot) []DriftAlert {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	// Store snapshot.
	cm.snapshots = append(cm.snapshots, snapshot)
	if len(cm.snapshots) > cm.maxHistory {
		cm.snapshots = cm.snapshots[len(cm.snapshots)-cm.maxHistory:]
	}

	// Check drift against all baselines.
	var newAlerts []DriftAlert
	for _, baseline := range cm.baselines {
		alerts := cm.checkDrift(baseline, snapshot)
		newAlerts = append(newAlerts, alerts...)
	}

	cm.alerts = append(cm.alerts, newAlerts...)

	// Invoke callback.
	if cm.AlertCallback != nil {
		for _, a := range newAlerts {
			cm.AlertCallback(a)
		}
	}

	return newAlerts
}

// CheckCompliance checks the latest snapshot against all baselines.
func (cm *ContinuousMonitor) CheckCompliance(snapshot InfraSnapshot) *DriftReport {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	report := &DriftReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Compliant:   true,
	}

	for _, baseline := range cm.baselines {
		alerts := cm.checkDrift(baseline, snapshot)
		report.TotalChecked += len(baseline.Controls)
		report.TotalDrifted += len(alerts)
		report.Alerts = append(report.Alerts, alerts...)
		if report.BaselineName == "" {
			report.BaselineName = baseline.Name
		} else {
			report.BaselineName += ", " + baseline.Name
		}
	}

	report.Compliant = len(report.Alerts) == 0
	return report
}

// GetAlerts returns all recorded alerts.
func (cm *ContinuousMonitor) GetAlerts() []DriftAlert {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	cp := make([]DriftAlert, len(cm.alerts))
	copy(cp, cm.alerts)
	return cp
}

// GetSnapshots returns all recorded snapshots.
func (cm *ContinuousMonitor) GetSnapshots() []InfraSnapshot {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	cp := make([]InfraSnapshot, len(cm.snapshots))
	copy(cp, cm.snapshots)
	return cp
}

// GenerateEvidenceReport produces an audit-ready evidence report.
func (cm *ContinuousMonitor) GenerateEvidenceReport(snapshot InfraSnapshot) *ComplianceEvidenceReport {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	report := &ComplianceEvidenceReport{
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		SnapshotHash:  hashSnapshot(snapshot),
		ControlChecks: make([]ControlCheck, 0),
	}

	for _, baseline := range cm.baselines {
		for key, expected := range baseline.Controls {
			current, exists := snapshot.Controls[key]
			status := "pass"
			if !exists {
				status = "missing"
				current = "<not set>"
			} else if current != expected {
				status = "drift"
			}

			report.ControlChecks = append(report.ControlChecks, ControlCheck{
				ControlID:    key,
				BaselineName: baseline.Name,
				Expected:     expected,
				Actual:       current,
				Status:       status,
			})
		}
	}

	// Sort by status (drift first, then missing, then pass).
	sort.Slice(report.ControlChecks, func(i, j int) bool {
		return statusPriority(report.ControlChecks[i].Status) < statusPriority(report.ControlChecks[j].Status)
	})

	// Compute compliance percentage.
	total := len(report.ControlChecks)
	passed := 0
	for _, cc := range report.ControlChecks {
		if cc.Status == "pass" {
			passed++
		}
	}
	if total > 0 {
		report.CompliancePct = float64(passed) / float64(total) * 100
	}

	return report
}

// ComplianceEvidenceReport is an audit-ready evidence document.
type ComplianceEvidenceReport struct {
	GeneratedAt   string         `json:"generated_at"`
	SnapshotHash  string         `json:"snapshot_hash"`
	ControlChecks []ControlCheck `json:"control_checks"`
	CompliancePct float64        `json:"compliance_pct"`
}

// ControlCheck is a single control evaluation entry.
type ControlCheck struct {
	ControlID    string `json:"control_id"`
	BaselineName string `json:"baseline_name"`
	Expected     string `json:"expected"`
	Actual       string `json:"actual"`
	Status       string `json:"status"` // "pass", "drift", "missing"
}

// ---------- drift detection ----------

func (cm *ContinuousMonitor) checkDrift(baseline SecurityBaseline, snapshot InfraSnapshot) []DriftAlert {
	var alerts []DriftAlert

	for key, expected := range baseline.Controls {
		current, exists := snapshot.Controls[key]
		if !exists {
			continue // Only alert on explicitly different values, not missing ones.
		}

		if current != expected {
			alert := DriftAlert{
				AlertID:      generateAlertID(baseline.Name, key, current),
				Control:      key,
				Baseline:     expected,
				Current:      current,
				Severity:     driftSeverity(key, expected, current),
				Remediation:  driftRemediation(key, expected, current),
				DetectedAt:   time.Now(),
				BaselineName: baseline.Name,
			}
			alerts = append(alerts, alert)
		}
	}

	return alerts
}

// ---------- helpers ----------

func driftSeverity(control, expected, current string) string {
	// Security-critical controls that weaken security are CRITICAL.
	criticalControls := map[string]map[string]bool{
		"protected-mode":  {"no": true},
		"requirepass":     {"unset": true, "": true},
		"anonymous-auth":  {"true": true},
		"encryption-at-rest": {"disabled": true},
		"rbac-enabled":    {"false": true},
		"tls-port":        {"0": true, "disabled": true},
	}

	if weakenings, ok := criticalControls[control]; ok {
		if weakenings[strings.ToLower(current)] {
			return "CRITICAL"
		}
	}

	// Anything weakening a "true" to "false" or "enabled" to "disabled" is HIGH.
	if (expected == "true" && current == "false") ||
		(expected == "enabled" && current == "disabled") ||
		(expected == "yes" && current == "no") {
		return "HIGH"
	}

	return "MEDIUM"
}

func driftRemediation(control, expected, current string) string {
	return fmt.Sprintf("Restore %s from %q to baseline value %q", control, current, expected)
}

func generateAlertID(baseline, control, value string) string {
	h := sha256.New()
	h.Write([]byte(baseline + ":" + control + ":" + value))
	return fmt.Sprintf("DRIFT-%x", h.Sum(nil)[:8])
}

func hashSnapshot(s InfraSnapshot) string {
	data, _ := json.Marshal(s.Controls)
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:16])
}

func statusPriority(status string) int {
	switch status {
	case "drift":
		return 0
	case "missing":
		return 1
	case "pass":
		return 2
	default:
		return 3
	}
}
