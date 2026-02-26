package notify

import (
	"context"
	"encoding/json"
	"time"

	"github.com/haiphen/haiphen-cli/internal/util"
)

// Prefs mirrors the notification_prefs D1 row returned by the API.
type Prefs struct {
	Volume                string  `json:"volume"`
	AutomationMode        string  `json:"automation_mode"`
	SymbolsJSON           *string `json:"symbols_json"`
	PnlThresholdUSD       *float64 `json:"pnl_threshold_usd"`
	DrawdownThresholdPct  *float64 `json:"drawdown_threshold_pct"`
	OpportunitySpikeCount *int     `json:"opportunity_spike_count"`
	QuietStartUTC         *string  `json:"quiet_start_utc"`
	QuietEndUTC           *string  `json:"quiet_end_utc"`
	CooldownSeconds       int      `json:"cooldown_seconds"`
}

// DefaultPrefs returns the server-side defaults.
func DefaultPrefs() *Prefs {
	return &Prefs{
		Volume:          "high",
		AutomationMode:  "notify_only",
		CooldownSeconds: 300,
	}
}

// FetchPrefs calls GET /v1/notifications/prefs.
func FetchPrefs(ctx context.Context, origin, token string) (*Prefs, error) {
	data, err := util.ServiceGet(ctx, origin, "/v1/notifications/prefs", token)
	if err != nil {
		return nil, err
	}

	var resp struct {
		OK    bool  `json:"ok"`
		Prefs Prefs `json:"prefs"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return &resp.Prefs, nil
}

// UpdatePrefs calls PUT /v1/notifications/prefs with the given fields.
func UpdatePrefs(ctx context.Context, origin, token string, fields map[string]interface{}) error {
	_, err := util.ServicePut(ctx, origin, "/v1/notifications/prefs", token, fields)
	return err
}

// eventPriority maps event types to priority levels.
// "critical" events pass all volume levels except off.
// "important" events pass high and medium.
// "routine" events only pass high.
var eventPriority = map[string]string{
	"order_failed":     "critical",
	"entry_triggered":  "important",
	"exit_triggered":   "important",
	"order_placed":     "important",
	"cooldown_blocked": "routine",
}

// ShouldNotify returns true if the event type passes the volume gate.
func ShouldNotify(prefs *Prefs, eventType string) bool {
	if prefs == nil {
		return false
	}

	priority, known := eventPriority[eventType]
	if !known {
		return false
	}

	switch prefs.Volume {
	case "off":
		return false
	case "low":
		return priority == "critical"
	case "medium":
		return priority == "critical" || priority == "important"
	case "high":
		return true
	default:
		return true
	}
}

// IsQuietHours returns true if the current UTC time falls within the quiet
// window defined by start and end (HH:MM strings). Handles overnight wrap.
// Returns false if either bound is nil.
func IsQuietHours(start, end *string) bool {
	if start == nil || end == nil {
		return false
	}

	now := time.Now().UTC()
	nowMin := now.Hour()*60 + now.Minute()

	startMin, ok := parseHHMM(*start)
	if !ok {
		return false
	}
	endMin, ok := parseHHMM(*end)
	if !ok {
		return false
	}

	if startMin <= endMin {
		// Same-day window: e.g. 22:00–23:00
		return nowMin >= startMin && nowMin < endMin
	}
	// Overnight wrap: e.g. 22:00–06:00
	return nowMin >= startMin || nowMin < endMin
}

// parseHHMM parses "HH:MM" into minutes since midnight.
func parseHHMM(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
