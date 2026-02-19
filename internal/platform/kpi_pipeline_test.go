package platform

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func mkTrade(id, symbol string, pnl float64, exitReason string, exitTime time.Time) TradeRecord {
	return TradeRecord{
		TradeID:    id,
		Symbol:     symbol,
		Side:       "buy",
		Qty:        10,
		EntryPrice: 195.0,
		ExitPrice:  195.0 + pnl/10,
		FillPrice:  195.01,
		Slippage:   0.01,
		HoldTime:   3600, // 1 hour
		ExitReason: exitReason,
		PnL:        pnl,
		Commission: 1.0,
		StrategyID: "momentum",
		BrokerName: "alpaca",
		EntryTime:  exitTime.Add(-time.Hour),
		ExitTime:   exitTime,
	}
}

func TestKPIPipeline_RecordTrade(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	kp.RecordTrade(mkTrade("t1", "AAPL", 50, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", -20, "stop_loss", now))
	kp.RecordTrade(mkTrade("t3", "MSFT", 30, "take_profit", now))

	if kp.TradeCount() != 3 {
		t.Errorf("trade count = %d, want 3", kp.TradeCount())
	}
}

func TestKPIPipeline_DailyReport(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", -30, "stop_loss", now))
	kp.RecordTrade(mkTrade("t3", "MSFT", 50, "take_profit", now))

	report, err := kp.DailyReport(today)
	if err != nil {
		t.Fatalf("DailyReport: %v", err)
	}

	if report.TradeCount != 3 {
		t.Errorf("trade count = %d, want 3", report.TradeCount)
	}
	if report.WinCount != 2 {
		t.Errorf("win count = %d, want 2", report.WinCount)
	}
	if report.LossCount != 1 {
		t.Errorf("loss count = %d, want 1", report.LossCount)
	}

	expectedWinRate := 2.0 / 3.0
	if math.Abs(report.WinRate-expectedWinRate) > 0.01 {
		t.Errorf("win rate = %.4f, want %.4f", report.WinRate, expectedWinRate)
	}

	expectedPnL := 120.0 // 100 - 30 + 50
	if math.Abs(report.TotalPnL-expectedPnL) > 0.01 {
		t.Errorf("total PnL = %.2f, want %.2f", report.TotalPnL, expectedPnL)
	}

	if report.MaxWin != 100 {
		t.Errorf("max win = %.2f, want 100", report.MaxWin)
	}
	if report.MaxLoss != -30 {
		t.Errorf("max loss = %.2f, want -30", report.MaxLoss)
	}
}

func TestKPIPipeline_DailyReport_NotFound(t *testing.T) {
	kp := NewKPIPipeline()
	_, err := kp.DailyReport("2099-01-01")
	if err == nil {
		t.Error("expected error for missing date")
	}
}

func TestKPIPipeline_WinRate(t *testing.T) {
	tests := []struct {
		name    string
		pnls    []float64
		wantWR  float64
	}{
		{"all wins", []float64{10, 20, 30}, 1.0},
		{"all losses", []float64{-10, -20}, 0.0},
		{"mixed", []float64{10, -5, 20, -10, 30}, 0.6},
		{"breakeven counts as loss", []float64{0, 10}, 0.5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kp := NewKPIPipeline()
			now := time.Now().UTC()
			for i, pnl := range tt.pnls {
				kp.RecordTrade(mkTrade(
					"t"+string(rune('0'+i)), "AAPL", pnl, "signal", now,
				))
			}

			report, _ := kp.DailyReport(now.Format("2006-01-02"))
			if math.Abs(report.WinRate-tt.wantWR) > 0.01 {
				t.Errorf("win rate = %.4f, want %.4f", report.WinRate, tt.wantWR)
			}
		})
	}
}

func TestKPIPipeline_SharpeRatio(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	// All same PnL -> zero std dev -> Sharpe = 0.
	for i := 0; i < 10; i++ {
		kp.RecordTrade(mkTrade("t"+string(rune('a'+i)), "AAPL", 10, "signal", now))
	}

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	if report.SharpeRatio != 0 {
		t.Errorf("constant PnL Sharpe = %f, want 0", report.SharpeRatio)
	}
}

func TestKPIPipeline_SharpeRatio_PositiveMean(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	// Consistently positive with some variance.
	pnls := []float64{10, 15, 8, 12, 20, 14, 9, 18}
	for i, pnl := range pnls {
		kp.RecordTrade(mkTrade("t"+string(rune('a'+i)), "AAPL", pnl, "signal", now))
	}

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	if report.SharpeRatio <= 0 {
		t.Errorf("positive mean Sharpe = %f, want > 0", report.SharpeRatio)
	}
}

func TestKPIPipeline_ProfitFactor(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	// Gross wins = 200, gross losses = 100 -> PF = 2.0.
	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t3", "AAPL", -50, "stop_loss", now))
	kp.RecordTrade(mkTrade("t4", "AAPL", -50, "stop_loss", now))

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	if math.Abs(report.ProfitFactor-2.0) > 0.01 {
		t.Errorf("profit factor = %.2f, want 2.0", report.ProfitFactor)
	}
}

func TestKPIPipeline_ProfitFactor_NoLosses(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", 50, "signal", now))

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	// No losses => sentinel value 9999.99 (finite, JSON-safe).
	if report.ProfitFactor != 9999.99 {
		t.Errorf("no-loss profit factor = %f, want 9999.99", report.ProfitFactor)
	}
}

func TestKPIPipeline_ByStrategy(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	t1 := mkTrade("t1", "AAPL", 100, "signal", now)
	t1.StrategyID = "alpha"
	t2 := mkTrade("t2", "AAPL", -30, "stop_loss", now)
	t2.StrategyID = "beta"

	kp.RecordTrade(t1)
	kp.RecordTrade(t2)

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	if report.ByStrategy["alpha"] != 100 {
		t.Errorf("alpha PnL = %.2f, want 100", report.ByStrategy["alpha"])
	}
	if report.ByStrategy["beta"] != -30 {
		t.Errorf("beta PnL = %.2f, want -30", report.ByStrategy["beta"])
	}
}

func TestKPIPipeline_ByExitReason(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", -30, "stop_loss", now))
	kp.RecordTrade(mkTrade("t3", "AAPL", 50, "signal", now))

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	if report.ByExitReason["signal"] != 2 {
		t.Errorf("signal exits = %d, want 2", report.ByExitReason["signal"])
	}
	if report.ByExitReason["stop_loss"] != 1 {
		t.Errorf("stop_loss exits = %d, want 1", report.ByExitReason["stop_loss"])
	}
}

func TestKPIPipeline_D1Payload(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))

	payload, err := kp.D1Payload(today)
	if err != nil {
		t.Fatalf("D1Payload: %v", err)
	}

	if payload.Date != today {
		t.Errorf("date = %q, want %q", payload.Date, today)
	}
	if payload.Source != "kpi_pipeline" {
		t.Errorf("source = %q, want kpi_pipeline", payload.Source)
	}
	if payload.KPIs["trade_count"] != 1 {
		t.Errorf("trade_count KPI = %f, want 1", payload.KPIs["trade_count"])
	}
	if payload.KPIs["total_pnl"] != 100 {
		t.Errorf("total_pnl KPI = %f, want 100", payload.KPIs["total_pnl"])
	}
}

func TestKPIPipeline_D1PayloadJSON(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))

	data, err := kp.D1PayloadJSON(today)
	if err != nil {
		t.Fatalf("D1PayloadJSON: %v", err)
	}

	var payload D1SyncPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Date != today {
		t.Errorf("date = %q, want %q", payload.Date, today)
	}
}

func TestKPIPipeline_EmailSummary(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", -30, "stop_loss", now))

	summary, err := kp.EmailSummary(today)
	if err != nil {
		t.Fatalf("EmailSummary: %v", err)
	}

	if !strings.Contains(summary, "Trading Summary") {
		t.Error("summary missing header")
	}
	if !strings.Contains(summary, "Trades:") {
		t.Error("summary missing trade count")
	}
	if !strings.Contains(summary, "Win Rate:") {
		t.Error("summary missing win rate")
	}
}

func TestKPIPipeline_EmailSummary_NotFound(t *testing.T) {
	kp := NewKPIPipeline()
	_, err := kp.EmailSummary("2099-01-01")
	if err == nil {
		t.Error("expected error for missing date")
	}
}

func TestKPIPipeline_WeeklyReport(t *testing.T) {
	kp := NewKPIPipeline()

	// Create trades across a week.
	monday := time.Date(2026, 2, 16, 12, 0, 0, 0, time.UTC) // Monday
	tuesday := monday.AddDate(0, 0, 1)
	wednesday := monday.AddDate(0, 0, 2)

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", monday))
	kp.RecordTrade(mkTrade("t2", "AAPL", -30, "stop_loss", tuesday))
	kp.RecordTrade(mkTrade("t3", "MSFT", 50, "take_profit", wednesday))

	report, err := kp.WeeklyReport("2026-02-17") // Tuesday
	if err != nil {
		t.Fatalf("WeeklyReport: %v", err)
	}

	if report.TradeCount != 3 {
		t.Errorf("weekly trade count = %d, want 3", report.TradeCount)
	}
	if math.Abs(report.TotalPnL-120) > 0.01 {
		t.Errorf("weekly PnL = %.2f, want 120", report.TotalPnL)
	}
}

func TestKPIPipeline_Dates(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1)

	kp.RecordTrade(mkTrade("t1", "AAPL", 100, "signal", now))
	kp.RecordTrade(mkTrade("t2", "AAPL", 50, "signal", yesterday))

	dates := kp.Dates()
	if len(dates) != 2 {
		t.Errorf("dates count = %d, want 2", len(dates))
	}
	// Should be sorted ascending.
	if len(dates) >= 2 && dates[0] > dates[1] {
		t.Error("dates not sorted ascending")
	}
}

func TestComputeSharpe(t *testing.T) {
	tests := []struct {
		name string
		pnls []float64
		want float64
	}{
		{"empty", nil, 0},
		{"single", []float64{10}, 0},
		{"constant", []float64{5, 5, 5}, 0},
		{"positive mean", []float64{10, 20, 30}, 1.0}, // rough check
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := computeSharpe(tt.pnls)
			if tt.want == 0 {
				if got != 0 {
					t.Errorf("Sharpe = %f, want 0", got)
				}
			} else {
				if got <= 0 {
					t.Errorf("Sharpe = %f, want > 0", got)
				}
			}
		})
	}
}

func TestKPIPipeline_AvgSlippage(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()

	t1 := mkTrade("t1", "AAPL", 100, "signal", now)
	t1.Slippage = 0.02
	t2 := mkTrade("t2", "AAPL", 50, "signal", now)
	t2.Slippage = 0.04

	kp.RecordTrade(t1)
	kp.RecordTrade(t2)

	report, _ := kp.DailyReport(now.Format("2006-01-02"))
	expected := 0.03 // (0.02 + 0.04) / 2
	if math.Abs(report.AvgSlippage-expected) > 0.001 {
		t.Errorf("avg slippage = %f, want %f", report.AvgSlippage, expected)
	}
}

func TestKPIPipeline_HundredTrades(t *testing.T) {
	kp := NewKPIPipeline()
	now := time.Now().UTC()
	today := now.Format("2006-01-02")

	// Acceptance test: after 100 trades, daily report shows win rate, avg PnL, Sharpe.
	for i := 0; i < 100; i++ {
		pnl := float64((i % 3) * 10) // 0, 10, 20, 0, 10, 20, ...
		if i%5 == 0 {
			pnl = -15 // some losses
		}
		kp.RecordTrade(mkTrade(
			"t"+string(rune(i)), "AAPL", pnl, "signal", now,
		))
	}

	report, err := kp.DailyReport(today)
	if err != nil {
		t.Fatalf("DailyReport: %v", err)
	}

	if report.TradeCount != 100 {
		t.Errorf("trade count = %d, want 100", report.TradeCount)
	}
	if report.WinRate < 0 || report.WinRate > 1 {
		t.Errorf("win rate = %f, out of [0,1]", report.WinRate)
	}
	if math.IsNaN(report.AvgPnL) {
		t.Error("avg PnL is NaN")
	}
	// Sharpe is computable with 100 trades.
	if math.IsNaN(report.SharpeRatio) {
		t.Error("Sharpe ratio is NaN")
	}
}

func TestNewKPIPipeline(t *testing.T) {
	kp := NewKPIPipeline()
	if kp == nil {
		t.Fatal("NewKPIPipeline returned nil")
	}
	if kp.TradeCount() != 0 {
		t.Errorf("new pipeline trade count = %d, want 0", kp.TradeCount())
	}
}
