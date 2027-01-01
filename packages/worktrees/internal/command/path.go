package command

import (
	"fmt"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

func newPath(env Env) *cobra.Command {
	r := newRun(env, "path")
	var predict bool

	lookup := r.start(func(args []string) error {
		w, ok, err := r.target(args)
		if !ok || err != nil {
			return err
		}

		r.say("%s", w.Path)
		return nil
	})

	cmd := &cobra.Command{
		Use:   "path [WORKTREE] | path --default [NAME]",
		Short: "print a worktree's actual path or predict its default location",
		Long: `Print the absolute path of an existing worktree, even after a rename.
A named lookup skips status checks. The picker reads status and can snapshot edits.

` + pickHelp + `

With --default, print where add would put NAME in the current repository.
Omit NAME for the parent folder. Neither form requires registration or creates a folder.`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
			if predict {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return env.completeWorktree(cmd, args, prefix)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if !predict {
				return lookup(cmd, args)
			}

			dir, err := env.Dir()
			if err != nil {
				return err
			}

			var path string
			if len(args) == 0 {
				path, err = jj.DefaultWorkspaceFolder(dir)
			} else {
				path, err = jj.DefaultWorkspacePath(dir, args[0])
			}
			if err != nil {
				return err
			}

			_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
			return err
		},
	}
	cmd.Flags().BoolVar(&predict, "default", false, "predict the default folder in the current repository")

	return cmd
}
