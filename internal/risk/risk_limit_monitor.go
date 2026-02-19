// Package risk — Real-time risk limit monitoring with configurable thresholds.
//
// Tracks portfolio VaR, position concentration, sector exposure, and
// gross/net exposure. Supports tiered alerts (warning at 80%, hard limit
// at 100%) and action callbacks on breach.
package risk

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// ---------- Types ----------

// AlertLevel indicates the severity of a limit breach.
type AlertLevel int

const (
	AlertNone    AlertLevel = iota
	AlertWarning            // utilisation >= warning threshold (default 80%)
	AlertHard               // utilisation >= 100% of limit
)

func (a AlertLevel) String() string {
	switch a {
	case AlertWarning:
		return "WARNING"
	case AlertHard:
		return "HARD_LIMIT"
	default:
		return "OK"
	}
}

// LimitType identifies which risk metric is being monitored.
type LimitType int

const (
	LimitVaR               LimitType = iota // portfolio VaR (dollar)
	LimitPositionConcentration              // max single-position weight
	LimitSectorExposure                     // max sector weight
	LimitGrossExposure                      // sum of |position values|
	LimitNetExposure                        // sum of signed position values
)

func (lt LimitType) String() string {
	switch lt {
	case LimitVaR:
		return "VaR"
	case LimitPositionConcentration:
		return "position_concentration"
	case LimitSectorExposure:
		return "sector_exposure"
	case LimitGrossExposure:
		return "gross_exposure"
	case LimitNetExposure:
		return "net_exposure"
	default:
		return "unknown"
	}
}

// RiskLimit defines a single limit with thresholds.
type RiskLimit struct {
	Type            LimitType
	Name            string  // human-readable label (e.g. "Portfolio VaR 95%")
	Threshold       float64 // hard limit value
	WarningPct      float64 // warning fires at this fraction of threshold (default 0.80)
	CurrentValue    float64 // last computed metric value
	// Sector is used only for LimitSectorExposure to identify which sector.
	Sector string
}

// LimitStatus represents the evaluated state of a single limit.
type LimitStatus struct {
	Name           string     `json:"name"`
	Type           string     `json:"type"`
	CurrentValue   float64    `json:"current_value"`
	Threshold      float64    `json:"threshold"`
	UtilisationPct float64    `json:"utilisation_pct"`
	Status         string     `json:"status"` // "OK", "WARNING", "HARD_LIMIT"
	Level          AlertLevel `json:"-"`
}

// Alert represents a triggered alert.
type Alert struct {
	Type      AlertLevel `json:"type"`
	LimitName string     `json:"limit_name"`
	Message   string     `json:"message"`
	Timestamp time.Time  `json:"timestamp"`
	Value     float64    `json:"current_value"`
	Threshold float64    `json:"threshold"`
}

// MonitorResult is the full result of checking all limits.
type MonitorResult struct {
	Limits []LimitStatus `json:"limits"`
	Alerts []Alert       `json:"alerts"`
	// AnyBreached is true if any limit is at WARNING or HARD level.
	AnyBreached bool `json:"any_breached"`
	// AnyHard is true if any limit is at HARD_LIMIT level.
	AnyHard bool `json:"any_hard"`
	// CheckedAt is when the check ran.
	CheckedAt time.Time `json:"checked_at"`
}

// AlertCallback is invoked when a limit is breached.
type AlertCallback func(alert Alert)

// ---------- Risk Limit Monitor ----------

// RiskLimitMonitor tracks risk limits and fires alerts on breach.
// It is safe for concurrent use.
type RiskLimitMonitor struct {
	mu        sync.RWMutex
	limits    []RiskLimit
	alerts    []Alert
	callbacks []AlertCallback

	// Track which limits are currently breached to avoid repeated alerts.
	breachedState map[string]AlertLevel
}

// NewRiskLimitMonitor creates a monitor with the given limits.
func NewRiskLimitMonitor(limits []RiskLimit) *RiskLimitMonitor {
	// Default warning pct if not set.
	for i := range limits {
		if limits[i].WarningPct <= 0 || limits[i].WarningPct >= 1 {
			limits[i].WarningPct = 0.80
		}
		if limits[i].Name == "" {
			limits[i].Name = limits[i].Type.String()
		}
	}
	return &RiskLimitMonitor{
		limits:        limits,
		alerts:        make([]Alert, 0),
		breachedState: make(map[string]AlertLevel),
	}
}

// OnAlert registers a callback for limit breaches.
func (m *RiskLimitMonitor) OnAlert(cb AlertCallback) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callbacks = append(m.callbacks, cb)
}

// UpdatePositions recalculates all risk metrics from current positions and
// checks against limits. This is the main entry point called on position updates.
func (m *RiskLimitMonitor) UpdatePositions(positions []Position, varReport *VaRReport) *MonitorResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	result := &MonitorResult{
		Limits:    make([]LimitStatus, 0, len(m.limits)),
		Alerts:    make([]Alert, 0),
		CheckedAt: now,
	}

	// Precompute portfolio metrics.
	metrics := computePortfolioMetrics(positions, varReport)

	for i := range m.limits {
		limit := &m.limits[i]

		// Get the current metric value for this limit type.
		currentVal := metricForLimit(limit, metrics)
		limit.CurrentValue = currentVal

		// Compute utilisation.
		utilPct := 0.0
		if limit.Threshold > 0 {
			utilPct = currentVal / limit.Threshold
		}

		// Determine alert level.
		level := AlertNone
		if utilPct >= 1.0 {
			level = AlertHard
		} else if utilPct >= limit.WarningPct {
			level = AlertWarning
		}

		status := LimitStatus{
			Name:           limit.Name,
			Type:           limit.Type.String(),
			CurrentValue:   currentVal,
			Threshold:      limit.Threshold,
			UtilisationPct: math.Round(utilPct*10000) / 100, // percent with 2 decimals
			Status:         level.String(),
			Level:          level,
		}
		result.Limits = append(result.Limits, status)

		if level == AlertWarning || level == AlertHard {
			result.AnyBreached = true
		}
		if level == AlertHard {
			result.AnyHard = true
		}

		// Fire alert if state changed (new breach or escalation).
		prevLevel := m.breachedState[limit.Name]
		if level > prevLevel {
			alert := Alert{
				Type:      level,
				LimitName: limit.Name,
				Message:   formatAlertMessage(limit, currentVal, level),
				Timestamp: now,
				Value:     currentVal,
				Threshold: limit.Threshold,
			}
			result.Alerts = append(result.Alerts, alert)
			m.alerts = append(m.alerts, alert)

			// Fire callbacks.
			for _, cb := range m.callbacks {
				cb(alert)
			}
		}

		m.breachedState[limit.Name] = level
	}

	return result
}

// Reset clears all breach states, simulating position reduction.
func (m *RiskLimitMonitor) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.breachedState = make(map[string]AlertLevel)
}

// GetAlerts returns all historical alerts.
func (m *RiskLimitMonitor) GetAlerts() []Alert {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Alert, len(m.alerts))
	copy(out, m.alerts)
	return out
}

// GetLimits returns current limit states.
func (m *RiskLimitMonitor) GetLimits() []RiskLimit {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]RiskLimit, len(m.limits))
	copy(out, m.limits)
	return out
}

// ---------- Portfolio metrics ----------

type portfolioMetrics struct {
	totalValue         float64
	grossExposure      float64
	netExposure        float64
	maxPositionWeight  float64
	sectorWeights      map[string]float64
	varDollar          float64
}

func computePortfolioMetrics(positions []Position, varReport *VaRReport) portfolioMetrics {
	pm := portfolioMetrics{
		sectorWeights: make(map[string]float64),
	}

	for _, p := range positions {
		pm.totalValue += p.CurrentValue
		pm.grossExposure += math.Abs(p.CurrentValue)
		pm.netExposure += p.CurrentValue
	}

	if pm.totalValue > 0 {
		for _, p := range positions {
			w := math.Abs(p.CurrentValue) / pm.totalValue
			if w > pm.maxPositionWeight {
				pm.maxPositionWeight = w
			}
			sector := p.Sector
			if sector == "" {
				sector = "other"
			}
			pm.sectorWeights[sector] += w
		}
	}

	if varReport != nil {
		pm.varDollar = varReport.VaR
	}

	return pm
}

func metricForLimit(limit *RiskLimit, pm portfolioMetrics) float64 {
	switch limit.Type {
	case LimitVaR:
		return pm.varDollar
	case LimitPositionConcentration:
		return pm.maxPositionWeight
	case LimitSectorExposure:
		if limit.Sector != "" {
			return pm.sectorWeights[limit.Sector]
		}
		// Max sector weight.
		maxW := 0.0
		for _, w := range pm.sectorWeights {
			if w > maxW {
				maxW = w
			}
		}
		return maxW
	case LimitGrossExposure:
		return pm.grossExposure
	case LimitNetExposure:
		return pm.netExposure
	default:
		return 0
	}
}

func formatAlertMessage(limit *RiskLimit, current float64, level AlertLevel) string {
	pct := 0.0
	if limit.Threshold > 0 {
		pct = (current / limit.Threshold) * 100
	}
	switch level {
	case AlertWarning:
		return fmt.Sprintf("WARNING: %s at %.1f%% of limit (%.2f / %.2f)", limit.Name, pct, current, limit.Threshold)
	case AlertHard:
		return fmt.Sprintf("HARD LIMIT BREACH: %s at %.1f%% (%.2f exceeds %.2f)", limit.Name, pct, current, limit.Threshold)
	default:
		return ""
	}
}
