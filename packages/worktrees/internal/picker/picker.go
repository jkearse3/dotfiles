// Package picker picks a worktree in fzf when a command is given none.
package picker

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"worktrees/internal/command"
	"worktrees/internal/listing"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// UnavailableError is fzf, which picks a worktree when none is given, not
// starting.
type UnavailableError struct {
	cause error
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("no WORKTREE given, and fzf could not run to pick one: %s", e.cause)
}

// fzf's exit statuses when the user closes it without choosing: no line
// matched the query, or the user pressed Esc or ctrl-c.
const (
	fzfNoMatch     = 1
	fzfInterrupted = 130
)

// Pick asks in fzf which worktree COMMAND, such as open, should act on, and
// reports false when the user picks none. Every worktree in INVENTORY is
// offered, including ones COMMAND would refuse, so picking one shows why
// rather than leaving it missing from the list. The worktree CWD is in, if
// any, is listed first, where fzf's cursor starts, so Enter picks it; the
// rest follow by label. When CWD is in a repository not in REGISTERED, stderr
// says so.
//
// fzf is $WORKTREES_FZF_PATH, else fzf on PATH. It fails with an
// *UnavailableError when fzf cannot start, and otherwise when there are no
// worktrees or fzf fails.
func Pick(
	drivers []surface.Driver,
	cwd string,
	inventory worktree.Inventory,
	registered []worktree.Repository,
	commandName string,
) (worktree.Worktree, bool, error) {
	listing.NoteIfUnregistered(cwd, registered)
	rows := listing.CollectRows(drivers, inventory.Worktrees)
	if len(rows) == 0 {
		return worktree.Worktree{}, false, errors.New("no worktrees; create one with: worktrees new NAME")
	}
	isHere := func(row listing.Row) bool {
		return worktree.IsInside(cwd, worktree.RealPath(row.Worktree.Path))
	}
	slices.SortStableFunc(rows, func(a, b listing.Row) int {
		switch {
		case isHere(a) == isHere(b):
			return 0
		case isHere(a):
			return -1
		default:
			return 1
		}
	})

	// Each line carries its label, hidden by --with-nth, ahead of the table
	// line shown.
	table := listing.Table(rows)
	var choices strings.Builder
	for index, row := range rows {
		fmt.Fprintf(&choices, "%s\t%s\n", row.Worktree.Label, table[index+1])
	}
	fzf := os.Getenv("WORKTREES_FZF_PATH")
	if fzf == "" {
		fzf = "fzf"
	}
	result, err := command.Run(command.Spec{
		Name: fzf,
		Args: []string{
			"--delimiter=\t",
			"--with-nth=2..",
			"--header=" + table[0],
			"--prompt=" + strings.ToUpper(commandName[:1]) + commandName[1:] + " worktree> ",
		},
		Stdin:      strings.NewReader(choices.String()),
		PassStderr: true,
	})
	if err != nil {
		return worktree.Worktree{}, false, &UnavailableError{cause: err}
	}
	if result.ExitCode == fzfNoMatch || result.ExitCode == fzfInterrupted {
		return worktree.Worktree{}, false, nil
	}
	if result.ExitCode != 0 {
		return worktree.Worktree{}, false, fmt.Errorf("fzf exited with %d", result.ExitCode)
	}

	label, _, _ := strings.Cut(result.Stdout, "\t")
	for _, row := range rows {
		if row.Worktree.Label == label {
			return row.Worktree, true, nil
		}
	}
	return worktree.Worktree{}, false, fmt.Errorf("fzf picked %q, which is no worktree", label)
}
