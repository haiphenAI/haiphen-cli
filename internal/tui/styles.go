package tui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

// Theme holds the lipgloss color palette for the TUI.
type Theme struct {
	Primary lipgloss.Color
	Success lipgloss.Color
	Warning lipgloss.Color
	Error   lipgloss.Color
	Muted   lipgloss.Color
	Text    lipgloss.Color
	Accent  lipgloss.Color
}

// DefaultTheme returns the Haiphen brand palette.
func DefaultTheme() Theme {
	return Theme{
		Primary: lipgloss.Color("#5A9BD4"),
		Success: lipgloss.Color("#10B981"),
		Warning: lipgloss.Color("#F59E0B"),
		Error:   lipgloss.Color("#EF4444"),
		Muted:   lipgloss.Color("#6B7280"),
		Text:    lipgloss.Color("#e2e8f0"),
		Accent:  lipgloss.Color("#8B5CF6"),
	}
}

var T = DefaultTheme()

// Preset lipgloss styles.
var (
	HeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(T.Primary).
			PaddingLeft(1)

	SubheaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(T.Text)

	PanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(T.Muted).
			Padding(0, 1)

	PanelTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(T.Primary).
			PaddingBottom(1)

	TableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(T.Primary).
				PaddingRight(2)

	SelectedRowStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(T.Primary).
				Background(lipgloss.Color("#1a2332"))

	NormalRowStyle = lipgloss.NewStyle().
			PaddingRight(2)

	AltRowStyle = lipgloss.NewStyle().
			PaddingRight(2).
			Foreground(lipgloss.Color("#d1d5db"))

	MutedStyle = lipgloss.NewStyle().
			Foreground(T.Muted)

	ErrorStyle = lipgloss.NewStyle().
			Foreground(T.Error).
			Bold(true)

	SuccessStyle = lipgloss.NewStyle().
			Foreground(T.Success)

	WarningStyle = lipgloss.NewStyle().
			Foreground(T.Warning)

	HelpStyle = lipgloss.NewStyle().
			Foreground(T.Muted).
			Italic(true)
)

// ScoreBadge returns a colored score badge.
func ScoreBadge(score float64) string {
	s := fmt.Sprintf("%.1f", score)
	switch {
	case score >= 7.0:
		return lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#000")).
			Background(T.Error).
			Padding(0, 1).
			Render(s)
	case score >= 4.0:
		return lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#000")).
			Background(T.Warning).
			Padding(0, 1).
			Render(s)
	default:
		return lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#000")).
			Background(T.Success).
			Padding(0, 1).
			Render(s)
	}
}

// SeverityBadge returns a colored severity indicator.
func SeverityBadge(severity string) string {
	switch severity {
	case "critical":
		return lipgloss.NewStyle().Bold(true).Foreground(T.Error).Render("CRIT")
	case "high":
		return lipgloss.NewStyle().Bold(true).Foreground(T.Warning).Render("HIGH")
	case "medium":
		return lipgloss.NewStyle().Foreground(T.Primary).Render("MED")
	case "low":
		return lipgloss.NewStyle().Foreground(T.Success).Render("LOW")
	default:
		return MutedStyle.Render(severity)
	}
}

// SignalTypeBadge returns a styled signal type label.
func SignalTypeBadge(signal string) string {
	switch signal {
	case "vulnerability":
		return lipgloss.NewStyle().Foreground(T.Error).Render("vuln")
	case "regulatory":
		return lipgloss.NewStyle().Foreground(T.Warning).Render("reg")
	case "performance":
		return lipgloss.NewStyle().Foreground(T.Primary).Render("perf")
	case "incident":
		return lipgloss.NewStyle().Foreground(T.Accent).Render("inc")
	default:
		return MutedStyle.Render(signal)
	}
}

// ScoreColor returns the lipgloss color for a 0-100 score.
func ScoreColor(score float64) lipgloss.Color {
	switch {
	case score >= 70:
		return T.Error
	case score >= 40:
		return T.Warning
	default:
		return T.Success
	}
}

// ServiceIcon returns a status icon for a pipeline service result.
func ServiceIcon(status string) string {
	switch status {
	case "success", "complete":
		return SuccessStyle.Render("✓")
	case "error", "failed":
		return ErrorStyle.Render("✗")
	case "skipped":
		return MutedStyle.Render("○")
	default:
		return MutedStyle.Render("·")
	}
}
