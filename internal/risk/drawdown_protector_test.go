package risk

import (
	"sync"
	"testing"
)

// ---------- Drawdown Protector tests ----------

func TestDrawdownProtector_Basic(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// No drawdown yet.
	status := dp.Status()
	if status.CurrentDDPct != 0 {
		t.Errorf("initial drawdown = %f, expected 0", status.CurrentDDPct)
	}
	if status.PeakValue != 100000 {
		t.Errorf("peak = %f, expected 100000", status.PeakValue)
	}
	if !dp.IsNewEntryAllowed() {
		t.Error("new entries should be allowed initially")
	}
	if dp.GetSizeMultiplier() != 1.0 {
		t.Errorf("size multiplier = %f, expected 1.0", dp.GetSizeMultiplier())
	}
}

func TestDrawdownProtector_WarningAlert(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Drop 5% -> warning alert at 5% threshold.
	status := dp.Update(95000)

	if status.CurrentDDPct < 0.0499 || status.CurrentDDPct > 0.0501 {
		t.Errorf("drawdown = %f, expected ~0.05", status.CurrentDDPct)
	}

	if len(status.ActionsTriggered) != 1 {
		t.Fatalf("expected 1 action triggered, got %d", len(status.ActionsTriggered))
	}
	if status.ActionsTriggered[0].Action != ActionAlert {
		t.Errorf("action = %v, expected alert", status.ActionsTriggered[0].Action)
	}

	// Should still allow entries.
	if !dp.IsNewEntryAllowed() {
		t.Error("entries should still be allowed at 5% drawdown")
	}
}

func TestDrawdownProtector_ReduceSize(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Drop 8% -> should trigger both alert (5%) and reduce (8%).
	status := dp.Update(92000)

	if len(status.ActionsTriggered) != 2 {
		t.Fatalf("expected 2 actions triggered, got %d", len(status.ActionsTriggered))
	}

	// Check that reduce_size is among them.
	hasReduce := false
	for _, a := range status.ActionsTriggered {
		if a.Action == ActionReduceSize {
			hasReduce = true
			if a.ReductionFactor != 0.50 {
				t.Errorf("reduction factor = %f, expected 0.50", a.ReductionFactor)
			}
		}
	}
	if !hasReduce {
		t.Error("expected reduce_size action")
	}

	// Size multiplier should be 0.50 (reduce by 50%).
	if dp.GetSizeMultiplier() != 0.50 {
		t.Errorf("size multiplier = %f, expected 0.50", dp.GetSizeMultiplier())
	}
}

func TestDrawdownProtector_HaltEntries(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Drop 10% -> all three triggers fire.
	status := dp.Update(90000)

	if len(status.ActionsTriggered) != 3 {
		t.Fatalf("expected 3 actions triggered (alert + reduce + halt), got %d", len(status.ActionsTriggered))
	}

	if !status.IsHalted {
		t.Error("expected IsHalted = true at 10% drawdown")
	}
	if dp.IsNewEntryAllowed() {
		t.Error("new entries should NOT be allowed at 10% drawdown")
	}
}

func TestDrawdownProtector_GradualDrawdown(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Drop to 97000 -> no trigger yet (3%).
	s1 := dp.Update(97000)
	if len(s1.ActionsTriggered) != 0 {
		t.Errorf("expected 0 actions at 3%%, got %d", len(s1.ActionsTriggered))
	}

	// Drop to 94500 -> triggers warning (5.5%).
	s2 := dp.Update(94500)
	if len(s2.ActionsTriggered) != 1 {
		t.Errorf("expected 1 action at 5.5%%, got %d", len(s2.ActionsTriggered))
	}
	if s2.ActionsTriggered[0].Action != ActionAlert {
		t.Errorf("expected alert, got %v", s2.ActionsTriggered[0].Action)
	}

	// Drop to 91500 -> triggers reduce (8.5%).
	s3 := dp.Update(91500)
	if len(s3.ActionsTriggered) != 1 {
		t.Errorf("expected 1 action at 8.5%% (reduce only, alert already fired), got %d", len(s3.ActionsTriggered))
	}
	if s3.ActionsTriggered[0].Action != ActionReduceSize {
		t.Errorf("expected reduce_size, got %v", s3.ActionsTriggered[0].Action)
	}

	// Drop to 89500 -> triggers halt (10.5%).
	s4 := dp.Update(89500)
	if len(s4.ActionsTriggered) != 1 {
		t.Errorf("expected 1 action at 10.5%% (halt only), got %d", len(s4.ActionsTriggered))
	}
	if s4.ActionsTriggered[0].Action != ActionHaltEntries {
		t.Errorf("expected halt_entries, got %v", s4.ActionsTriggered[0].Action)
	}
}

func TestDrawdownProtector_NoRepeatTriggers(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Trigger at 5%.
	dp.Update(95000)

	// Stay at same level -> no new triggers.
	s := dp.Update(94500)
	if len(s.ActionsTriggered) != 0 {
		t.Errorf("expected 0 new triggers (already fired), got %d", len(s.ActionsTriggered))
	}
}

func TestDrawdownProtector_Recovery_ResetsTriggers(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Trigger alert at 5%.
	dp.Update(95000)

	// Recover to new peak.
	dp.Update(102000)

	// Verify new peak was set.
	status := dp.Status()
	if status.PeakValue != 102000 {
		t.Errorf("peak = %f, expected 102000 after recovery", status.PeakValue)
	}

	// Now drawdown from new peak should re-trigger.
	s := dp.Update(96900) // 5% below 102000 = 96900
	if len(s.ActionsTriggered) != 1 {
		t.Errorf("expected 1 trigger after recovery + new drawdown, got %d", len(s.ActionsTriggered))
	}
}

func TestDrawdownProtector_MaxDrawdown(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	dp.Update(92000)  // 8% drawdown
	dp.Update(95000)  // partial recovery
	dp.Update(93000)  // 7% drawdown (peak is still 100000)

	status := dp.Status()
	if status.MaxDDPct < 0.0799 || status.MaxDDPct > 0.0801 {
		t.Errorf("MaxDDPct = %f, expected ~0.08", status.MaxDDPct)
	}
}

func TestDrawdownProtector_Reset(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	dp.Update(90000) // 10% drawdown, all triggers fire
	dp.Reset(100000)

	status := dp.Status()
	if status.CurrentDDPct != 0 {
		t.Errorf("drawdown after reset = %f, expected 0", status.CurrentDDPct)
	}
	if status.MaxDDPct != 0 {
		t.Errorf("max drawdown after reset = %f, expected 0", status.MaxDDPct)
	}
	if dp.IsNewEntryAllowed() != true {
		t.Error("entries should be allowed after reset")
	}
	if dp.GetSizeMultiplier() != 1.0 {
		t.Errorf("size multiplier after reset = %f, expected 1.0", dp.GetSizeMultiplier())
	}
}

func TestDrawdownProtector_ForceLiquidate(t *testing.T) {
	cfg := DrawdownConfig{
		Triggers: []DrawdownTrigger{
			{ThresholdPct: 0.05, Action: ActionAlert},
			{ThresholdPct: 0.15, Action: ActionForceLiquidate},
		},
	}
	dp := NewDrawdownProtector(100000, cfg)

	status := dp.Update(84000) // 16% drawdown

	hasLiquidate := false
	for _, a := range status.ActionsTriggered {
		if a.Action == ActionForceLiquidate {
			hasLiquidate = true
		}
	}
	if !hasLiquidate {
		t.Error("expected force_liquidate action at 16% drawdown")
	}
	if !status.IsHalted {
		t.Error("expected IsHalted after force liquidate")
	}
}

func TestDrawdownProtector_CallbackFired(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	var mu sync.Mutex
	var received []TriggeredAction
	dp.OnAction(func(a TriggeredAction) {
		mu.Lock()
		received = append(received, a)
		mu.Unlock()
	})

	dp.Update(94000) // 6% drawdown -> alert fires

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 {
		t.Errorf("expected 1 callback, got %d", len(received))
	}
	if len(received) > 0 && received[0].Action != ActionAlert {
		t.Errorf("expected alert callback, got %v", received[0].Action)
	}
}

func TestDrawdownProtector_GetAllActions(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	dp.Update(94000) // alert
	dp.Update(91000) // reduce
	dp.Update(89000) // halt

	actions := dp.GetAllActions()
	if len(actions) != 3 {
		t.Errorf("expected 3 historical actions, got %d", len(actions))
	}
}

func TestDrawdownProtector_PerStrategy(t *testing.T) {
	cfg := DrawdownConfig{
		Triggers: []DrawdownTrigger{
			{ThresholdPct: 0.05, Action: ActionAlert},
		},
		Strategy: "momentum",
	}
	dp := NewDrawdownProtector(50000, cfg)

	status := dp.Update(47000)
	if status.Strategy != "momentum" {
		t.Errorf("strategy = %q, expected 'momentum'", status.Strategy)
	}
}

func TestDrawdownProtector_EdgeCase_ZeroInitialValue(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(0, cfg)

	// Should default to 1.0.
	status := dp.Status()
	if status.PeakValue != 1.0 {
		t.Errorf("peak = %f, expected 1.0 (defaulted from 0)", status.PeakValue)
	}
}

func TestDrawdownProtector_EdgeCase_ValueGoesUp(t *testing.T) {
	cfg := DefaultDrawdownConfig()
	dp := NewDrawdownProtector(100000, cfg)

	// Value only goes up -> no drawdown, no triggers.
	s1 := dp.Update(105000)
	if len(s1.ActionsTriggered) != 0 {
		t.Error("should have no triggers when value increases")
	}
	if s1.CurrentDDPct != 0 {
		t.Errorf("drawdown should be 0 when at new peak, got %f", s1.CurrentDDPct)
	}

	s2 := dp.Update(110000)
	if s2.PeakValue != 110000 {
		t.Errorf("peak should update to 110000, got %f", s2.PeakValue)
	}
}

func TestDrawdownProtector_MultipleStrategies(t *testing.T) {
	// Each strategy gets its own protector.
	dp1 := NewDrawdownProtector(50000, DrawdownConfig{
		Triggers: []DrawdownTrigger{{ThresholdPct: 0.05, Action: ActionAlert}},
		Strategy: "momentum",
	})
	dp2 := NewDrawdownProtector(50000, DrawdownConfig{
		Triggers: []DrawdownTrigger{{ThresholdPct: 0.05, Action: ActionAlert}},
		Strategy: "mean_reversion",
	})

	// Momentum drops.
	s1 := dp1.Update(47000)
	if len(s1.ActionsTriggered) != 1 {
		t.Error("momentum should trigger alert")
	}

	// Mean reversion is fine.
	s2 := dp2.Update(49000)
	if len(s2.ActionsTriggered) != 0 {
		t.Error("mean_reversion should not trigger (only 2% drawdown)")
	}
}
