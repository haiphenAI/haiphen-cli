package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// TableColumn defines a column in the interactive table.
type TableColumn struct {
	Title    string
	Width    int
	SortKey  string // empty = not sortable
	Render   func(row RowData) string
	RawValue func(row RowData) string // for sorting/filtering; falls back to Render
}

// RowData is a row of cell values keyed by column sort key or index.
type RowData map[string]string

// InteractiveTable is a bubbletea model for browsing tabular data.
type InteractiveTable struct {
	columns    []TableColumn
	rows       []RowData
	filtered   []int // indices into rows after filtering
	cursor     int
	page       int
	pageSize   int
	sortCol    int
	sortAsc    bool
	filterMode bool
	filterText string
	selected   int // -1 = none
	quitting   bool
	err        error
	title      string
}

// NewInteractiveTable creates a new table model.
func NewInteractiveTable(title string, columns []TableColumn, rows []RowData, pageSize int) *InteractiveTable {
	if pageSize <= 0 {
		pageSize = 15
	}
	t := &InteractiveTable{
		columns:  columns,
		rows:     rows,
		pageSize: pageSize,
		sortCol:  -1,
		selected: -1,
		title:    title,
	}
	t.applyFilter()
	return t
}

func (t *InteractiveTable) Init() tea.Cmd { return nil }

func (t *InteractiveTable) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if t.filterMode {
			return t.handleFilterKey(msg)
		}
		return t.handleNormalKey(msg)
	}
	return t, nil
}

func (t *InteractiveTable) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEscape:
		t.filterMode = false
		t.filterText = ""
		t.applyFilter()
		return t, nil
	case tea.KeyEnter:
		t.filterMode = false
		return t, nil
	case tea.KeyBackspace:
		if len(t.filterText) > 0 {
			t.filterText = t.filterText[:len(t.filterText)-1]
			t.applyFilter()
		}
		return t, nil
	default:
		if len(msg.Runes) > 0 {
			t.filterText += string(msg.Runes)
			t.applyFilter()
		}
		return t, nil
	}
}

func (t *InteractiveTable) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		t.quitting = true
		return t, tea.Quit

	case "enter":
		if len(t.filtered) > 0 {
			absIdx := t.page*t.pageSize + t.cursor
			if absIdx < len(t.filtered) {
				t.selected = t.filtered[absIdx]
			}
		}
		return t, tea.Quit

	case "j", "down":
		maxOnPage := t.itemsOnPage()
		if maxOnPage > 0 && t.cursor < maxOnPage-1 {
			t.cursor++
		}

	case "k", "up":
		if t.cursor > 0 {
			t.cursor--
		}

	case "l", "right":
		totalPages := t.totalPages()
		if t.page < totalPages-1 {
			t.page++
			t.cursor = 0
		}

	case "h", "left":
		if t.page > 0 {
			t.page--
			t.cursor = 0
		}

	case "tab":
		// Cycle sort column
		t.sortCol++
		if t.sortCol >= len(t.columns) {
			t.sortCol = -1
		}
		// Skip non-sortable columns
		for t.sortCol >= 0 && t.sortCol < len(t.columns) && t.columns[t.sortCol].SortKey == "" {
			t.sortCol++
			if t.sortCol >= len(t.columns) {
				t.sortCol = -1
				break
			}
		}
		t.sortAsc = true
		t.applySort()

	case "s":
		t.sortAsc = !t.sortAsc
		t.applySort()

	case "/":
		t.filterMode = true
		t.filterText = ""
	}

	return t, nil
}

func (t *InteractiveTable) applyFilter() {
	t.filtered = t.filtered[:0]
	query := strings.ToLower(t.filterText)
	for i, row := range t.rows {
		if query == "" {
			t.filtered = append(t.filtered, i)
			continue
		}
		for _, col := range t.columns {
			val := t.cellValue(row, col)
			if strings.Contains(strings.ToLower(val), query) {
				t.filtered = append(t.filtered, i)
				break
			}
		}
	}
	t.page = 0
	t.cursor = 0
	t.applySort()
}

func (t *InteractiveTable) applySort() {
	if t.sortCol < 0 || t.sortCol >= len(t.columns) {
		return
	}
	col := t.columns[t.sortCol]
	asc := t.sortAsc
	sort.SliceStable(t.filtered, func(i, j int) bool {
		a := t.cellValue(t.rows[t.filtered[i]], col)
		b := t.cellValue(t.rows[t.filtered[j]], col)
		if asc {
			return a < b
		}
		return a > b
	})
}

func (t *InteractiveTable) cellValue(row RowData, col TableColumn) string {
	if col.RawValue != nil {
		return col.RawValue(row)
	}
	if col.Render != nil {
		return col.Render(row)
	}
	key := col.SortKey
	if key == "" {
		key = col.Title
	}
	return row[key]
}

func (t *InteractiveTable) cellDisplay(row RowData, col TableColumn) string {
	if col.Render != nil {
		return col.Render(row)
	}
	key := col.SortKey
	if key == "" {
		key = col.Title
	}
	return row[key]
}

func (t *InteractiveTable) totalPages() int {
	if len(t.filtered) == 0 {
		return 1
	}
	return (len(t.filtered) + t.pageSize - 1) / t.pageSize
}

func (t *InteractiveTable) itemsOnPage() int {
	start := t.page * t.pageSize
	end := start + t.pageSize
	if end > len(t.filtered) {
		end = len(t.filtered)
	}
	return end - start
}

func (t *InteractiveTable) View() string {
	var b strings.Builder

	// Title
	if t.title != "" {
		b.WriteString(HeaderStyle.Render(t.title))
		b.WriteString("\n")
	}

	// Filter bar
	if t.filterMode {
		b.WriteString(lipgloss.NewStyle().Foreground(T.Primary).Render("  / " + t.filterText + "█"))
		b.WriteString("\n")
	} else if t.filterText != "" {
		b.WriteString(MutedStyle.Render(fmt.Sprintf("  filter: %q", t.filterText)))
		b.WriteString("\n")
	}

	// Column headers
	headerLine := "  "
	for i, col := range t.columns {
		title := col.Title
		if i == t.sortCol {
			arrow := "▲"
			if !t.sortAsc {
				arrow = "▼"
			}
			title = title + " " + arrow
		}
		headerLine += TableHeaderStyle.Width(col.Width).Render(title)
	}
	b.WriteString(headerLine + "\n")
	b.WriteString(MutedStyle.Render("  " + strings.Repeat("─", sumWidths(t.columns))) + "\n")

	// Rows
	start := t.page * t.pageSize
	end := start + t.pageSize
	if end > len(t.filtered) {
		end = len(t.filtered)
	}

	if len(t.filtered) == 0 {
		b.WriteString(MutedStyle.Render("  No results.") + "\n")
	}

	for vi, idx := range t.filtered[start:end] {
		row := t.rows[idx]
		rowLine := "  "
		isCursor := vi == t.cursor

		prefix := "  "
		if isCursor {
			prefix = lipgloss.NewStyle().Foreground(T.Primary).Bold(true).Render("> ")
		}
		rowLine = prefix

		for _, col := range t.columns {
			cell := t.cellDisplay(row, col)
			style := NormalRowStyle.Width(col.Width)
			if isCursor {
				style = SelectedRowStyle.Width(col.Width)
			} else if vi%2 == 1 {
				style = AltRowStyle.Width(col.Width)
			}
			rowLine += style.Render(cell)
		}
		b.WriteString(rowLine + "\n")
	}

	// Footer
	b.WriteString("\n")
	pagination := MutedStyle.Render(
		fmt.Sprintf("  Page %d/%d · %d items", t.page+1, t.totalPages(), len(t.filtered)))
	b.WriteString(pagination + "\n")

	help := "  ↑↓/jk navigate · ←→/hl page · tab sort · s asc/desc · / filter · enter select · q quit"
	b.WriteString(HelpStyle.Render(help) + "\n")

	return b.String()
}

// Result returns the selected row index (into the original rows slice).
func (t *InteractiveTable) Result() int { return t.selected }

// Quit returns true if the user quit without selecting.
func (t *InteractiveTable) Quit() bool { return t.quitting }

// Err returns any error.
func (t *InteractiveTable) Err() error { return t.err }

func sumWidths(cols []TableColumn) int {
	total := 0
	for _, c := range cols {
		total += c.Width
	}
	return total
}
