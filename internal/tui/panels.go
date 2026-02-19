package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// ImpactDimension represents one dimension in the impact assessment.
type ImpactDimension struct {
	Name   string
	Score  float64 // 0-10
	Weight float64
}

// ClassifiedThreat represents a classified threat from the synthesizer.
type ClassifiedThreat struct {
	Primitive  string
	Confidence string // high, medium, low
	Evidence   string
}

// OutreachPreview holds data for rendering an outreach email preview.
type OutreachPreview struct {
	Subject string
	To      string
	Body    string
}

// CrawlSourceDetail holds per-source crawl results.
type CrawlSourceDetail struct {
	Source       string
	LeadsFound  int
	DurationMs  int
	Error       string
}

// CredentialStatus represents a configured/unconfigured provider.
type CredentialStatus struct {
	Provider  string
	Configured bool
	UpdatedAt string
}

// RenderImpactChart renders a horizontal bar chart of impact dimensions.
func RenderImpactChart(impacts []ImpactDimension) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Impact Assessment"))
	b.WriteString("\n")

	maxLabelLen := 0
	for _, imp := range impacts {
		if len(imp.Name) > maxLabelLen {
			maxLabelLen = len(imp.Name)
		}
	}

	barMax := 25
	for _, imp := range impacts {
		label := lipgloss.NewStyle().Width(maxLabelLen + 1).Align(lipgloss.Right).
			Foreground(T.Text).Render(imp.Name)

		filled := int(imp.Score / 10.0 * float64(barMax))
		if filled < 0 {
			filled = 0
		}
		if filled > barMax {
			filled = barMax
		}

		barColor := T.Success
		if imp.Score >= 7 {
			barColor = T.Error
		} else if imp.Score >= 4 {
			barColor = T.Warning
		}

		bar := lipgloss.NewStyle().Foreground(barColor).Render(strings.Repeat("█", filled))
		empty := MutedStyle.Render(strings.Repeat("░", barMax-filled))
		val := lipgloss.NewStyle().Foreground(barColor).Bold(true).
			Render(fmt.Sprintf(" %.1f", imp.Score))

		b.WriteString(fmt.Sprintf("  %s %s%s%s\n", label, bar, empty, val))
	}

	return PanelStyle.Render(b.String())
}

// RenderThreatPanel renders classified threats with confidence badges.
func RenderThreatPanel(threats []ClassifiedThreat) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Threat Landscape"))
	b.WriteString("\n")

	for _, t := range threats {
		confStyle := MutedStyle
		confLabel := t.Confidence
		switch t.Confidence {
		case "high":
			confStyle = lipgloss.NewStyle().Foreground(T.Error).Bold(true)
		case "medium":
			confStyle = lipgloss.NewStyle().Foreground(T.Warning)
		case "low":
			confStyle = lipgloss.NewStyle().Foreground(T.Muted)
		}

		// Format primitive as human-readable
		name := strings.ReplaceAll(t.Primitive, "_", " ")
		nameStyle := lipgloss.NewStyle().Foreground(T.Text).Bold(true)

		b.WriteString(fmt.Sprintf("  %s  %s\n",
			nameStyle.Render(name),
			confStyle.Render("["+confLabel+"]")))

		if t.Evidence != "" {
			b.WriteString(fmt.Sprintf("    %s\n", MutedStyle.Render(t.Evidence)))
		}
	}

	return PanelStyle.Render(b.String())
}

// RenderRecommendations renders a numbered list of recommendations.
func RenderRecommendations(recs []string) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Recommendations"))
	b.WriteString("\n")

	checkStyle := lipgloss.NewStyle().Foreground(T.Primary)

	for i, rec := range recs {
		num := MutedStyle.Render(fmt.Sprintf("%d.", i+1))
		b.WriteString(fmt.Sprintf("  %s %s %s\n", checkStyle.Render("□"), num, rec))
	}

	return PanelStyle.Render(b.String())
}

// RenderDataGaps renders data gap warnings.
func RenderDataGaps(gaps []string) string {
	if len(gaps) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(WarningStyle.Render("Data Gaps"))
	b.WriteString("\n")

	warnIcon := WarningStyle.Render("!")

	for _, g := range gaps {
		b.WriteString(fmt.Sprintf("  %s %s\n", warnIcon, g))
	}

	warnBorder := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(T.Warning).
		Padding(0, 1)

	return warnBorder.Render(b.String())
}

// RenderSynthesisSummary renders the full synthesis narrative.
func RenderSynthesisSummary(summary string) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Synthesis"))
	b.WriteString("\n")

	// Word-wrap to ~70 chars
	wrapped := wordWrap(summary, 70)
	for _, line := range wrapped {
		b.WriteString("  " + line + "\n")
	}

	return PanelStyle.Render(b.String())
}

// RenderScorePanel renders the aggregate score with a large badge.
func RenderScorePanel(score float64, steps []PipelineStep) string {
	var b strings.Builder

	// Large score display
	scoreColor := ScoreColor(score)
	largeScore := lipgloss.NewStyle().
		Bold(true).
		Foreground(scoreColor).
		Render(fmt.Sprintf("%.1f / 100", score))

	b.WriteString(fmt.Sprintf("  Aggregate Score: %s\n\n", largeScore))

	// Per-service breakdown
	if len(steps) > 0 {
		b.WriteString(SubheaderStyle.Render("  Service Breakdown") + "\n")
		for _, s := range steps {
			icon := ServiceIcon(s.Status)
			scoreStr := MutedStyle.Render("n/a")
			if s.Score != nil {
				sc := ScoreColor(*s.Score * 10)
				scoreStr = lipgloss.NewStyle().Foreground(sc).Render(fmt.Sprintf("%.1f", *s.Score))
			}
			findings := MutedStyle.Render(fmt.Sprintf("%d findings", s.Findings))
			b.WriteString(fmt.Sprintf("  %s %-14s %6s  %s\n",
				icon, s.Service, scoreStr, findings))
		}
	}

	return PanelStyle.Render(b.String())
}

// RenderCrawlDetails renders per-source crawl breakdown.
func RenderCrawlDetails(sources []CrawlSourceDetail, totalLeads int) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Crawl Results"))
	b.WriteString("\n")

	for _, src := range sources {
		icon := SuccessStyle.Render("✓")
		detail := fmt.Sprintf("%d leads", src.LeadsFound)
		if src.Error != "" {
			icon = ErrorStyle.Render("✗")
			detail = ErrorStyle.Render(src.Error)
		}
		duration := MutedStyle.Render(fmt.Sprintf("%dms", src.DurationMs))
		b.WriteString(fmt.Sprintf("  %s %-18s %s  %s\n",
			icon, src.Source, detail, duration))
	}

	b.WriteString(fmt.Sprintf("\n  Total: %s\n",
		lipgloss.NewStyle().Foreground(T.Primary).Bold(true).
			Render(fmt.Sprintf("%d leads", totalLeads))))

	return PanelStyle.Render(b.String())
}

// RenderCredentialStatus renders a list of credential providers.
func RenderCredentialStatus(creds []CredentialStatus) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("API Credentials"))
	b.WriteString("\n")

	for _, c := range creds {
		icon := ErrorStyle.Render("○")
		status := MutedStyle.Render("not configured")
		if c.Configured {
			icon = SuccessStyle.Render("●")
			status = SuccessStyle.Render("configured")
			if c.UpdatedAt != "" {
				status += MutedStyle.Render(" · " + c.UpdatedAt)
			}
		}
		b.WriteString(fmt.Sprintf("  %s %-20s %s\n", icon, c.Provider, status))
	}

	return PanelStyle.Render(b.String())
}

// RenderOutreachPreview renders a styled email preview.
func RenderOutreachPreview(preview OutreachPreview) string {
	var b strings.Builder
	b.WriteString(PanelTitleStyle.Render("Outreach Preview"))
	b.WriteString("\n")

	headerStyle := lipgloss.NewStyle().Foreground(T.Muted)
	valueStyle := lipgloss.NewStyle().Foreground(T.Text)

	b.WriteString(fmt.Sprintf("  %s %s\n", headerStyle.Render("To:     "), valueStyle.Render(preview.To)))
	b.WriteString(fmt.Sprintf("  %s %s\n", headerStyle.Render("Subject:"), valueStyle.Bold(true).Render(preview.Subject)))
	b.WriteString(MutedStyle.Render("  "+strings.Repeat("─", 50)) + "\n")

	// Word-wrap body
	wrapped := wordWrap(preview.Body, 60)
	for _, line := range wrapped {
		b.WriteString("  " + line + "\n")
	}

	return PanelStyle.Render(b.String())
}

// wordWrap breaks text into lines of maxWidth characters at word boundaries.
func wordWrap(text string, maxWidth int) []string {
	if maxWidth <= 0 {
		maxWidth = 70
	}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		current := words[0]
		for _, w := range words[1:] {
			if len(current)+1+len(w) > maxWidth {
				lines = append(lines, current)
				current = w
			} else {
				current += " " + w
			}
		}
		lines = append(lines, current)
	}
	return lines
}
