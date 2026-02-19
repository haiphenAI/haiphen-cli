package platform

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// BrokerError represents a normalized broker error across providers.
type BrokerError int

const (
	BrokerErrNone BrokerError = iota
	BrokerErrAuth
	BrokerErrRateLimit
	BrokerErrInsufficientFunds
	BrokerErrInvalidOrder
	BrokerErrOrderNotFound
	BrokerErrPositionNotFound
	BrokerErrMarketClosed
	BrokerErrTimeout
	BrokerErrUnknown
)

// Error returns the string representation of a BrokerError.
func (be BrokerError) Error() string {
	switch be {
	case BrokerErrNone:
		return ""
	case BrokerErrAuth:
		return "broker: authentication failed"
	case BrokerErrRateLimit:
		return "broker: rate limit exceeded"
	case BrokerErrInsufficientFunds:
		return "broker: insufficient funds"
	case BrokerErrInvalidOrder:
		return "broker: invalid order parameters"
	case BrokerErrOrderNotFound:
		return "broker: order not found"
	case BrokerErrPositionNotFound:
		return "broker: position not found"
	case BrokerErrMarketClosed:
		return "broker: market closed"
	case BrokerErrTimeout:
		return "broker: request timeout"
	default:
		return "broker: unknown error"
	}
}

// Sentinel errors for the broker adapter layer.
var (
	ErrBrokerNotRegistered = errors.New("broker not registered")
	ErrBrokerNotConnected  = errors.New("broker not connected")
	ErrNoBrokerAvailable   = errors.New("no broker available")
)

// OrderLeg represents a single leg in a multi-leg order.
type OrderLeg struct {
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`       // "buy" or "sell"
	Qty        float64 `json:"qty"`
	OrderType  string  `json:"order_type"` // "market", "limit"
	LimitPrice float64 `json:"limit_price,omitempty"`
}

// MultiLegOrder represents a multi-leg (mleg) order such as a spread.
type MultiLegOrder struct {
	Strategy   string     `json:"strategy"` // "spread", "straddle", "iron_condor"
	Legs       []OrderLeg `json:"legs"`
	TIF        string     `json:"time_in_force"`
	NetDebit   float64    `json:"net_debit,omitempty"`
	NetCredit  float64    `json:"net_credit,omitempty"`
}

// NormalizedFill is a broker-agnostic fill event.
type NormalizedFill struct {
	BrokerName  string    `json:"broker_name"`
	OrderID     string    `json:"order_id"`
	Symbol      string    `json:"symbol"`
	Side        string    `json:"side"`
	Qty         float64   `json:"qty"`
	FilledQty   float64   `json:"filled_qty"`
	AvgPrice    float64   `json:"avg_price"`
	Status      string    `json:"status"` // "filled", "partial", "rejected", "cancelled"
	Commission  float64   `json:"commission"`
	LegIndex    int       `json:"leg_index,omitempty"` // -1 for single-leg
	Timestamp   time.Time `json:"timestamp"`
	RawOrderID  string    `json:"raw_order_id,omitempty"` // broker's native ID
}

// PositionSnapshot represents a normalized position across brokers.
type PositionSnapshot struct {
	BrokerName   string  `json:"broker_name"`
	Symbol       string  `json:"symbol"`
	Qty          float64 `json:"qty"`
	Side         string  `json:"side"`
	EntryPrice   float64 `json:"entry_price"`
	CurrentPrice float64 `json:"current_price"`
	MarketValue  float64 `json:"market_value"`
	UnrealizedPL float64 `json:"unrealized_pl"`
}

// ReconciliationResult holds the output of cross-broker position reconciliation.
type ReconciliationResult struct {
	Matched    []PositionMatch        `json:"matched"`
	BrokerOnly []PositionSnapshot     `json:"broker_only"`
	Timestamp  time.Time              `json:"timestamp"`
}

// PositionMatch pairs positions from two brokers by symbol.
type PositionMatch struct {
	Symbol     string           `json:"symbol"`
	Positions  []PositionSnapshot `json:"positions"`
	QtyMatch   bool             `json:"qty_match"`
	PriceDiff  float64          `json:"price_diff"`
}

// BrokerAdapter provides a unified, broker-agnostic interface for order
// submission, fill tracking, position reconciliation, and rate limiting.
type BrokerAdapter interface {
	Name() string
	SubmitOrder(leg OrderLeg) (*NormalizedFill, error)
	SubmitMultiLeg(order MultiLegOrder) ([]NormalizedFill, error)
	GetPositions() ([]PositionSnapshot, error)
	GetOrderStatus(orderID string) (*NormalizedFill, error)
	CancelOrder(orderID string) error
}

// brokerEntry stores a registered broker adapter with its rate limiter.
type brokerEntry struct {
	adapter    BrokerAdapter
	connected  bool
	rateLimit  int // max requests per minute
	lastCall   time.Time
	callCount  int
	callWindow time.Time
}

// MultiBrokerAdapter manages multiple broker adapters, routing orders
// and reconciling positions across them.
type MultiBrokerAdapter struct {
	mu       sync.RWMutex
	brokers  map[string]*brokerEntry
	primary  string
	fills    []NormalizedFill
	maxFills int
}

// NewMultiBrokerAdapter creates a multi-broker adapter.
func NewMultiBrokerAdapter() *MultiBrokerAdapter {
	return &MultiBrokerAdapter{
		brokers:  make(map[string]*brokerEntry),
		maxFills: 10000,
	}
}

// RegisterBroker adds a broker adapter to the multi-broker pool.
func (mba *MultiBrokerAdapter) RegisterBroker(adapter BrokerAdapter, rateLimit int) {
	mba.mu.Lock()
	defer mba.mu.Unlock()

	name := adapter.Name()
	mba.brokers[name] = &brokerEntry{
		adapter:   adapter,
		connected: true,
		rateLimit: rateLimit,
	}

	// First registered broker becomes primary.
	if mba.primary == "" {
		mba.primary = name
	}
}

// SetPrimary sets the primary broker for order routing.
func (mba *MultiBrokerAdapter) SetPrimary(name string) error {
	mba.mu.Lock()
	defer mba.mu.Unlock()

	if _, ok := mba.brokers[name]; !ok {
		return fmt.Errorf("%w: %s", ErrBrokerNotRegistered, name)
	}
	mba.primary = name
	return nil
}

// SubmitOrder submits a single-leg order to the primary broker.
func (mba *MultiBrokerAdapter) SubmitOrder(leg OrderLeg) (*NormalizedFill, error) {
	mba.mu.Lock()
	entry, err := mba.getPrimaryLocked()
	if err != nil {
		mba.mu.Unlock()
		return nil, err
	}

	if err := mba.checkRateLimitLocked(entry); err != nil {
		mba.mu.Unlock()
		return nil, err
	}
	mba.mu.Unlock()

	fill, err := entry.adapter.SubmitOrder(leg)
	if err != nil {
		return nil, normalizeError(err)
	}

	fill.BrokerName = entry.adapter.Name()
	fill.LegIndex = -1

	mba.mu.Lock()
	mba.recordFillLocked(*fill)
	mba.mu.Unlock()

	return fill, nil
}

// SubmitMultiLeg submits a multi-leg order to the primary broker.
func (mba *MultiBrokerAdapter) SubmitMultiLeg(order MultiLegOrder) ([]NormalizedFill, error) {
	mba.mu.Lock()
	entry, err := mba.getPrimaryLocked()
	if err != nil {
		mba.mu.Unlock()
		return nil, err
	}

	if err := mba.checkRateLimitLocked(entry); err != nil {
		mba.mu.Unlock()
		return nil, err
	}
	mba.mu.Unlock()

	fills, err := entry.adapter.SubmitMultiLeg(order)
	if err != nil {
		return nil, normalizeError(err)
	}

	mba.mu.Lock()
	for i := range fills {
		fills[i].BrokerName = entry.adapter.Name()
		mba.recordFillLocked(fills[i])
	}
	mba.mu.Unlock()

	return fills, nil
}

// ReconcilePositions compares positions across all registered brokers
// and returns matches, mismatches, and broker-only positions.
func (mba *MultiBrokerAdapter) ReconcilePositions() (*ReconciliationResult, error) {
	mba.mu.RLock()
	defer mba.mu.RUnlock()

	// Collect positions from all brokers.
	allPositions := make(map[string][]PositionSnapshot) // symbol -> positions
	for _, entry := range mba.brokers {
		if !entry.connected {
			continue
		}
		positions, err := entry.adapter.GetPositions()
		if err != nil {
			continue
		}
		for _, p := range positions {
			allPositions[p.Symbol] = append(allPositions[p.Symbol], p)
		}
	}

	result := &ReconciliationResult{
		Timestamp: time.Now(),
	}

	for symbol, positions := range allPositions {
		if len(positions) == 1 {
			result.BrokerOnly = append(result.BrokerOnly, positions[0])
			continue
		}

		// Multiple brokers have this symbol.
		qtyMatch := true
		var maxPriceDiff float64
		baseQty := positions[0].Qty
		for _, p := range positions[1:] {
			if p.Qty != baseQty {
				qtyMatch = false
			}
			diff := positions[0].CurrentPrice - p.CurrentPrice
			if diff < 0 {
				diff = -diff
			}
			if diff > maxPriceDiff {
				maxPriceDiff = diff
			}
		}

		result.Matched = append(result.Matched, PositionMatch{
			Symbol:    symbol,
			Positions: positions,
			QtyMatch:  qtyMatch,
			PriceDiff: maxPriceDiff,
		})
	}

	return result, nil
}

// Fills returns a copy of recorded fills, most recent first.
func (mba *MultiBrokerAdapter) Fills() []NormalizedFill {
	mba.mu.RLock()
	defer mba.mu.RUnlock()

	out := make([]NormalizedFill, len(mba.fills))
	copy(out, mba.fills)
	return out
}

// BrokerNames returns the names of all registered brokers.
func (mba *MultiBrokerAdapter) BrokerNames() []string {
	mba.mu.RLock()
	defer mba.mu.RUnlock()

	names := make([]string, 0, len(mba.brokers))
	for name := range mba.brokers {
		names = append(names, name)
	}
	return names
}

// PrimaryBroker returns the name of the primary broker.
func (mba *MultiBrokerAdapter) PrimaryBroker() string {
	mba.mu.RLock()
	defer mba.mu.RUnlock()
	return mba.primary
}

// ---------- internal ----------

func (mba *MultiBrokerAdapter) getPrimaryLocked() (*brokerEntry, error) {
	if mba.primary == "" {
		return nil, ErrNoBrokerAvailable
	}
	entry, ok := mba.brokers[mba.primary]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrBrokerNotRegistered, mba.primary)
	}
	if !entry.connected {
		return nil, fmt.Errorf("%w: %s", ErrBrokerNotConnected, mba.primary)
	}
	return entry, nil
}

func (mba *MultiBrokerAdapter) checkRateLimitLocked(entry *brokerEntry) error {
	if entry.rateLimit <= 0 {
		return nil
	}

	now := time.Now()
	windowStart := now.Add(-time.Minute)

	if entry.callWindow.Before(windowStart) {
		entry.callCount = 0
		entry.callWindow = now
	}

	if entry.callCount >= entry.rateLimit {
		return BrokerErrRateLimit
	}

	entry.callCount++
	entry.lastCall = now
	return nil
}

func (mba *MultiBrokerAdapter) recordFillLocked(fill NormalizedFill) {
	mba.fills = append(mba.fills, fill)
	if len(mba.fills) > mba.maxFills {
		mba.fills = mba.fills[len(mba.fills)-mba.maxFills:]
	}
}

// normalizeError maps broker-specific errors to BrokerError values.
func normalizeError(err error) error {
	if err == nil {
		return nil
	}

	// Check if it's already a BrokerError.
	var be BrokerError
	if errors.As(err, &be) {
		return err
	}

	// Return as-is; real broker implementations would map specific
	// HTTP status codes or error strings to BrokerError values.
	return err
}
