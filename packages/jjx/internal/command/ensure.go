package command

import (
	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/checkout"
)

func newEnsure() *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "ensure [PATH]",
		Short: "give a Git checkout a compatible jj workspace",
		Long: `Make sure that the Git checkout which PATH is in has a jj workspace with the same Git
directory, author, and signing, and print its root. PATH defaults to the current
directory. A workspace without .git is refused, and an incompatible one is never
replaced.

Linked Git worktrees get a jj repository on their private Git directory, which jj does
not support, so check them after updating jj. After you move the primary checkout, run
git worktree repair before jjx ensure, which can then repair the linked workspaces.
Those that jj workspace add created share a repository, and stay as they are.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: cli.CompleteDir,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cli.Dir(args)
			if err != nil {
				return err
			}

			do := checkout.Ensure
			if dryRun {
				do = checkout.Describe
			}
			result, err := do(dir, warner(cmd))
			if err != nil {
				return err
			}

			return printLines(cmd, result)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would change without changing it")

	return cmd
}
