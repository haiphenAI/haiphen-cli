package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// PipelineStep represents one service in the investigation pipeline.
type PipelineStep struct {
	Service    string
	Score      *float64
	Findings   int
	DurationMs int
	Status     string
}

// PipelineResult is the output of the progress tracker.
type PipelineResult struct {
	Steps          []PipelineStep
	AggregateScore float64
	Elapsed        time.Duration
}

// tickMsg drives the animation.
type tickMsg time.Time

// ProgressTracker is a bubbletea model that animates pipeline step reveals.
type ProgressTracker struct {
	steps     []PipelineStep
	revealed  int // how many steps revealed so far
	score     float64
	elapsed   time.Duration
	startTime time.Time
	done      bool
	quitting  bool
	err       error
}

// NewProgressTracker creates a tracker that reveals steps one by one.
func NewProgressTracker(steps []PipelineStep, aggregateScore float64) *ProgressTracker {
	return &ProgressTracker{
		steps:     steps,
		score:     aggregateScore,
		startTime: time.Now(),
	}
}

func (p *ProgressTracker) Init() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (p *ProgressTracker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "enter", "esc":
			p.quitting = true
			return p, tea.Quit
		}

	case tickMsg:
		p.elapsed = time.Since(p.startTime)
		if p.revealed < len(p.steps) {
			p.revealed++
			// Next tick delay proportional to step duration
			delay := 200 * time.Millisecond
			if p.revealed > 0 && p.revealed <= len(p.steps) {
				dur := p.steps[p.revealed-1].DurationMs
				if dur > 0 && dur < 2000 {
					delay = time.Duration(dur/4) * time.Millisecond
				}
			}
			if delay < 100*time.Millisecond {
				delay = 100 * time.Millisecond
			}
			return p, tea.Tick(delay, func(t time.Time) tea.Msg {
				return tickMsg(t)
			})
		}
		// All revealed
		p.done = true
		return p, tea.Tick(800*time.Millisecond, func(t time.Time) tea.Msg {
			return tickMsg(t)
		})
	}

	if p.done {
		return p, tea.Quit
	}
	return p, nil
}

func (p *ProgressTracker) View() string {
	var b strings.Builder

	b.WriteString(HeaderStyle.Render("Investigation Pipeline") + "\n\n")

	// Progress bar
	total := len(p.steps)
	progress := float64(p.revealed) / float64(total)
	barWidth := 30
	filled := int(progress * float64(barWidth))
	bar := lipgloss.NewStyle().Foreground(T.Primary).Render(strings.Repeat("█", filled))
	empty := MutedStyle.Render(strings.Repeat("░", barWidth-filled))
	pct := fmt.Sprintf(" %d%%", int(progress*100))
	b.WriteString(fmt.Sprintf("  %s%s%s\n\n", bar, empty, MutedStyle.Render(pct)))

	// Step list
	spinFrames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	spinIdx := int(p.elapsed.Milliseconds()/80) % len(spinFrames)

	for i, step := range p.steps {
		if i >= p.revealed {
			// Not yet revealed — show spinner for the next one only
			if i == p.revealed {
				spinner := lipgloss.NewStyle().Foreground(T.Primary).Render(spinFrames[spinIdx])
				b.WriteString(fmt.Sprintf("  %s %-14s\n", spinner, MutedStyle.Render(step.Service)))
			} else {
				b.WriteString(fmt.Sprintf("  %s %-14s\n", MutedStyle.Render("·"), MutedStyle.Render(step.Service)))
			}
			continue
		}

		// Revealed
		icon := ServiceIcon(step.Status)
		scoreStr := MutedStyle.Render("n/a")
		if step.Score != nil {
			scoreStr = lipgloss.NewStyle().
				Foreground(ScoreColor(*step.Score * 10)).
				Bold(true).
				Render(fmt.Sprintf("%.1f", *step.Score))
		}
		findings := MutedStyle.Render(fmt.Sprintf("%d findings", step.Findings))
		duration := MutedStyle.Render(fmt.Sprintf("%dms", step.DurationMs))

		b.WriteString(fmt.Sprintf("  %s %-14s %s  %s  %s\n",
			icon, step.Service, scoreStr, findings, duration))
	}

	// Summary (once all revealed)
	b.WriteString("\n")
	if p.done {
		totalFindings := 0
		successCount := 0
		for _, s := range p.steps {
			totalFindings += s.Findings
			if s.Status == "success" || s.Status == "complete" {
				successCount++
			}
		}

		scoreBadge := ScoreBadge(p.score / 10) // normalize to 0-10 scale for badge
		summary := fmt.Sprintf("  %d/%d services  %s  %d findings  %s",
			successCount, total, scoreBadge, totalFindings,
			MutedStyle.Render(fmt.Sprintf("%.1fs", p.elapsed.Seconds())))
		b.WriteString(summary + "\n")
		b.WriteString(HelpStyle.Render("  press enter to continue") + "\n")
	} else {
		b.WriteString(MutedStyle.Render(fmt.Sprintf("  %d/%d services · %.1fs",
			p.revealed, total, p.elapsed.Seconds())) + "\n")
	}

	return b.String()
}

// Result returns the pipeline result.
func (p *ProgressTracker) Result() PipelineResult {
	return PipelineResult{
		Steps:          p.steps,
		AggregateScore: p.score,
		Elapsed:        p.elapsed,
	}
}

// Quit returns true if the user quit.
func (p *ProgressTracker) Quit() bool { return p.quitting && !p.done }

// Err returns any error.
func (p *ProgressTracker) Err() error { return p.err }
