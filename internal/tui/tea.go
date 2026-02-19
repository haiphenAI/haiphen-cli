package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

// TeaResult is returned by RunTea with the typed result from the model.
type TeaResult[R any] struct {
	Value R
	Quit  bool // user pressed q/Esc without selecting
}

// TeaModel is the interface that bubbletea models must satisfy for RunTea.
type TeaModel[R any] interface {
	tea.Model
	Result() R
	Quit() bool
	Err() error
}

// RunTea runs a bubbletea program inline (no alt screen) and extracts the
// typed result. The program runs blocking and returns after the user
// completes the interaction.
func RunTea[R any](model TeaModel[R]) (TeaResult[R], error) {
	p := tea.NewProgram(model)
	finalModel, err := p.Run()
	if err != nil {
		var zero R
		return TeaResult[R]{Value: zero, Quit: true}, fmt.Errorf("tea program: %w", err)
	}

	final, ok := finalModel.(TeaModel[R])
	if !ok {
		var zero R
		return TeaResult[R]{Value: zero, Quit: true}, fmt.Errorf("unexpected model type")
	}

	if final.Err() != nil {
		var zero R
		return TeaResult[R]{Value: zero, Quit: true}, final.Err()
	}

	return TeaResult[R]{
		Value: final.Result(),
		Quit:  final.Quit(),
	}, nil
}
