package platform

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// TradeRecord captures per-trade metrics for KPI aggregation.
type TradeRecord struct {
	TradeID    string    `json:"trade_id"`
	Symbol     string    `json:"symbol"`
	Side       string    `json:"side"`
	Qty        float64   `json:"qty"`
	EntryPrice float64   `json:"entry_price"`
	ExitPrice  float64   `json:"exit_price"`
	FillPrice  float64   `json:"fill_price"`
	Slippage   float64   `json:"slippage"` // actual - expected price
	HoldTime   int       `json:"hold_time_seconds"`
	ExitReason string    `json:"exit_reason"` // "signal", "stop_loss", "take_profit", "timeout"
	PnL        float64   `json:"pnl"`
	Commission float64   `json:"commission"`
	StrategyID string    `json:"strategy_id,omitempty"`
	BrokerName string    `json:"broker_name,omitempty"`
	EntryTime  time.Time `json:"entry_time"`
	ExitTime   time.Time `json:"exit_time"`
}

// DailyKPIReport holds aggregated KPIs for a single day.
type DailyKPIReport struct {
	Date           string             `json:"date"`
	TradeCount     int                `json:"trade_count"`
	WinCount       int                `json:"win_count"`
	LossCount      int                `json:"loss_count"`
	WinRate        float64            `json:"win_rate"`
	TotalPnL       float64            `json:"total_pnl"`
	AvgPnL         float64            `json:"avg_pnl"`
	MaxWin         float64            `json:"max_win"`
	MaxLoss        float64            `json:"max_loss"`
	AvgHoldTime    float64            `json:"avg_hold_time_seconds"`
	AvgSlippage    float64            `json:"avg_slippage"`
	TotalCommission float64           `json:"total_commission"`
	SharpeRatio    float64            `json:"sharpe_ratio"`
	ProfitFactor   float64            `json:"profit_factor"`
	ByStrategy     map[string]float64 `json:"by_strategy,omitempty"`
	ByExitReason   map[string]int     `json:"by_exit_reason,omitempty"`
}

// WeeklyKPIReport aggregates daily reports into a weekly summary.
type WeeklyKPIReport struct {
	WeekStart      string           `json:"week_start"`
	WeekEnd        string           `json:"week_end"`
	TradeCount     int              `json:"trade_count"`
	WinRate        float64          `json:"win_rate"`
	TotalPnL       float64          `json:"total_pnl"`
	SharpeRatio    float64          `json:"sharpe_ratio"`
	DailyReports   []DailyKPIReport `json:"daily_reports"`
}

// D1SyncPayload is the JSON structure for syncing KPIs to D1.
type D1SyncPayload struct {
	Date    string             `json:"date"`
	Source  string             `json:"source"`
	KPIs    map[string]float64 `json:"kpis"`
	SyncAt  string             `json:"sync_at"`
}

// KPIPipeline captures trade execution data and aggregates KPIs.
type KPIPipeline struct {
	mu      sync.RWMutex
	trades  []TradeRecord
	daily   map[string]*DailyKPIReport // date -> report
	maxDays int
}

// NewKPIPipeline creates a new KPI pipeline.
func NewKPIPipeline() *KPIPipeline {
	return &KPIPipeline{
		daily:   make(map[string]*DailyKPIReport),
		maxDays: 90, // retain 90 days of history
	}
}

// RecordTrade adds a trade record and updates the daily KPI report.
func (kp *KPIPipeline) RecordTrade(trade TradeRecord) {
	kp.mu.Lock()
	defer kp.mu.Unlock()

	kp.trades = append(kp.trades, trade)

	// Trim old trades.
	cutoff := time.Now().AddDate(0, 0, -kp.maxDays)
	var trimmed []TradeRecord
	for _, t := range kp.trades {
		if t.ExitTime.After(cutoff) {
			trimmed = append(trimmed, t)
		}
	}
	kp.trades = trimmed

	// Recompute daily report for this trade's date.
	date := trade.ExitTime.UTC().Format("2006-01-02")
	kp.recomputeDaily(date)
}

// DailyReport returns the KPI report for a specific date.
func (kp *KPIPipeline) DailyReport(date string) (*DailyKPIReport, error) {
	kp.mu.RLock()
	defer kp.mu.RUnlock()

	report, ok := kp.daily[date]
	if !ok {
		return nil, fmt.Errorf("no report for date %s", date)
	}
	cp := *report
	return &cp, nil
}

// WeeklyReport aggregates daily reports for the week containing the given date.
func (kp *KPIPipeline) WeeklyReport(date string) (*WeeklyKPIReport, error) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil, fmt.Errorf("invalid date format: %w", err)
	}

	// Find Monday of the week.
	weekday := t.Weekday()
	offset := int(weekday - time.Monday)
	if offset < 0 {
		offset += 7
	}
	monday := t.AddDate(0, 0, -offset)
	friday := monday.AddDate(0, 0, 4)

	kp.mu.RLock()
	defer kp.mu.RUnlock()

	report := &WeeklyKPIReport{
		WeekStart: monday.Format("2006-01-02"),
		WeekEnd:   friday.Format("2006-01-02"),
	}

	var allPnLs []float64
	for d := monday; !d.After(friday); d = d.AddDate(0, 0, 1) {
		dateStr := d.Format("2006-01-02")
		if daily, ok := kp.daily[dateStr]; ok {
			report.DailyReports = append(report.DailyReports, *daily)
			report.TradeCount += daily.TradeCount
			report.TotalPnL += daily.TotalPnL

			// Collect individual trade PnLs for Sharpe.
			for _, trade := range kp.tradesForDate(dateStr) {
				allPnLs = append(allPnLs, trade.PnL)
			}
		}
	}

	if report.TradeCount > 0 {
		wins := 0
		for _, r := range report.DailyReports {
			wins += r.WinCount
		}
		report.WinRate = float64(wins) / float64(report.TradeCount)
	}

	report.SharpeRatio = computeSharpe(allPnLs)

	return report, nil
}

// D1Payload generates a D1SyncPayload for the given date.
func (kp *KPIPipeline) D1Payload(date string) (*D1SyncPayload, error) {
	kp.mu.RLock()
	defer kp.mu.RUnlock()

	report, ok := kp.daily[date]
	if !ok {
		return nil, fmt.Errorf("no report for date %s", date)
	}

	kpis := map[string]float64{
		"trade_count":      float64(report.TradeCount),
		"win_count":        float64(report.WinCount),
		"loss_count":       float64(report.LossCount),
		"win_rate":         report.WinRate,
		"total_pnl":        report.TotalPnL,
		"avg_pnl":          report.AvgPnL,
		"max_win":          report.MaxWin,
		"max_loss":         report.MaxLoss,
		"avg_hold_time":    report.AvgHoldTime,
		"avg_slippage":     report.AvgSlippage,
		"total_commission": report.TotalCommission,
		"sharpe_ratio":     report.SharpeRatio,
		"profit_factor":    report.ProfitFactor,
	}

	return &D1SyncPayload{
		Date:   date,
		Source: "kpi_pipeline",
		KPIs:   kpis,
		SyncAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// D1PayloadJSON returns the D1 sync payload as a JSON byte slice.
func (kp *KPIPipeline) D1PayloadJSON(date string) ([]byte, error) {
	payload, err := kp.D1Payload(date)
	if err != nil {
		return nil, err
	}
	return json.Marshal(payload)
}

// EmailSummary returns a human-readable text summary for the given date.
func (kp *KPIPipeline) EmailSummary(date string) (string, error) {
	kp.mu.RLock()
	defer kp.mu.RUnlock()

	report, ok := kp.daily[date]
	if !ok {
		return "", fmt.Errorf("no report for date %s", date)
	}

	summary := fmt.Sprintf("Trading Summary for %s\n", date)
	summary += fmt.Sprintf("===========================\n")
	summary += fmt.Sprintf("Trades:        %d\n", report.TradeCount)
	summary += fmt.Sprintf("Win Rate:      %.1f%%\n", report.WinRate*100)
	summary += fmt.Sprintf("Total P&L:     $%.2f\n", report.TotalPnL)
	summary += fmt.Sprintf("Avg P&L:       $%.2f\n", report.AvgPnL)
	summary += fmt.Sprintf("Max Win:       $%.2f\n", report.MaxWin)
	summary += fmt.Sprintf("Max Loss:      $%.2f\n", report.MaxLoss)
	summary += fmt.Sprintf("Sharpe Ratio:  %.3f\n", report.SharpeRatio)
	summary += fmt.Sprintf("Profit Factor: %.3f\n", report.ProfitFactor)
	summary += fmt.Sprintf("Avg Hold Time: %.0fs\n", report.AvgHoldTime)
	summary += fmt.Sprintf("Avg Slippage:  $%.4f\n", report.AvgSlippage)
	summary += fmt.Sprintf("Commissions:   $%.2f\n", report.TotalCommission)

	return summary, nil
}

// TradeCount returns the total number of recorded trades.
func (kp *KPIPipeline) TradeCount() int {
	kp.mu.RLock()
	defer kp.mu.RUnlock()
	return len(kp.trades)
}

// Dates returns all dates with KPI data, sorted ascending.
func (kp *KPIPipeline) Dates() []string {
	kp.mu.RLock()
	defer kp.mu.RUnlock()

	dates := make([]string, 0, len(kp.daily))
	for d := range kp.daily {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	return dates
}

// ---------- internal ----------

// recomputeDaily rebuilds the daily report from trade records. Must be
// called with mu held.
func (kp *KPIPipeline) recomputeDaily(date string) {
	trades := kp.tradesForDate(date)
	if len(trades) == 0 {
		delete(kp.daily, date)
		return
	}

	report := &DailyKPIReport{
		Date:         date,
		TradeCount:   len(trades),
		ByStrategy:   make(map[string]float64),
		ByExitReason: make(map[string]int),
	}

	var totalPnL, totalSlippage, totalCommission float64
	var totalHoldTime int
	var grossWins, grossLosses float64
	var pnls []float64

	for _, t := range trades {
		totalPnL += t.PnL
		totalSlippage += t.Slippage
		totalCommission += t.Commission
		totalHoldTime += t.HoldTime
		pnls = append(pnls, t.PnL)

		if t.PnL > 0 {
			report.WinCount++
			grossWins += t.PnL
			if t.PnL > report.MaxWin {
				report.MaxWin = t.PnL
			}
		} else if t.PnL < 0 {
			report.LossCount++
			grossLosses += math.Abs(t.PnL)
			if t.PnL < report.MaxLoss {
				report.MaxLoss = t.PnL
			}
		}

		if t.StrategyID != "" {
			report.ByStrategy[t.StrategyID] += t.PnL
		}
		if t.ExitReason != "" {
			report.ByExitReason[t.ExitReason]++
		}
	}

	report.TotalPnL = totalPnL
	report.AvgPnL = totalPnL / float64(len(trades))
	report.AvgHoldTime = float64(totalHoldTime) / float64(len(trades))
	report.AvgSlippage = totalSlippage / float64(len(trades))
	report.TotalCommission = totalCommission

	if report.TradeCount > 0 {
		report.WinRate = float64(report.WinCount) / float64(report.TradeCount)
	}

	if grossLosses > 0 {
		report.ProfitFactor = grossWins / grossLosses
	} else if grossWins > 0 {
		// Use a large finite sentinel instead of +Inf so JSON serialization works.
		report.ProfitFactor = 9999.99
	}

	report.SharpeRatio = computeSharpe(pnls)

	kp.daily[date] = report
}

// tradesForDate returns all trades that exited on the given date.
// Must be called with mu held (at least RLock).
func (kp *KPIPipeline) tradesForDate(date string) []TradeRecord {
	var out []TradeRecord
	for _, t := range kp.trades {
		if t.ExitTime.UTC().Format("2006-01-02") == date {
			out = append(out, t)
		}
	}
	return out
}

// computeSharpe calculates the Sharpe ratio from a slice of P&L values.
// Uses a 0% risk-free rate for simplicity.
func computeSharpe(pnls []float64) float64 {
	if len(pnls) < 2 {
		return 0
	}

	var sum float64
	for _, p := range pnls {
		sum += p
	}
	mean := sum / float64(len(pnls))

	var sumSqDiff float64
	for _, p := range pnls {
		diff := p - mean
		sumSqDiff += diff * diff
	}
	stddev := math.Sqrt(sumSqDiff / float64(len(pnls)-1))

	if stddev == 0 {
		return 0
	}
	return mean / stddev
}
