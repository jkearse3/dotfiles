package command

import (
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	fzf "github.com/jkearse3/dotfiles/packages/go-fzf"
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
	picked, err := fzf.Pick(r.cmd.ErrOrStderr(), choices.String(), "--delimiter=\t", "--with-nth=2..", "--header="+header,
		"--prompt="+strings.ToUpper(command[:1])+command[1:]+" worktree> ")
	if _, hasRun := errors.AsType[*exec.ExitError](err); err != nil && !hasRun {
		r.cmd.PrintErrln(r.cmd.UsageString())
		return w, false, cli.WithStatus(2, fmt.Errorf("no WORKTREE given, and %w; give a WORKTREE instead", err))
	}
	if picked == "" || err != nil {
		return w, false, err
	}

	label, _, _ := strings.Cut(picked, "\t")
	i := slices.IndexFunc(worktrees, func(w worktree.Worktree) bool { return w.Label() == label })
	if i < 0 {
		return w, false, fmt.Errorf("fzf returned %q, which is no worktree", picked)
	}

	return worktrees[i], true, nil
}
