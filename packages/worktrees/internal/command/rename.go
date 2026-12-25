package command

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newRename(env Env) *cobra.Command {
	r := newRun(env, "rename")

	cmd := &cobra.Command{
		Use:   "rename [OLD] NEW",
		Short: "rename a worktree and every Rex session it is open in",
		Long: `Rename a worktree and every Rex session it is open in. Its folder keeps its path and
its name, and its repository stays the same.

OLD is NAME in the current repository, or REPO/NAME as worktrees list shows it.
Without it, take the current worktree, or outside of one pick one with fzf.
NEW is one path component that does not start with -.`,
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: env.completeWorktree,
		RunE: r.start(func(args []string) error {
			old, name := args[:len(args)-1], args[len(args)-1]
			if err := r.checkRequest(old); err != nil {
				return err
			}
			if err := worktree.CheckName(name); err != nil {
				return err
			}

			w, ok, err := r.target(old)
			if !ok || err != nil {
				return err
			}

			return r.rename(w, name)
		}),
	}
	r.addJSONFlag(cmd)

	return cmd
}

// rename gives w and its surfaces the name. It fails before it changes anything, or
// because a surface kept its label when all else was renamed.
func (r *run) rename(w worktree.Worktree, name string) error {
	if err := r.checkNewLabel(w.Repository, name); err != nil {
		return err
	}
	if name == w.Name {
		r.say("%s already has that name; nothing to rename", w.Label())
		return nil
	}

	checkout, err := jj.MainCheckout(w.Path)
	if err != nil {
		return err
	}
	repository := worktree.Repository{
		Name:     w.Repository,
		Checkout: checkout,
	}
	if err := worktree.CheckNameIsFree(repository, name); err != nil {
		return err
	}

	renamed := w
	renamed.Name = name
	relabels, adopted, err := r.planRelabels([]worktree.Worktree{w}, []worktree.Worktree{renamed})
	if err != nil {
		return err
	}

	if err := worktree.Rename(w, name); err != nil {
		return err
	}
	r.SetTarget(renamed)
	r.Result.Effects.RenamedFrom = w.Label()

	done, failures := relabelAll(relabels)
	r.Result.Effects.Relabeled = idsOf(done)
	r.Result.FailedSessions = idsOf(failures.open())
	r.Result.Adopted = idsOf(adopted)

	summary := fmt.Sprintf("Renamed %s to %s%s", w.Label(), renamed.Label(), withSurfaces(done))
	if len(adopted) > 0 {
		verb := "belong"
		if len(adopted) == 1 {
			verb = "belongs"
		}
		summary += fmt.Sprintf("; %s already named %s now %s to it", surface.Count(adopted), renamed.Label(), verb)
	}
	r.say("%s; its folder stays %s", summary, worktree.DisplayPath(w.Path))

	return failures.err("the label " + w.Label())
}

// withSurfaces says which surfaces were renamed too.
func withSurfaces(open []surface.Open) string {
	if len(open) == 0 {
		return "; no session was renamed"
	}

	return ", with " + surface.Count(open)
}

// relabel is a surface and the label to give it.
type relabel struct {
	surface.Open
	label string
}

// planRelabels returns the surfaces of worktrees with the labels that these have in
// renamed, where they are in the same order. adopted are the surfaces that have such a
// label already.
func (r *run) planRelabels(worktrees, renamed []worktree.Worktree) (relabels []relabel, adopted []surface.Open, err error) {
	if len(worktrees) == 0 {
		return nil, nil, nil
	}

	open, failures := surface.OpenByLabel(slices.Concat(worktrees, renamed), r.Apps)
	if len(failures) > 0 {
		return nil, nil, failures[0].Err
	}

	for i, w := range worktrees {
		label := renamed[i].Label()
		for _, o := range open[w.Label()] {
			relabels = append(relabels, relabel{o, label})
		}
		adopted = append(adopted, open[label]...)
	}

	return relabels, adopted, nil
}

// relabelAll gives each surface its new label, and returns those that have it and those
// where that failed.
func relabelAll(relabels []relabel) (done []surface.Open, failures relabelFailures) {
	for _, r := range relabels {
		if err := r.App.Rename(r.Surface, r.label); err != nil {
			failures = append(failures, relabelFailure{r, err})
		} else {
			done = append(done, r.Open)
		}
	}

	return done, failures
}

type relabelFailure struct {
	relabel
	cause error
}

type relabelFailures []relabelFailure

func (f relabelFailures) open() []surface.Open {
	open := make([]surface.Open, len(f))
	for i, failure := range f {
		open[i] = failure.Open
	}

	return open
}

// err returns the error that the surfaces kept the label that they had, with the
// commands that rename them, or nil without a failure.
func (f relabelFailures) err(kept string) error {
	if len(f) == 0 {
		return nil
	}

	var message strings.Builder
	fmt.Fprintf(&message, "%s kept %s, which no worktree has now; rename %s by hand:", surface.Count(f.open()), kept, them(len(f)))
	for _, failure := range f {
		app := failure.App
		fmt.Fprintf(&message, "\n- %s %s %s: %v\n  rename it with: %s",
			app.Name, app.Noun, failure.ID, failure.cause, app.RenameCommand(failure.Surface, failure.label))
	}

	return errors.New(message.String())
}
