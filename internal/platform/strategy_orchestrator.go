package platform

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Strategy state constants.
const (
	StrategyRunning = "running"
	StrategyStopped = "stopped"
	StrategyPaused  = "paused"
)

// Sentinel errors for the strategy orchestrator.
var (
	ErrStrategyNotFound   = errors.New("strategy not found")
	ErrStrategyExists     = errors.New("strategy already exists")
	ErrCapitalExceeded    = errors.New("capital allocation exceeds available capital")
	ErrPositionLimit      = errors.New("global position limit reached")
	ErrStrategyNotRunning = errors.New("strategy is not running")
	ErrStrategyStopped    = errors.New("strategy is stopped")
)

// StrategyConfig defines the parameters for a single strategy.
type StrategyConfig struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	AllocatedCap   float64 `json:"allocated_capital"`
	MaxPositions   int     `json:"max_positions"`
	MaxLoss        float64 `json:"max_loss"` // max drawdown before auto-pause
	AllowedSymbols []string `json:"allowed_symbols,omitempty"`
}

// StrategyState tracks the runtime state of a single strategy.
type StrategyState struct {
	Config      StrategyConfig `json:"config"`
	Status      string         `json:"status"`
	UsedCapital float64        `json:"used_capital"`
	Positions   int            `json:"positions"`
	RealizedPL  float64        `json:"realized_pl"`
	UnrealizedPL float64       `json:"unrealized_pl"`
	OrderCount  int            `json:"order_count"`
	StartedAt   *time.Time     `json:"started_at,omitempty"`
	StoppedAt   *time.Time     `json:"stopped_at,omitempty"`
}

// OrderIntent is a strategy-scoped order request, including attribution.
type OrderIntent struct {
	StrategyID string  `json:"strategy_id"`
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`
	Qty        float64 `json:"qty"`
	OrderType  string  `json:"order_type"`
	LimitPrice float64 `json:"limit_price,omitempty"`
	EstValue   float64 `json:"est_value"`
}

// StrategyPLSummary provides P&L attribution per strategy.
type StrategyPLSummary struct {
	StrategyID   string  `json:"strategy_id"`
	StrategyName string  `json:"strategy_name"`
	RealizedPL   float64 `json:"realized_pl"`
	UnrealizedPL float64 `json:"unrealized_pl"`
	TotalPL      float64 `json:"total_pl"`
	Positions    int     `json:"positions"`
	OrderCount   int     `json:"order_count"`
}

// Orchestrator manages multiple concurrent trading strategies with
// isolated capital allocations, position limits, and lifecycle control.
type Orchestrator struct {
	mu               sync.RWMutex
	strategies       map[string]*StrategyState
	totalCapital     float64
	globalPosLimit   int
	totalPositions   int
}

// NewOrchestrator creates an orchestrator with a total capital budget
// and a global position limit enforced across all strategies.
func NewOrchestrator(totalCapital float64, globalPosLimit int) *Orchestrator {
	return &Orchestrator{
		strategies:     make(map[string]*StrategyState),
		totalCapital:   totalCapital,
		globalPosLimit: globalPosLimit,
	}
}

// AddStrategy registers a new strategy. Returns an error if the ID
// is already taken or the capital exceeds available capacity.
func (o *Orchestrator) AddStrategy(cfg StrategyConfig) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if _, exists := o.strategies[cfg.ID]; exists {
		return fmt.Errorf("%w: %s", ErrStrategyExists, cfg.ID)
	}

	if cfg.AllocatedCap > o.availableCapital() {
		return fmt.Errorf("%w: requested %.2f, available %.2f",
			ErrCapitalExceeded, cfg.AllocatedCap, o.availableCapital())
	}

	o.strategies[cfg.ID] = &StrategyState{
		Config: cfg,
		Status: StrategyStopped,
	}
	return nil
}

// RemoveStrategy removes a stopped strategy. Running strategies must
// be stopped first.
func (o *Orchestrator) RemoveStrategy(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotFound, id)
	}
	if state.Status == StrategyRunning {
		return fmt.Errorf("cannot remove running strategy %q; stop it first", id)
	}

	// Return positions to global count.
	o.totalPositions -= state.Positions
	if o.totalPositions < 0 {
		o.totalPositions = 0
	}

	delete(o.strategies, id)
	return nil
}

// StartStrategy transitions a strategy to running.
func (o *Orchestrator) StartStrategy(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotFound, id)
	}
	if state.Status == StrategyRunning {
		return nil // idempotent
	}

	now := time.Now()
	state.Status = StrategyRunning
	state.StartedAt = &now
	state.StoppedAt = nil
	return nil
}

// StopStrategy transitions a strategy to stopped.
func (o *Orchestrator) StopStrategy(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotFound, id)
	}

	now := time.Now()
	state.Status = StrategyStopped
	state.StoppedAt = &now
	return nil
}

// PauseStrategy transitions a strategy to paused. A paused strategy
// retains its state but won't accept new orders.
func (o *Orchestrator) PauseStrategy(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotFound, id)
	}
	if state.Status != StrategyRunning {
		return fmt.Errorf("%w: %s (status: %s)", ErrStrategyNotRunning, id, state.Status)
	}

	state.Status = StrategyPaused
	return nil
}

// SubmitOrder validates an order intent against strategy and global
// limits. Returns nil if the order is permitted.
func (o *Orchestrator) SubmitOrder(intent OrderIntent) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[intent.StrategyID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotFound, intent.StrategyID)
	}

	if state.Status != StrategyRunning {
		return fmt.Errorf("%w: %s (status: %s)", ErrStrategyStopped, intent.StrategyID, state.Status)
	}

	// Check strategy position limit.
	if state.Config.MaxPositions > 0 && state.Positions >= state.Config.MaxPositions {
		return fmt.Errorf("strategy %q position limit reached (%d/%d)",
			intent.StrategyID, state.Positions, state.Config.MaxPositions)
	}

	// Check global position limit.
	if o.globalPosLimit > 0 && o.totalPositions >= o.globalPosLimit {
		return ErrPositionLimit
	}

	// Check strategy capital.
	if intent.EstValue > 0 && state.UsedCapital+intent.EstValue > state.Config.AllocatedCap {
		return fmt.Errorf("%w: used=%.2f + order=%.2f > allocated=%.2f",
			ErrCapitalExceeded, state.UsedCapital, intent.EstValue, state.Config.AllocatedCap)
	}

	// Check max loss auto-pause.
	if state.Config.MaxLoss > 0 {
		totalPL := state.RealizedPL + state.UnrealizedPL
		if totalPL < 0 && (-totalPL) >= state.Config.MaxLoss {
			state.Status = StrategyPaused
			return fmt.Errorf("strategy %q auto-paused: loss %.2f exceeds max %.2f",
				intent.StrategyID, -totalPL, state.Config.MaxLoss)
		}
	}

	// Check symbol allowlist.
	if len(state.Config.AllowedSymbols) > 0 && !symbolAllowed(state.Config.AllowedSymbols, intent.Symbol) {
		return fmt.Errorf("symbol %q not in strategy %q allowed symbols", intent.Symbol, intent.StrategyID)
	}

	// Record the position.
	if intent.Side == "buy" {
		state.Positions++
		o.totalPositions++
		state.UsedCapital += intent.EstValue
	}
	state.OrderCount++

	return nil
}

// RecordFill updates a strategy's P&L when a fill is received.
func (o *Orchestrator) RecordFill(strategyID string, realizedPL float64) {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[strategyID]
	if !ok {
		return
	}
	state.RealizedPL += realizedPL
}

// RecordClose decrements position count for a strategy when a position is closed.
func (o *Orchestrator) RecordClose(strategyID string, releasedCapital float64) {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[strategyID]
	if !ok {
		return
	}

	state.Positions--
	if state.Positions < 0 {
		state.Positions = 0
	}
	o.totalPositions--
	if o.totalPositions < 0 {
		o.totalPositions = 0
	}
	state.UsedCapital -= releasedCapital
	if state.UsedCapital < 0 {
		state.UsedCapital = 0
	}
}

// UpdateUnrealizedPL sets the unrealized P&L for a strategy.
func (o *Orchestrator) UpdateUnrealizedPL(strategyID string, unrealizedPL float64) {
	o.mu.Lock()
	defer o.mu.Unlock()

	state, ok := o.strategies[strategyID]
	if !ok {
		return
	}
	state.UnrealizedPL = unrealizedPL
}

// GetStrategy returns a copy of the strategy state.
func (o *Orchestrator) GetStrategy(id string) (*StrategyState, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()

	state, ok := o.strategies[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrStrategyNotFound, id)
	}

	cp := *state
	return &cp, nil
}

// ListStrategies returns copies of all strategy states.
func (o *Orchestrator) ListStrategies() []StrategyState {
	o.mu.RLock()
	defer o.mu.RUnlock()

	out := make([]StrategyState, 0, len(o.strategies))
	for _, s := range o.strategies {
		out = append(out, *s)
	}
	return out
}

// PLSummary returns P&L attribution for all strategies.
func (o *Orchestrator) PLSummary() []StrategyPLSummary {
	o.mu.RLock()
	defer o.mu.RUnlock()

	out := make([]StrategyPLSummary, 0, len(o.strategies))
	for _, s := range o.strategies {
		out = append(out, StrategyPLSummary{
			StrategyID:   s.Config.ID,
			StrategyName: s.Config.Name,
			RealizedPL:   s.RealizedPL,
			UnrealizedPL: s.UnrealizedPL,
			TotalPL:      s.RealizedPL + s.UnrealizedPL,
			Positions:    s.Positions,
			OrderCount:   s.OrderCount,
		})
	}
	return out
}

// TotalPositions returns the current global position count.
func (o *Orchestrator) TotalPositions() int {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.totalPositions
}

// AvailableCapital returns the remaining unallocated capital.
func (o *Orchestrator) AvailableCapital() float64 {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.availableCapital()
}

// availableCapital must be called with mu held.
func (o *Orchestrator) availableCapital() float64 {
	used := 0.0
	for _, s := range o.strategies {
		used += s.Config.AllocatedCap
	}
	return o.totalCapital - used
}

func symbolAllowed(allowed []string, symbol string) bool {
	for _, s := range allowed {
		if s == symbol {
			return true
		}
	}
	return false
}
