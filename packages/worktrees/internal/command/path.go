package command

import "github.com/spf13/cobra"

func newPath(env Env) *cobra.Command {
	r := newRun(env, "path")

	return &cobra.Command{
		Use:   "path [WORKTREE]",
		Short: "print a worktree's actual path",
		Long: `Print the absolute path of an existing worktree, even after a rename.
A named lookup skips status checks. The picker reads status and can snapshot edits.

` + pickHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeWorktree,
		RunE: r.start(func(args []string) error {
			w, ok, err := r.target(args)
			if !ok || err != nil {
				return err
			}

			r.say("%s", w.Path)
			return nil
		}),
	}
}
