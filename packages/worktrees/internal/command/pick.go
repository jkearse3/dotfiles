package command

import (
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/listing"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// pick asks the user in fzf for one of worktrees, or returns false when they choose
// none. It offers all, as the command says itself why it refuses one.
func (r *run) pick(worktrees []worktree.Worktree) (w worktree.Worktree, ok bool, err error) {
	r.noteIfUnregistered()
	if len(worktrees) == 0 {
		return w, false, errors.New("no worktrees; create one with: worktrees new NAME")
	}

	// The current one is where the cursor starts.
	isCurrent := func(w worktree.Worktree) int {
		if worktree.Contains(realpath.Resolve(w.Path), r.dir) {
			return 0
		}

		return 1
	}
	slices.SortStableFunc(worktrees, func(a, b worktree.Worktree) int { return cmp.Compare(isCurrent(a), isCurrent(b)) })

	open, _ := r.openByLabel(worktrees)
	header, lines := listing.Table(listing.Rows(worktrees, open))
	var choices strings.Builder
	for i, line := range lines {
		fmt.Fprintf(&choices, "%s\t%s\n", worktrees[i].Label(), line)
	}

	command := r.Result.Command
	fzf := exec.Command("fzf", "--delimiter=\t", "--with-nth=2..", "--header="+header,
		"--prompt="+strings.ToUpper(command[:1])+command[1:]+" worktree> ")
	fzf.Stdin = strings.NewReader(choices.String())
	fzf.Stderr = r.cmd.ErrOrStderr()

	output, err := fzf.Output()
	if exit, isExit := errors.AsType[*exec.ExitError](err); isExit {
		// Nothing matched, or the user left with Esc or Ctrl-C.
		if exit.ExitCode() == 1 || exit.ExitCode() == 130 {
			return w, false, nil
		}
		return w, false, fmt.Errorf("fzf: %w", err)
	}
	if err != nil {
		r.cmd.PrintErrln(r.cmd.UsageString())
		return w, false, cli.WithStatus(2, fmt.Errorf(
			"no WORKTREE given, and fzf could not run to pick one: %w; give a WORKTREE instead", err))
	}

	label, _, _ := strings.Cut(string(output), "\t")
	i := slices.IndexFunc(worktrees, func(w worktree.Worktree) bool { return w.Label() == label })
	if i < 0 {
		return w, false, fmt.Errorf("fzf returned %q, which is no worktree", output)
	}

	return worktrees[i], true, nil
}
