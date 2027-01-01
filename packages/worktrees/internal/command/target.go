package command

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// The help on the argument that target reads.
const (
	pickHelp    = "WORKTREE is NAME in the current repository, or REPO/NAME as worktrees list shows it.\nWithout it, pick one with fzf."
	currentHelp = "WORKTREE is NAME in the current repository, or REPO/NAME as worktrees list shows it.\nWithout it, take the current worktree, or outside of one pick one with fzf."
)

// addJSONFlag adds the option that has a script run the command.
func (r *run) addJSONFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&r.JSON, "json", false, "require explicit names, and print one JSON result without prompting")
}

// addPreviewFlags adds the options of a command that ends or deletes something.
func (r *run) addPreviewFlags(cmd *cobra.Command, dryRunHelp string) {
	r.addJSONFlag(cmd)
	cmd.Flags().BoolVar(&r.Result.DryRun, "dry-run", false, dryRunHelp)
	cmd.Flags().Var(&tokenFlag{&r.Token}, "confirm",
		"apply the preview of --dry-run --json that had this `TOKEN` if its targets still match (required to execute with --json)")
}

// tokenFlag is the value of an option that can be missing.
type tokenFlag struct{ token **string }

func (f *tokenFlag) Set(value string) error { *f.token = &value; return nil }
func (f *tokenFlag) String() string         { return "" }
func (f *tokenFlag) Type() string           { return "string" }

// target returns the worktree that args has, which is one or none. Without one it is the
// current worktree, unless the command is open or path, or else the one that the user picks. ok
// is false when they pick none.
func (r *run) target(args []string) (w worktree.Worktree, ok bool, err error) {
	if err := r.checkRequest(args); err != nil {
		return w, false, err
	}

	worktrees := r.listWorktrees()
	switch {
	case len(args) > 0:
		w, err = worktree.Find(args[0], r.dir, worktrees, r.repositories)
		ok = err == nil
	case r.Result.Command != "open" && r.Result.Command != "path":
		if w, ok = currentWorktree(r.dir, worktrees); ok {
			break
		}
		fallthrough
	default:
		w, ok, err = r.pick(worktrees)
	}
	if errors.Is(err, worktree.ErrNotFound) && r.Token != nil {
		err = operation.Errorf(operation.StaleConfirmation, "confirmed worktree is no longer available")
	}
	if !ok || err != nil {
		return w, false, err
	}

	r.SetTarget(w)

	return w, true, nil
}

// checkRequest fails when a script does not name the worktree, or wants both a preview
// and the operation.
func (r *run) checkRequest(args []string) error {
	if r.IsUnattended() && len(args) == 0 {
		return operation.Errorf(operation.TargetRequired, "give an explicit worktree name")
	}
	if r.Result.DryRun && r.Token != nil {
		return operation.Errorf(operation.InvalidRequest, "choose --dry-run or --confirm")
	}

	return nil
}

// previewableTarget is target for the commands with addPreviewFlags. It fails for a
// script that has not seen the preview.
func (r *run) previewableTarget(args []string) (worktree.Worktree, bool, error) {
	w, ok, err := r.target(args)
	if ok && r.JSON && !r.Result.DryRun && r.Token == nil {
		return w, false, operation.Errorf(operation.ConfirmationRequired,
			"preview with --dry-run --json first, then supply --confirm TOKEN")
	}

	return w, ok, err
}

// listWorktrees returns the worktrees of the registered repositories, with a warning for
// each repository that it cannot read.
func (r *run) listWorktrees() []worktree.Worktree {
	worktrees, unreadable := worktree.ListAll(r.repositories)
	r.warnOf(unreadable)

	return worktrees
}

func (r *run) warnOf(unreadable []worktree.Unreadable) {
	for _, u := range unreadable {
		r.warn("%v", skipped(u))
	}
}

func skipped(u worktree.Unreadable) error {
	return fmt.Errorf("skipping registered repository %s: %w; unregister it with: %s",
		worktree.DisplayPath(u.Repository.Checkout), u.Err, shell.Command("worktrees", "repo", "remove", u.Repository.Name))
}

// currentWorktree returns the one of worktrees that the folder dir is in. In a
// repository that is nested in a worktree, dir is in none.
func currentWorktree(dir string, worktrees []worktree.Worktree) (worktree.Worktree, bool) {
	for ; ; dir = filepath.Dir(dir) {
		if exists(filepath.Join(dir, ".jj")) || exists(filepath.Join(dir, ".git")) {
			i := slices.IndexFunc(worktrees, func(w worktree.Worktree) bool { return realpath.Resolve(w.Path) == dir })
			if i < 0 {
				return worktree.Worktree{}, false
			}

			return worktrees[i], true
		}
		if dir == filepath.Dir(dir) {
			return worktree.Worktree{}, false
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// openByLabel is surface.OpenByLabel for all apps, with a warning for each failure.
func (r *run) openByLabel(worktrees []worktree.Worktree) (map[string][]surface.Open, []surface.AppError) {
	open, failures := surface.OpenByLabel(worktrees, r.Apps)
	for _, failure := range failures {
		r.warn("%v", failure)
	}

	return open, failures
}

// noteIfUnregistered says when the current repository is not registered, as its
// worktrees are not listed then.
func (r *run) noteIfUnregistered() {
	_, err := worktree.CurrentRepository(r.dir, r.repositories)
	if unregistered, ok := errors.AsType[*worktree.UnregisteredError](err); ok {
		r.note("worktrees: %v", unregistered)
	}
}

// checkoutID returns worktree.CheckoutID of w, and fails when its label no longer leads
// to it.
func (r *run) checkoutID(w worktree.Worktree) (string, error) {
	repositories, err := r.registry.Repositories()
	if err != nil {
		return "", err
	}

	changed := operation.Errorf(operation.StaleConfirmation, "%s changed; retry the command", w.Label())
	i := slices.IndexFunc(repositories, func(repository worktree.Repository) bool { return repository.Name == w.Repository })
	if i < 0 {
		return "", changed
	}

	worktrees, err := worktree.List(repositories[i])
	if err != nil {
		return "", err
	}
	if !slices.Contains(worktrees, w) {
		return "", changed
	}

	return worktree.CheckoutID(w)
}
