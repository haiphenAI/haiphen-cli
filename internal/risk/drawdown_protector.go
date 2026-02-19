// Package risk — Intraday drawdown monitoring and protection.
//
// Tracks peak-to-trough drawdown at portfolio and strategy levels.
// Configurable action triggers: alert, reduce position size, halt new
// entries, force liquidation. Integrates with IPS maximum drawdown limits.
package risk

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// ---------- Types ----------

// DrawdownAction represents a protective action to take when a threshold is breached.
type DrawdownAction int

const (
	ActionAlert         DrawdownAction = iota // Fire alert only
	ActionReduceSize                          // Reduce position sizes by a given factor
	ActionHaltEntries                         // Halt new position entries
	ActionForceLiquidate                      // Force liquidation of all positions
)

func (a DrawdownAction) String() string {
	switch a {
	case ActionAlert:
		return "alert"
	case ActionReduceSize:
		return "reduce_size"
	case ActionHaltEntries:
		return "halt_entries"
	case ActionForceLiquidate:
		return "force_liquidate"
	default:
		return "unknown"
	}
}

// DrawdownTrigger defines a threshold and the action to take on breach.
type DrawdownTrigger struct {
	ThresholdPct   float64        // drawdown percentage that triggers this action (e.g. 0.05 = 5%)
	Action         DrawdownAction // what to do
	ReductionFactor float64       // for ActionReduceSize: reduce by this fraction (e.g. 0.50 = 50%)
}

// DrawdownConfig configures the drawdown protector.
type DrawdownConfig struct {
	// Triggers are evaluated in order. Multiple can fire if drawdown exceeds multiple thresholds.
	Triggers []DrawdownTrigger
	// Strategy allows per-strategy tracking (optional).
	Strategy string
}

// DefaultDrawdownConfig returns a standard 3-tier drawdown protection scheme.
func DefaultDrawdownConfig() DrawdownConfig {
	return DrawdownConfig{
		Triggers: []DrawdownTrigger{
			{ThresholdPct: 0.05, Action: ActionAlert},
			{ThresholdPct: 0.08, Action: ActionReduceSize, ReductionFactor: 0.50},
			{ThresholdPct: 0.10, Action: ActionHaltEntries},
		},
	}
}

// TriggeredAction records an action that was triggered.
type TriggeredAction struct {
	Action          DrawdownAction `json:"action"`
	ActionStr       string         `json:"action_string"`
	ThresholdPct    float64        `json:"threshold_pct"`
	DrawdownAtFire  float64        `json:"drawdown_at_fire"`
	ReductionFactor float64        `json:"reduction_factor,omitempty"`
	Timestamp       time.Time      `json:"timestamp"`
	Message         string         `json:"message"`
}

// DrawdownStatus is the current state of the drawdown protector.
type DrawdownStatus struct {
	CurrentDDPct     float64           `json:"current_dd_pct"`
	MaxDDPct         float64           `json:"max_dd_pct"`
	PeakValue        float64           `json:"peak_value"`
	TroughValue      float64           `json:"trough_value"`
	CurrentValue     float64           `json:"current_value"`
	ActionsTriggered []TriggeredAction `json:"actions_triggered"`
	IsHalted         bool              `json:"is_halted"`
	ActiveReduction  float64           `json:"active_reduction"` // current size reduction factor (0 = none)
	Strategy         string            `json:"strategy,omitempty"`
	LastUpdated      time.Time         `json:"last_updated"`
}

// DrawdownCallback is called when a drawdown action triggers.
type DrawdownCallback func(action TriggeredAction)

// ---------- Drawdown Protector ----------

// DrawdownProtector tracks peak-to-trough drawdown and fires protective actions.
// It is safe for concurrent use.
type DrawdownProtector struct {
	mu sync.RWMutex

	config DrawdownConfig

	peakValue    float64
	troughValue  float64
	currentValue float64
	maxDDPct     float64

	// Track which triggers have already fired (by threshold) to avoid repeats.
	firedTriggers map[float64]bool

	isHalted        bool
	activeReduction float64

	allActions []TriggeredAction
	callbacks  []DrawdownCallback
}

// NewDrawdownProtector creates a protector with the given config and initial portfolio value.
func NewDrawdownProtector(initialValue float64, cfg DrawdownConfig) *DrawdownProtector {
	if initialValue <= 0 {
		initialValue = 1.0
	}
	return &DrawdownProtector{
		config:        cfg,
		peakValue:     initialValue,
		troughValue:   initialValue,
		currentValue:  initialValue,
		firedTriggers: make(map[float64]bool),
		allActions:    make([]TriggeredAction, 0),
	}
}

// OnAction registers a callback for drawdown actions.
func (dp *DrawdownProtector) OnAction(cb DrawdownCallback) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	dp.callbacks = append(dp.callbacks, cb)
}

// Update processes a new portfolio value and checks drawdown triggers.
// Returns the current DrawdownStatus including any newly triggered actions.
func (dp *DrawdownProtector) Update(currentValue float64) DrawdownStatus {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	now := time.Now()
	dp.currentValue = currentValue

	// Update peak.
	if currentValue > dp.peakValue {
		dp.peakValue = currentValue
		dp.troughValue = currentValue // reset trough on new peak
		// Reset fired triggers when new peak is set.
		dp.firedTriggers = make(map[float64]bool)
		dp.isHalted = false
		dp.activeReduction = 0
	}

	// Update trough.
	if currentValue < dp.troughValue {
		dp.troughValue = currentValue
	}

	// Current drawdown (always non-negative).
	currentDDPct := 0.0
	if dp.peakValue > 0 {
		currentDDPct = (dp.peakValue - currentValue) / dp.peakValue
	}
	if currentDDPct < 0 {
		currentDDPct = 0
	}

	// Update max drawdown.
	if currentDDPct > dp.maxDDPct {
		dp.maxDDPct = currentDDPct
	}

	// Check triggers.
	var newActions []TriggeredAction
	for _, trigger := range dp.config.Triggers {
		if currentDDPct >= trigger.ThresholdPct && !dp.firedTriggers[trigger.ThresholdPct] {
			dp.firedTriggers[trigger.ThresholdPct] = true

			action := TriggeredAction{
				Action:         trigger.Action,
				ActionStr:      trigger.Action.String(),
				ThresholdPct:   trigger.ThresholdPct,
				DrawdownAtFire: math.Round(currentDDPct*10000) / 10000,
				Timestamp:      now,
				Message:        formatDrawdownMessage(trigger, currentDDPct, dp.peakValue, currentValue),
			}

			if trigger.Action == ActionReduceSize {
				action.ReductionFactor = trigger.ReductionFactor
				dp.activeReduction = trigger.ReductionFactor
			}
			if trigger.Action == ActionHaltEntries || trigger.Action == ActionForceLiquidate {
				dp.isHalted = true
			}

			newActions = append(newActions, action)
			dp.allActions = append(dp.allActions, action)

			// Fire callbacks.
			for _, cb := range dp.callbacks {
				cb(action)
			}
		}
	}

	return DrawdownStatus{
		CurrentDDPct:     math.Round(currentDDPct*10000) / 10000,
		MaxDDPct:         math.Round(dp.maxDDPct*10000) / 10000,
		PeakValue:        dp.peakValue,
		TroughValue:      dp.troughValue,
		CurrentValue:     currentValue,
		ActionsTriggered: newActions,
		IsHalted:         dp.isHalted,
		ActiveReduction:  dp.activeReduction,
		Strategy:         dp.config.Strategy,
		LastUpdated:      now,
	}
}

// Status returns the current drawdown status without updating.
func (dp *DrawdownProtector) Status() DrawdownStatus {
	dp.mu.RLock()
	defer dp.mu.RUnlock()

	currentDDPct := 0.0
	if dp.peakValue > 0 {
		currentDDPct = (dp.peakValue - dp.currentValue) / dp.peakValue
	}
	if currentDDPct < 0 {
		currentDDPct = 0
	}

	return DrawdownStatus{
		CurrentDDPct:     math.Round(currentDDPct*10000) / 10000,
		MaxDDPct:         math.Round(dp.maxDDPct*10000) / 10000,
		PeakValue:        dp.peakValue,
		TroughValue:      dp.troughValue,
		CurrentValue:     dp.currentValue,
		ActionsTriggered: nil, // no new actions
		IsHalted:         dp.isHalted,
		ActiveReduction:  dp.activeReduction,
		Strategy:         dp.config.Strategy,
		LastUpdated:      time.Now(),
	}
}

// Reset clears all drawdown state and resets peak to the given value.
func (dp *DrawdownProtector) Reset(newValue float64) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if newValue <= 0 {
		newValue = 1.0
	}
	dp.peakValue = newValue
	dp.troughValue = newValue
	dp.currentValue = newValue
	dp.maxDDPct = 0
	dp.firedTriggers = make(map[float64]bool)
	dp.isHalted = false
	dp.activeReduction = 0
}

// GetAllActions returns all historical triggered actions.
func (dp *DrawdownProtector) GetAllActions() []TriggeredAction {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	out := make([]TriggeredAction, len(dp.allActions))
	copy(out, dp.allActions)
	return out
}

// IsNewEntryAllowed returns true if the drawdown protector has not halted entries.
func (dp *DrawdownProtector) IsNewEntryAllowed() bool {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	return !dp.isHalted
}

// GetSizeMultiplier returns the current position size multiplier.
// Returns 1.0 if no reduction is active, or (1.0 - activeReduction) if a
// reduction trigger has fired. E.g., if activeReduction=0.50, returns 0.50.
func (dp *DrawdownProtector) GetSizeMultiplier() float64 {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if dp.activeReduction <= 0 {
		return 1.0
	}
	return 1.0 - dp.activeReduction
}

// ---------- Helpers ----------

func formatDrawdownMessage(trigger DrawdownTrigger, ddPct, peak, current float64) string {
	switch trigger.Action {
	case ActionAlert:
		return fmt.Sprintf("DRAWDOWN ALERT: Portfolio down %.1f%% from peak ($%.2f -> $%.2f). Threshold: %.1f%%.",
			ddPct*100, peak, current, trigger.ThresholdPct*100)
	case ActionReduceSize:
		return fmt.Sprintf("DRAWDOWN REDUCE: Portfolio down %.1f%% from peak. Reducing position sizes by %.0f%%. Threshold: %.1f%%.",
			ddPct*100, trigger.ReductionFactor*100, trigger.ThresholdPct*100)
	case ActionHaltEntries:
		return fmt.Sprintf("DRAWDOWN HALT: Portfolio down %.1f%% from peak. New entries halted. Threshold: %.1f%%.",
			ddPct*100, trigger.ThresholdPct*100)
	case ActionForceLiquidate:
		return fmt.Sprintf("DRAWDOWN LIQUIDATE: Portfolio down %.1f%% from peak. Forced liquidation. Threshold: %.1f%%.",
			ddPct*100, trigger.ThresholdPct*100)
	default:
		return fmt.Sprintf("Drawdown at %.1f%%", ddPct*100)
	}
}
