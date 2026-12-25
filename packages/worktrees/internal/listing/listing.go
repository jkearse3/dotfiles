// Package listing lays out worktrees with their state, for the list command and for
// picking one.
package listing

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Row is a worktree with its state.
type Row struct {
	Worktree worktree.Worktree
	Status   worktree.Status
	// Err is why Status is not known, or nil.
	Err  error
	Open []surface.Open
}

// Rows returns a row for each of worktrees, with the surfaces it has in open by its
// label.
func Rows(worktrees []worktree.Worktree, open map[string][]surface.Open) []Row {
	rows := make([]Row, len(worktrees))
	for i, w := range worktrees {
		status, err := worktree.ReadStatus(w)
		rows[i] = Row{
			Worktree: w,
			Status:   status,
			Err:      err,
			Open:     open[w.Label()],
		}
	}

	return rows
}

// State returns "free" when the worktree holds no task, "busy" when it does, and
// "error" when that is not known.
func (r Row) State() string {
	switch {
	case r.Err != nil:
		return "error"
	case r.Status.IsFree:
		return "free"
	default:
		return "busy"
	}
}

// Table returns the rows as lines with aligned columns, and the line to put above.
func Table(rows []Row) (header string, lines []string) {
	cells := [][]string{{"WORKTREE", "STATE", "OPEN", "TASK"}}
	for _, r := range rows {
		task := r.Status.Task
		if r.Err != nil {
			task = strings.Join(strings.Fields(r.Err.Error()), " ") // Those of jj have several lines.
		}

		cells = append(cells, []string{r.Worktree.Label(), r.State(), openIn(r.Open), task})
	}

	widths := make([]int, len(cells[0])-1) // The last column needs none.
	for _, row := range cells {
		for i := range widths {
			widths[i] = max(widths[i], utf8.RuneCountInString(row[i]))
		}
	}

	for _, row := range cells {
		var line strings.Builder
		for i, width := range widths {
			fmt.Fprintf(&line, "%-*s  ", width, row[i])
		}
		line.WriteString(row[len(widths)])
		lines = append(lines, strings.TrimSpace(line.String()))
	}

	return lines[0], lines[1:]
}

// openIn names the apps of open, each with how many surfaces it has if these are
// several.
func openIn(open []surface.Open) string {
	var apps []string
	for _, c := range surface.CountByApp(open) {
		name := c.App.Name
		if c.Count > 1 {
			name = fmt.Sprintf("%s (%d)", name, c.Count)
		}
		apps = append(apps, name)
	}
	if len(apps) == 0 {
		return "-"
	}

	return strings.Join(apps, ", ")
}
