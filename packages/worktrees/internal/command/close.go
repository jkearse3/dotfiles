package command

import (
	"slices"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newClose(env Env) *cobra.Command {
	r := newRun(env, "close")

	cmd := &cobra.Command{
		Use:               "close [WORKTREE]",
		Short:             "close every Rex session a worktree is open in; its work stays",
		Long:              "Close every Rex session a worktree is open in. Its work stays.\n\n" + currentHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeWorktree,
	}
	apps := r.addAppFlag(cmd, "close only the sessions of `APP`; repeat for several (default: every app)")
	r.addPreviewFlags(cmd, "say what close would close, and do nothing")

	cmd.RunE = r.start(func(args []string) error {
		w, ok, err := r.previewableTarget(args)
		if !ok || err != nil {
			return err
		}

		if len(*apps) == 0 {
			*apps = r.Apps
		}

		return r.close(w, *apps)
	})

	return cmd
}

// close closes the surfaces of w in apps.
func (r *run) close(w worktree.Worktree, apps []*surface.App) error {
	open, err := surface.OpenIn(w, apps)
	if err != nil {
		return err
	}

	if r.IsUnattended() {
		checkout, err := r.checkoutID(w)
		if err != nil {
			return err
		}

		all := appFlag{all: apps}
		r.Result.Apps = slices.Sorted(slices.Values(all.ids()))
		r.Result.SessionsToClose = sessionIDs(open)
		if err := r.CheckPlan(checkout, open); err != nil {
			return err
		}
	}

	if len(open) == 0 {
		r.note("%s is not open in %s; nothing to close", w.Label(), english.List(namesOf(apps), "or"))
		return nil
	}

	if err := r.describe(open); err != nil {
		return err
	}
	if r.Result.DryRun {
		r.say("Dry run; nothing changed.")
		return nil
	}

	return r.closeAll(w, open)
}

// sessionIDs returns the IDs of the surfaces in an order that does not depend on the
// app.
func sessionIDs(open []surface.Open) []string {
	ids := idsOf(open)
	slices.Sort(ids)

	return ids
}

func idsOf(open []surface.Open) []string {
	ids := make([]string, len(open))
	for i, o := range open {
		ids[i] = o.ID
	}

	return ids
}

// describe says what closing the surfaces closes. A script has the plan instead.
func (r *run) describe(open []surface.Open) error {
	if r.JSON {
		return nil
	}

	for _, o := range open {
		description, err := o.App.Describe(o.Surface)
		if err != nil {
			return err
		}

		r.say("Close %s", description)
	}

	return r.printErr
}

// closeAll closes the surfaces of w. The one that holds this program comes last, since
// closing it ends the program, and before that the app shows the main checkout.
func (r *run) closeAll(w worktree.Worktree, open []surface.Open) error {
	var caller *surface.Open
	for i, o := range open {
		holdsCaller, err := o.App.HoldsCaller(o.Surface)
		if err != nil {
			return err
		}
		if holdsCaller {
			caller = &open[i]
			break
		}
	}

	for i, o := range open {
		if &open[i] == caller {
			continue
		}
		if err := r.closeOne(o); err != nil {
			return err
		}
	}
	if caller == nil {
		return nil
	}

	checkout, err := jj.MainCheckout(w.Path)
	if err == nil {
		err = caller.App.ReturnToCheckout(caller.Surface, checkout)
	}
	if err != nil {
		r.note("Could not show the main checkout: %v", err)
	}

	return r.closeOne(*caller)
}

func (r *run) closeOne(o surface.Open) error {
	if err := o.App.Close(o.Surface); err != nil {
		return err
	}

	r.Result.Effects.Closed = append(r.Result.Effects.Closed, o.ID)

	return nil
}
