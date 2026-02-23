package signal

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/haiphen/haiphen-cli/internal/tui"
)

// StreamMessage is the raw envelope from WebSocket or SSE.
type StreamMessage struct {
	Type      string          `json:"type"`
	Ts        int64           `json:"ts,omitempty"`
	Plan      string          `json:"plan,omitempty"`
	Date      string          `json:"date,omitempty"`
	UpdatedAt string          `json:"updated_at,omitempty"`
	Rows      json.RawMessage `json:"rows,omitempty"`
	Source    string          `json:"source,omitempty"`
	Positions json.RawMessage `json:"positions,omitempty"`
}

// RenderJSONL outputs a single JSON line for JSONL mode.
func RenderJSONL(raw []byte) {
	// Compact the JSON onto a single line
	var compact json.RawMessage
	if json.Unmarshal(raw, &compact) == nil {
		out, err := json.Marshal(compact)
		if err == nil {
			fmt.Println(string(out))
			return
		}
	}
	fmt.Println(string(raw))
}

// RenderInteractive pretty-prints a stream message for terminal display.
func RenderInteractive(raw []byte) {
	var msg StreamMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		fmt.Printf("[%s] %s unknown: %s\n", timestamp(), tui.C(tui.Gray, "???"), truncate(string(raw), 80))
		return
	}

	ts := timestamp()

	switch msg.Type {
	case "hello":
		plan := msg.Plan
		if plan == "" {
			plan = "unknown"
		}
		fmt.Printf("%s Connected to signal feed (plan: %s)\n", tui.C(tui.Green, "✓"), plan)

	case "heartbeat":
		fmt.Printf("[%s] %s\n", tui.C(tui.Gray, ts), tui.C(tui.Gray, "heartbeat"))

	case "snapshot":
		kpiCount := countRows(msg.Rows)
		date := msg.Date
		if date == "" {
			date = "?"
		}
		fmt.Printf("[%s] %s    %s  %d KPIs\n",
			ts,
			tui.C(tui.Cyan, "snapshot"),
			date,
			kpiCount)
		renderTopKPIs(msg.Rows)

	case "metrics_update":
		date := msg.Date
		if date == "" {
			date = "?"
		}
		rowCount := 0
		if msg.Rows != nil {
			// rows field is an int in metrics_update
			json.Unmarshal(msg.Rows, &rowCount)
		}
		fmt.Printf("[%s] %s    %s  %d rows updated\n",
			ts,
			tui.C(tui.Yellow, "metrics"),
			date,
			rowCount)

	case "position_events":
		var positions []struct {
			ContractName string `json:"contract_name"`
			TradeStatus  string `json:"trade_status"`
			EntrySide    string `json:"entry_side"`
		}
		if msg.Positions != nil {
			json.Unmarshal(msg.Positions, &positions)
		}
		for _, p := range positions {
			fmt.Printf("[%s] %s    %s  %s  %s\n",
				ts,
				tui.C(tui.Magenta, "position"),
				p.ContractName,
				p.TradeStatus,
				p.EntrySide)
		}
		if len(positions) == 0 {
			fmt.Printf("[%s] %s    (empty)\n", ts, tui.C(tui.Magenta, "position"))
		}

	default:
		fmt.Printf("[%s] %s  %s\n", ts, tui.C(tui.Gray, msg.Type), truncate(string(raw), 60))
	}
}

func timestamp() string {
	return time.Now().Format("15:04:05")
}

func truncate(s string, maxLen int) string {
	if len(s) > maxLen {
		return s[:maxLen-3] + "..."
	}
	return s
}

func countRows(raw json.RawMessage) int {
	if raw == nil {
		return 0
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) == nil {
		return len(rows)
	}
	// Might be an int (metrics_update)
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	return 0
}

// renderTopKPIs shows a compact summary of key metrics from a snapshot.
func renderTopKPIs(raw json.RawMessage) {
	if raw == nil {
		return
	}
	var rows []struct {
		KPI   string `json:"kpi"`
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return
	}

	// Show a few highlight KPIs inline
	highlights := []string{"Daily PnL", "Win Rate", "Sharpe Ratio (90d)"}
	var parts []string
	for _, h := range highlights {
		for _, r := range rows {
			if strings.EqualFold(r.KPI, h) {
				parts = append(parts, fmt.Sprintf("%s: %s", r.KPI, r.Value))
				break
			}
		}
	}
	if len(parts) > 0 {
		fmt.Printf("          %s\n", tui.C(tui.Gray, strings.Join(parts, "  |  ")))
	}
}
