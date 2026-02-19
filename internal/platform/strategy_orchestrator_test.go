package platform

import (
	"errors"
	"testing"
)

func TestOrchestrator_AddAndListStrategies(t *testing.T) {
	o := NewOrchestrator(100000, 20)

	err := o.AddStrategy(StrategyConfig{
		ID: "strat-a", Name: "Momentum", AllocatedCap: 30000, MaxPositions: 5,
	})
	if err != nil {
		t.Fatalf("AddStrategy: %v", err)
	}

	err = o.AddStrategy(StrategyConfig{
		ID: "strat-b", Name: "Mean Revert", AllocatedCap: 20000, MaxPositions: 3,
	})
	if err != nil {
		t.Fatalf("AddStrategy: %v", err)
	}

	strategies := o.ListStrategies()
	if len(strategies) != 2 {
		t.Fatalf("ListStrategies len = %d, want 2", len(strategies))
	}
}

func TestOrchestrator_DuplicateStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 10000})

	err := o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 10000})
	if !errors.Is(err, ErrStrategyExists) {
		t.Errorf("duplicate: want ErrStrategyExists, got: %v", err)
	}
}

func TestOrchestrator_CapitalOverflow(t *testing.T) {
	o := NewOrchestrator(50000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 40000})

	err := o.AddStrategy(StrategyConfig{ID: "s2", AllocatedCap: 20000})
	if !errors.Is(err, ErrCapitalExceeded) {
		t.Errorf("capital overflow: want ErrCapitalExceeded, got: %v", err)
	}
}

func TestOrchestrator_AvailableCapital(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})
	_ = o.AddStrategy(StrategyConfig{ID: "s2", AllocatedCap: 20000})

	if got := o.AvailableCapital(); got != 50000 {
		t.Errorf("AvailableCapital = %.2f, want 50000", got)
	}
}

func TestOrchestrator_Lifecycle(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})

	// Start
	if err := o.StartStrategy("s1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	s, _ := o.GetStrategy("s1")
	if s.Status != StrategyRunning {
		t.Errorf("status = %q, want running", s.Status)
	}
	if s.StartedAt == nil {
		t.Error("StartedAt should be set")
	}

	// Pause
	if err := o.PauseStrategy("s1"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	s, _ = o.GetStrategy("s1")
	if s.Status != StrategyPaused {
		t.Errorf("status = %q, want paused", s.Status)
	}

	// Stop
	if err := o.StopStrategy("s1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	s, _ = o.GetStrategy("s1")
	if s.Status != StrategyStopped {
		t.Errorf("status = %q, want stopped", s.Status)
	}
	if s.StoppedAt == nil {
		t.Error("StoppedAt should be set")
	}
}

func TestOrchestrator_StartIdempotent(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 10000})
	_ = o.StartStrategy("s1")

	// Starting again should not error.
	if err := o.StartStrategy("s1"); err != nil {
		t.Errorf("idempotent Start: %v", err)
	}
}

func TestOrchestrator_PauseNotRunning(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 10000})

	err := o.PauseStrategy("s1")
	if !errors.Is(err, ErrStrategyNotRunning) {
		t.Errorf("pause stopped: want ErrStrategyNotRunning, got: %v", err)
	}
}

func TestOrchestrator_SubmitOrder_Basic(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000, MaxPositions: 5})
	_ = o.StartStrategy("s1")

	intent := OrderIntent{
		StrategyID: "s1",
		Symbol:     "AAPL",
		Side:       "buy",
		Qty:        10,
		OrderType:  "market",
		EstValue:   1950.0,
	}

	if err := o.SubmitOrder(intent); err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}

	s, _ := o.GetStrategy("s1")
	if s.Positions != 1 {
		t.Errorf("positions = %d, want 1", s.Positions)
	}
	if s.UsedCapital != 1950.0 {
		t.Errorf("used capital = %.2f, want 1950", s.UsedCapital)
	}
	if s.OrderCount != 1 {
		t.Errorf("order count = %d, want 1", s.OrderCount)
	}
}

func TestOrchestrator_SubmitOrder_StoppedStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})
	// Not started.

	err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "AAPL", Side: "buy"})
	if !errors.Is(err, ErrStrategyStopped) {
		t.Errorf("stopped strategy: want ErrStrategyStopped, got: %v", err)
	}
}

func TestOrchestrator_SubmitOrder_UnknownStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)

	err := o.SubmitOrder(OrderIntent{StrategyID: "nope"})
	if !errors.Is(err, ErrStrategyNotFound) {
		t.Errorf("unknown strategy: want ErrStrategyNotFound, got: %v", err)
	}
}

func TestOrchestrator_StrategyPositionLimit(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000, MaxPositions: 2})
	_ = o.StartStrategy("s1")

	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "A", Side: "buy", EstValue: 100})
	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "B", Side: "buy", EstValue: 100})

	err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "C", Side: "buy", EstValue: 100})
	if err == nil {
		t.Error("expected position limit error")
	}
}

func TestOrchestrator_GlobalPositionLimit(t *testing.T) {
	o := NewOrchestrator(100000, 3) // global limit = 3
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000, MaxPositions: 10})
	_ = o.AddStrategy(StrategyConfig{ID: "s2", AllocatedCap: 30000, MaxPositions: 10})
	_ = o.StartStrategy("s1")
	_ = o.StartStrategy("s2")

	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "A", Side: "buy", EstValue: 100})
	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "B", Side: "buy", EstValue: 100})
	_ = o.SubmitOrder(OrderIntent{StrategyID: "s2", Symbol: "C", Side: "buy", EstValue: 100})

	// Global limit reached: 3 positions.
	err := o.SubmitOrder(OrderIntent{StrategyID: "s2", Symbol: "D", Side: "buy", EstValue: 100})
	if !errors.Is(err, ErrPositionLimit) {
		t.Errorf("global limit: want ErrPositionLimit, got: %v", err)
	}

	// Verify s1 is unaffected functionally (its limit wasn't hit).
	if o.TotalPositions() != 3 {
		t.Errorf("total positions = %d, want 3", o.TotalPositions())
	}
}

func TestOrchestrator_CapitalPerStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 5000, MaxPositions: 10})
	_ = o.StartStrategy("s1")

	// Use up most of the capital.
	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "A", Side: "buy", EstValue: 4500})

	// This should exceed the strategy's allocation.
	err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "B", Side: "buy", EstValue: 1000})
	if !errors.Is(err, ErrCapitalExceeded) {
		t.Errorf("capital exceeded: want ErrCapitalExceeded, got: %v", err)
	}
}

func TestOrchestrator_MaxLossAutoPause(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{
		ID: "s1", AllocatedCap: 30000, MaxPositions: 10, MaxLoss: 1000,
	})
	_ = o.StartStrategy("s1")

	// Simulate a big loss.
	o.RecordFill("s1", -1500)

	err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "A", Side: "buy", EstValue: 100})
	if err == nil {
		t.Error("expected auto-pause error due to max loss")
	}

	s, _ := o.GetStrategy("s1")
	if s.Status != StrategyPaused {
		t.Errorf("status = %q, want paused (auto-pause)", s.Status)
	}
}

func TestOrchestrator_SymbolAllowlist(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{
		ID: "s1", AllocatedCap: 30000, MaxPositions: 10,
		AllowedSymbols: []string{"AAPL", "MSFT"},
	})
	_ = o.StartStrategy("s1")

	// Allowed symbol.
	if err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "AAPL", Side: "buy", EstValue: 100}); err != nil {
		t.Errorf("allowed symbol AAPL: %v", err)
	}

	// Blocked symbol.
	err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "GOOG", Side: "buy", EstValue: 100})
	if err == nil {
		t.Error("expected error for blocked symbol GOOG")
	}
}

func TestOrchestrator_RecordFillAndClose(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000, MaxPositions: 10})
	_ = o.StartStrategy("s1")

	_ = o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "AAPL", Side: "buy", EstValue: 1000})

	o.RecordFill("s1", 150.0)
	s, _ := o.GetStrategy("s1")
	if s.RealizedPL != 150.0 {
		t.Errorf("realized PL = %.2f, want 150", s.RealizedPL)
	}

	o.RecordClose("s1", 1000)
	s, _ = o.GetStrategy("s1")
	if s.Positions != 0 {
		t.Errorf("positions after close = %d, want 0", s.Positions)
	}
	if s.UsedCapital != 0 {
		t.Errorf("used capital after close = %.2f, want 0", s.UsedCapital)
	}
}

func TestOrchestrator_UpdateUnrealizedPL(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})

	o.UpdateUnrealizedPL("s1", -500)
	s, _ := o.GetStrategy("s1")
	if s.UnrealizedPL != -500 {
		t.Errorf("unrealized PL = %.2f, want -500", s.UnrealizedPL)
	}
}

func TestOrchestrator_PLSummary(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", Name: "Alpha", AllocatedCap: 30000})
	_ = o.AddStrategy(StrategyConfig{ID: "s2", Name: "Beta", AllocatedCap: 20000})

	o.RecordFill("s1", 200)
	o.UpdateUnrealizedPL("s1", 50)
	o.RecordFill("s2", -100)

	summaries := o.PLSummary()
	if len(summaries) != 2 {
		t.Fatalf("PLSummary len = %d, want 2", len(summaries))
	}

	for _, s := range summaries {
		if s.StrategyID == "s1" {
			if s.TotalPL != 250 {
				t.Errorf("s1 total PL = %.2f, want 250", s.TotalPL)
			}
		}
	}
}

func TestOrchestrator_RemoveStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})

	if err := o.RemoveStrategy("s1"); err != nil {
		t.Fatalf("RemoveStrategy: %v", err)
	}

	if len(o.ListStrategies()) != 0 {
		t.Error("strategy should be removed")
	}

	// Capital should be returned.
	if got := o.AvailableCapital(); got != 100000 {
		t.Errorf("available capital = %.2f, want 100000", got)
	}
}

func TestOrchestrator_RemoveRunningStrategy(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000})
	_ = o.StartStrategy("s1")

	err := o.RemoveStrategy("s1")
	if err == nil {
		t.Error("expected error removing running strategy")
	}
}

func TestOrchestrator_ThreeConcurrentStrategies(t *testing.T) {
	// Acceptance test: 3 strategies with separate capital; one hitting limit
	// does not affect others.
	o := NewOrchestrator(100000, 50)

	_ = o.AddStrategy(StrategyConfig{ID: "momentum", Name: "Momentum", AllocatedCap: 30000, MaxPositions: 5})
	_ = o.AddStrategy(StrategyConfig{ID: "revert", Name: "Mean Revert", AllocatedCap: 30000, MaxPositions: 5})
	_ = o.AddStrategy(StrategyConfig{ID: "gamma", Name: "Gamma Scalp", AllocatedCap: 20000, MaxPositions: 5})

	_ = o.StartStrategy("momentum")
	_ = o.StartStrategy("revert")
	_ = o.StartStrategy("gamma")

	// Fill momentum to its position limit.
	for i := 0; i < 5; i++ {
		err := o.SubmitOrder(OrderIntent{
			StrategyID: "momentum",
			Symbol:     "AAPL",
			Side:       "buy",
			EstValue:   1000,
		})
		if err != nil {
			t.Fatalf("momentum order %d: %v", i, err)
		}
	}

	// Momentum is full.
	err := o.SubmitOrder(OrderIntent{StrategyID: "momentum", Symbol: "AAPL", Side: "buy", EstValue: 1000})
	if err == nil {
		t.Error("momentum should be at position limit")
	}

	// Revert should still work.
	if err := o.SubmitOrder(OrderIntent{StrategyID: "revert", Symbol: "MSFT", Side: "buy", EstValue: 500}); err != nil {
		t.Errorf("revert should not be affected: %v", err)
	}

	// Gamma should still work.
	if err := o.SubmitOrder(OrderIntent{StrategyID: "gamma", Symbol: "TSLA", Side: "buy", EstValue: 500}); err != nil {
		t.Errorf("gamma should not be affected: %v", err)
	}
}

func TestOrchestrator_GetStrategy_NotFound(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_, err := o.GetStrategy("nope")
	if !errors.Is(err, ErrStrategyNotFound) {
		t.Errorf("want ErrStrategyNotFound, got: %v", err)
	}
}

func TestOrchestrator_SellDoesNotIncrementPositions(t *testing.T) {
	o := NewOrchestrator(100000, 20)
	_ = o.AddStrategy(StrategyConfig{ID: "s1", AllocatedCap: 30000, MaxPositions: 10})
	_ = o.StartStrategy("s1")

	// Sell orders should not add positions.
	if err := o.SubmitOrder(OrderIntent{StrategyID: "s1", Symbol: "AAPL", Side: "sell", EstValue: 1000}); err != nil {
		t.Fatalf("sell order: %v", err)
	}

	s, _ := o.GetStrategy("s1")
	if s.Positions != 0 {
		t.Errorf("sell should not increment positions, got %d", s.Positions)
	}
	if s.OrderCount != 1 {
		t.Errorf("order count = %d, want 1", s.OrderCount)
	}
}

func TestSymbolAllowed(t *testing.T) {
	tests := []struct {
		allowed []string
		symbol  string
		want    bool
	}{
		{[]string{"AAPL", "MSFT"}, "AAPL", true},
		{[]string{"AAPL", "MSFT"}, "GOOG", false},
		{nil, "AAPL", false},
		{[]string{}, "AAPL", false},
	}
	for _, tt := range tests {
		if got := symbolAllowed(tt.allowed, tt.symbol); got != tt.want {
			t.Errorf("symbolAllowed(%v, %q) = %v, want %v", tt.allowed, tt.symbol, got, tt.want)
		}
	}
}
