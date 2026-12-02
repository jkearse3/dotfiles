// Package listing finds the registered repositories' worktrees and lays them
// out as list shows them.
package listing

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"worktrees/internal/messages"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// RegisteredInventory returns the worktrees of the REGISTERED repositories,
// warning on stderr about each repository that cannot be read.
func RegisteredInventory(registered []worktree.Repository) worktree.Inventory {
	inventory := worktree.DiscoverWorktrees(registered)
	for _, unreadable := range inventory.Unreadable {
		fmt.Fprintln(os.Stderr, UnreadableWarning(unreadable))
	}
	return inventory
}

// UnreadableWarning says that UNREADABLE's repository is skipped, why, and
// the command that unregisters it.
func UnreadableWarning(unreadable worktree.UnreadableRepository) string {
	repository := unreadable.Repository
	return fmt.Sprintf(
		"%s: warning: skipping registered repository %s: %s; unregister it with: worktrees repo remove %s",
		messages.Program, worktree.DisplayPath(repository.Checkout), unreadable.Reason, messages.ShellQuote(repository.Name),
	)
}

// NoteIfUnregistered says on stderr when CWD is in a repository that is not
// registered, whose worktrees are then missing from a listing.
func NoteIfUnregistered(cwd string, registered []worktree.Repository) {
	checkout, err := worktree.MainCheckout(cwd)
	if err != nil {
		return
	}
	if _, ok := worktree.RegisteredRepositoryAt(checkout, registered); !ok {
		fmt.Fprintf(os.Stderr, "%s: %s\n", messages.Program, worktree.UnregisteredRepositoryError(checkout))
	}
}

// References returns every WORKTREE argument open, rename, reset, close, and
// remove accept, for shell completion and list --names. Inside a REGISTERED
// repository, the bare NAMEs of its worktrees come first; every registered
// repository's worktree's REPO/NAME follows. Each repository costs one jj
// call, and the current directory one more; no worktree's state is read and
// no app is asked, so this stays fast enough to run on every completion
// request.
func References(cwd string, registered []worktree.Repository) []string {
	worktrees := RegisteredInventory(registered).Worktrees
	prefix := ""
	if checkout, err := worktree.MainCheckout(cwd); err == nil {
		if repository, ok := worktree.RegisteredRepositoryAt(checkout, registered); ok {
			prefix = repository.Name + "/"
		}
	}

	var references []string
	if prefix != "" {
		for _, worktree := range worktrees {
			name, found := strings.CutPrefix(worktree.Label, prefix)
			if found && !strings.Contains(name, "/") {
				references = append(references, name)
			}
		}
	}
	for _, worktree := range worktrees {
		references = append(references, worktree.Label)
	}
	return references
}

// RowState is what list reports about a worktree's work.
//
//sumtype:decl
type RowState interface{ isRowState() }

// Free is a worktree holding no task: at most an empty, undescribed working
// copy on trunk(). Its task can still be a bookmark on that working copy.
type Free struct{ Task string }

// Busy is a worktree holding work beyond trunk(), with what it works on.
type Busy struct{ Task string }

// Unreadable is a worktree jj could not read, and why.
type Unreadable struct{ Reason string }

func (Free) isRowState()       {}
func (Busy) isRowState()       {}
func (Unreadable) isRowState() {}

// StateName returns the state's key in list's table and JSON.
func StateName(state RowState) string {
	switch state.(type) {
	case Free:
		return "free"
	case Busy:
		return "busy"
	case Unreadable:
		return "error"
	}
	panic(fmt.Sprintf("unknown row state %T", state))
}

// Row is one worktree as list shows it.
type Row struct {
	Worktree worktree.Worktree
	State    RowState
	Surfaces []surface.Open
}

// CollectRows returns each of WORKTREES' rows, in order. An app that fails
// leaves its surfaces out, with a warning, rather than failing the listing.
func CollectRows(drivers []surface.Driver, worktrees []worktree.Worktree) []Row {
	surfaces := surface.ByLabel(drivers, worktrees)
	rows := make([]Row, 0, len(worktrees))
	for _, listed := range worktrees {
		rows = append(rows, Row{
			Worktree: listed,
			State:    readState(listed),
			Surfaces: surfaces[listed.Label],
		})
	}
	return rows
}

func readState(listed worktree.Worktree) RowState {
	status, err := worktree.ReadStatus(listed)
	if err != nil {
		return Unreadable{Reason: err.Error()}
	}
	if status.IsFree() {
		return Free{Task: status.Task()}
	}
	return Busy{Task: status.Task()}
}

// Table formats ROWS as aligned lines under a header line.
func Table(rows []Row) []string {
	cells := [][4]string{{"WORKTREE", "STATE", "OPEN", "TASK"}}
	for _, row := range rows {
		var apps []string
		for _, count := range surface.PerApp(row.Surfaces) {
			if count.Count == 1 {
				apps = append(apps, count.Driver.AppName())
			} else {
				apps = append(apps, fmt.Sprintf("%s (%d)", count.Driver.AppName(), count.Count))
			}
		}
		open := "-"
		if len(apps) > 0 {
			open = strings.Join(apps, ", ")
		}
		cells = append(cells, [4]string{row.Worktree.Label, StateName(row.State), open, taskColumn(row.State)})
	}

	var widths [3]int
	for _, cell := range cells {
		for column := range 3 {
			widths[column] = max(widths[column], utf8.RuneCountInString(cell[column]))
		}
	}
	lines := make([]string, 0, len(cells))
	for _, cell := range cells {
		var line strings.Builder
		for column := range 3 {
			line.WriteString(cell[column])
			line.WriteString(strings.Repeat(" ", widths[column]-utf8.RuneCountInString(cell[column])))
			line.WriteString("  ")
		}
		line.WriteString(cell[3])
		lines = append(lines, strings.TrimRight(line.String(), " \t\n\r\v\f"))
	}
	return lines
}

// taskColumn returns what the TASK column shows: the task, or why jj could
// not read the worktree.
func taskColumn(state RowState) string {
	switch typed := state.(type) {
	case Free:
		return typed.Task
	case Busy:
		return typed.Task
	case Unreadable:
		return typed.Reason
	}
	panic(fmt.Sprintf("unknown row state %T", state))
}
