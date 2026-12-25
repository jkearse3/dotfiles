package command

import (
	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newReset(env Env) *cobra.Command {
	r := newRun(env, "reset")

	cmd := &cobra.Command{
		Use:   "reset [WORKTREE]",
		Short: "move a worktree without unsaved work onto a new change on trunk()",
		Long: `Move a worktree without unsaved work onto a new change on trunk(). Its Rex sessions
stay, and so do its bookmarks with what they are on.

` + currentHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeWorktree,
		RunE: r.start(func(args []string) error {
			w, ok, err := r.previewableTarget(args)
			if !ok || err != nil {
				return err
			}

			return r.reset(w)
		}),
	}
	r.addPreviewFlags(cmd, "say what reset would do, and do nothing")

	return cmd
}

func (r *run) reset(w worktree.Worktree) error {
	destination := worktree.Trunk
	if r.IsUnattended() {
		checkout, err := r.checkoutID(w)
		if err != nil {
			return err
		}
		if r.Result.Destination, err = worktree.CommitID(w, worktree.Trunk); err != nil {
			return err
		}
		if r.Result.Current, err = worktree.CommitID(w, "@"); err != nil {
			return err
		}
		if err := r.CheckPlan(checkout, nil); err != nil {
			return err
		}

		destination = r.Result.Destination
	}

	status, err := worktree.ReadStatus(w)
	if err != nil {
		return err
	}
	if len(status.Unsaved) > 0 {
		r.Block(operation.UnsavedWork)
		r.Result.Unsaved = changeIDs(status.Unsaved)
		return refusal("reset", w, []string{unsavedWork(w, status.Unsaved)})
	}

	r.say("Reset %s: move its working copy to a new change on %s", w.Label(), worktree.Trunk)
	if r.Result.DryRun {
		r.say("Dry run; nothing changed.")
		return nil
	}

	if err := worktree.StartOn(w, destination); err != nil {
		return err
	}

	r.Result.Effects.Reset = true

	return nil
}
