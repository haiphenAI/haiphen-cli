package platform

import (
	"errors"
	"testing"
	"time"
)

// testBrokerAdapter is a mock BrokerAdapter for testing.
type testBrokerAdapter struct {
	name      string
	positions []PositionSnapshot
	fills     map[string]*NormalizedFill
	failNext  error
}

func newTestBrokerAdapter(name string) *testBrokerAdapter {
	return &testBrokerAdapter{
		name:  name,
		fills: make(map[string]*NormalizedFill),
	}
}

func (t *testBrokerAdapter) Name() string { return t.name }

func (t *testBrokerAdapter) SubmitOrder(leg OrderLeg) (*NormalizedFill, error) {
	if t.failNext != nil {
		err := t.failNext
		t.failNext = nil
		return nil, err
	}

	fill := &NormalizedFill{
		OrderID:   "ord-" + leg.Symbol,
		Symbol:    leg.Symbol,
		Side:      leg.Side,
		Qty:       leg.Qty,
		FilledQty: leg.Qty,
		AvgPrice:  leg.LimitPrice,
		Status:    "filled",
		Timestamp: time.Now(),
	}
	t.fills[fill.OrderID] = fill
	return fill, nil
}

func (t *testBrokerAdapter) SubmitMultiLeg(order MultiLegOrder) ([]NormalizedFill, error) {
	if t.failNext != nil {
		err := t.failNext
		t.failNext = nil
		return nil, err
	}

	var fills []NormalizedFill
	for i, leg := range order.Legs {
		fill := NormalizedFill{
			OrderID:   "mleg-" + leg.Symbol,
			Symbol:    leg.Symbol,
			Side:      leg.Side,
			Qty:       leg.Qty,
			FilledQty: leg.Qty,
			AvgPrice:  leg.LimitPrice,
			Status:    "filled",
			LegIndex:  i,
			Timestamp: time.Now(),
		}
		t.fills[fill.OrderID] = &fill
		fills = append(fills, fill)
	}
	return fills, nil
}

func (t *testBrokerAdapter) GetPositions() ([]PositionSnapshot, error) {
	return t.positions, nil
}

func (t *testBrokerAdapter) GetOrderStatus(orderID string) (*NormalizedFill, error) {
	fill, ok := t.fills[orderID]
	if !ok {
		return nil, BrokerErrOrderNotFound
	}
	return fill, nil
}

func (t *testBrokerAdapter) CancelOrder(orderID string) error {
	_, ok := t.fills[orderID]
	if !ok {
		return BrokerErrOrderNotFound
	}
	delete(t.fills, orderID)
	return nil
}

// ---- Tests ----

func TestMultiBrokerAdapter_RegisterAndPrimary(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	tasty := newTestBrokerAdapter("tastytrade")

	mba.RegisterBroker(alpaca, 120)
	mba.RegisterBroker(tasty, 60)

	names := mba.BrokerNames()
	if len(names) != 2 {
		t.Errorf("broker count = %d, want 2", len(names))
	}

	// First registered is primary.
	if mba.PrimaryBroker() != "alpaca" {
		t.Errorf("primary = %q, want alpaca", mba.PrimaryBroker())
	}

	// Switch primary.
	if err := mba.SetPrimary("tastytrade"); err != nil {
		t.Fatalf("SetPrimary: %v", err)
	}
	if mba.PrimaryBroker() != "tastytrade" {
		t.Errorf("primary = %q, want tastytrade", mba.PrimaryBroker())
	}
}

func TestMultiBrokerAdapter_SetPrimary_Unknown(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	err := mba.SetPrimary("nonexistent")
	if !errors.Is(err, ErrBrokerNotRegistered) {
		t.Errorf("want ErrBrokerNotRegistered, got: %v", err)
	}
}

func TestMultiBrokerAdapter_SubmitOrder(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	mba.RegisterBroker(alpaca, 120)

	fill, err := mba.SubmitOrder(OrderLeg{
		Symbol:     "AAPL",
		Side:       "buy",
		Qty:        10,
		OrderType:  "limit",
		LimitPrice: 195.0,
	})
	if err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}

	if fill.Symbol != "AAPL" {
		t.Errorf("fill symbol = %q, want AAPL", fill.Symbol)
	}
	if fill.BrokerName != "alpaca" {
		t.Errorf("fill broker = %q, want alpaca", fill.BrokerName)
	}
	if fill.Status != "filled" {
		t.Errorf("fill status = %q, want filled", fill.Status)
	}
	if fill.LegIndex != -1 {
		t.Errorf("single-leg LegIndex = %d, want -1", fill.LegIndex)
	}
}

func TestMultiBrokerAdapter_SubmitOrder_NoBroker(t *testing.T) {
	mba := NewMultiBrokerAdapter()

	_, err := mba.SubmitOrder(OrderLeg{Symbol: "AAPL"})
	if !errors.Is(err, ErrNoBrokerAvailable) {
		t.Errorf("want ErrNoBrokerAvailable, got: %v", err)
	}
}

func TestMultiBrokerAdapter_SubmitMultiLeg(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	mba.RegisterBroker(alpaca, 120)

	order := MultiLegOrder{
		Strategy: "spread",
		Legs: []OrderLeg{
			{Symbol: "AAPL250321C200", Side: "buy", Qty: 1, LimitPrice: 5.50},
			{Symbol: "AAPL250321C210", Side: "sell", Qty: 1, LimitPrice: 3.20},
		},
		TIF: "day",
	}

	fills, err := mba.SubmitMultiLeg(order)
	if err != nil {
		t.Fatalf("SubmitMultiLeg: %v", err)
	}
	if len(fills) != 2 {
		t.Fatalf("fill count = %d, want 2", len(fills))
	}

	if fills[0].LegIndex != 0 || fills[1].LegIndex != 1 {
		t.Error("leg indices not set correctly")
	}
	if fills[0].BrokerName != "alpaca" {
		t.Error("broker name not set on multi-leg fill")
	}
}

func TestMultiBrokerAdapter_FillHistory(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	mba.RegisterBroker(alpaca, 120)

	_, _ = mba.SubmitOrder(OrderLeg{Symbol: "AAPL", Side: "buy", Qty: 10})
	_, _ = mba.SubmitOrder(OrderLeg{Symbol: "MSFT", Side: "buy", Qty: 5})

	fills := mba.Fills()
	if len(fills) != 2 {
		t.Errorf("fills count = %d, want 2", len(fills))
	}
}

func TestMultiBrokerAdapter_ReconcilePositions_SingleBroker(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	alpaca.positions = []PositionSnapshot{
		{BrokerName: "alpaca", Symbol: "AAPL", Qty: 10, CurrentPrice: 195.0},
	}
	mba.RegisterBroker(alpaca, 120)

	result, err := mba.ReconcilePositions()
	if err != nil {
		t.Fatalf("ReconcilePositions: %v", err)
	}

	// Single broker = broker-only.
	if len(result.BrokerOnly) != 1 {
		t.Errorf("broker_only = %d, want 1", len(result.BrokerOnly))
	}
	if len(result.Matched) != 0 {
		t.Errorf("matched = %d, want 0", len(result.Matched))
	}
}

func TestMultiBrokerAdapter_ReconcilePositions_TwoBrokers(t *testing.T) {
	mba := NewMultiBrokerAdapter()

	alpaca := newTestBrokerAdapter("alpaca")
	alpaca.positions = []PositionSnapshot{
		{BrokerName: "alpaca", Symbol: "AAPL", Qty: 10, CurrentPrice: 195.0},
		{BrokerName: "alpaca", Symbol: "GOOG", Qty: 5, CurrentPrice: 180.0},
	}

	tasty := newTestBrokerAdapter("tastytrade")
	tasty.positions = []PositionSnapshot{
		{BrokerName: "tastytrade", Symbol: "AAPL", Qty: 10, CurrentPrice: 194.8},
	}

	mba.RegisterBroker(alpaca, 120)
	mba.RegisterBroker(tasty, 60)

	result, err := mba.ReconcilePositions()
	if err != nil {
		t.Fatalf("ReconcilePositions: %v", err)
	}

	// AAPL should be matched (both brokers).
	if len(result.Matched) != 1 {
		t.Fatalf("matched = %d, want 1", len(result.Matched))
	}
	if result.Matched[0].Symbol != "AAPL" {
		t.Errorf("matched symbol = %q, want AAPL", result.Matched[0].Symbol)
	}
	if !result.Matched[0].QtyMatch {
		t.Error("AAPL qty should match")
	}
	if result.Matched[0].PriceDiff < 0 {
		t.Error("price diff should be non-negative")
	}

	// GOOG should be broker-only (only alpaca has it).
	if len(result.BrokerOnly) != 1 {
		t.Fatalf("broker_only = %d, want 1", len(result.BrokerOnly))
	}
	if result.BrokerOnly[0].Symbol != "GOOG" {
		t.Errorf("broker_only symbol = %q, want GOOG", result.BrokerOnly[0].Symbol)
	}
}

func TestMultiBrokerAdapter_ReconcilePositions_QtyMismatch(t *testing.T) {
	mba := NewMultiBrokerAdapter()

	alpaca := newTestBrokerAdapter("alpaca")
	alpaca.positions = []PositionSnapshot{
		{BrokerName: "alpaca", Symbol: "AAPL", Qty: 10},
	}

	tasty := newTestBrokerAdapter("tastytrade")
	tasty.positions = []PositionSnapshot{
		{BrokerName: "tastytrade", Symbol: "AAPL", Qty: 8}, // mismatch
	}

	mba.RegisterBroker(alpaca, 120)
	mba.RegisterBroker(tasty, 60)

	result, _ := mba.ReconcilePositions()
	if len(result.Matched) != 1 {
		t.Fatalf("matched = %d, want 1", len(result.Matched))
	}
	if result.Matched[0].QtyMatch {
		t.Error("qty should NOT match")
	}
}

func TestMultiBrokerAdapter_RateLimit(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	mba.RegisterBroker(alpaca, 3) // 3 per minute

	for i := 0; i < 3; i++ {
		_, err := mba.SubmitOrder(OrderLeg{Symbol: "AAPL", Side: "buy", Qty: 1})
		if err != nil {
			t.Fatalf("order %d: %v", i, err)
		}
	}

	// 4th should be rate limited.
	_, err := mba.SubmitOrder(OrderLeg{Symbol: "AAPL", Side: "buy", Qty: 1})
	if !errors.Is(err, BrokerErrRateLimit) {
		t.Errorf("want BrokerErrRateLimit, got: %v", err)
	}
}

func TestMultiBrokerAdapter_SubmitOrder_BrokerError(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	alpaca := newTestBrokerAdapter("alpaca")
	alpaca.failNext = BrokerErrInsufficientFunds
	mba.RegisterBroker(alpaca, 120)

	_, err := mba.SubmitOrder(OrderLeg{Symbol: "AAPL", Side: "buy", Qty: 10000})
	if !errors.Is(err, BrokerErrInsufficientFunds) {
		t.Errorf("want BrokerErrInsufficientFunds, got: %v", err)
	}
}

func TestBrokerError_Error(t *testing.T) {
	tests := []struct {
		err  BrokerError
		want string
	}{
		{BrokerErrNone, ""},
		{BrokerErrAuth, "broker: authentication failed"},
		{BrokerErrRateLimit, "broker: rate limit exceeded"},
		{BrokerErrInsufficientFunds, "broker: insufficient funds"},
		{BrokerErrInvalidOrder, "broker: invalid order parameters"},
		{BrokerErrOrderNotFound, "broker: order not found"},
		{BrokerErrPositionNotFound, "broker: position not found"},
		{BrokerErrMarketClosed, "broker: market closed"},
		{BrokerErrTimeout, "broker: request timeout"},
		{BrokerErrUnknown, "broker: unknown error"},
	}
	for _, tt := range tests {
		if got := tt.err.Error(); got != tt.want {
			t.Errorf("BrokerError(%d).Error() = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestNormalizeError(t *testing.T) {
	// nil error
	if got := normalizeError(nil); got != nil {
		t.Errorf("normalizeError(nil) = %v", got)
	}

	// Already a BrokerError
	if got := normalizeError(BrokerErrAuth); !errors.Is(got, BrokerErrAuth) {
		t.Errorf("normalizeError(BrokerErrAuth) = %v", got)
	}

	// Generic error passed through
	generic := errors.New("something broke")
	if got := normalizeError(generic); got.Error() != "something broke" {
		t.Errorf("normalizeError(generic) = %v", got)
	}
}

func TestMultiBrokerAdapter_FillCap(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	mba.maxFills = 5
	alpaca := newTestBrokerAdapter("alpaca")
	mba.RegisterBroker(alpaca, 0) // no rate limit

	for i := 0; i < 10; i++ {
		_, _ = mba.SubmitOrder(OrderLeg{
			Symbol: "AAPL",
			Side:   "buy",
			Qty:    1,
		})
	}

	fills := mba.Fills()
	if len(fills) != 5 {
		t.Errorf("fills = %d, want 5 (capped)", len(fills))
	}
}

func TestNewMultiBrokerAdapter(t *testing.T) {
	mba := NewMultiBrokerAdapter()
	if mba == nil {
		t.Fatal("NewMultiBrokerAdapter returned nil")
	}
	if len(mba.BrokerNames()) != 0 {
		t.Error("new adapter should have no brokers")
	}
	if mba.PrimaryBroker() != "" {
		t.Error("new adapter should have no primary")
	}
}
