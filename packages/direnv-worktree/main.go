// Command direnv-worktree authorizes direnv in new linked Git worktrees of
// repositories that opt in. README.md describes when it does and what it
// refuses.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	git "github.com/jkearse3/dotfiles/packages/go-git"
)

func main() {
	cli.Main(newCommand())
}

func newCommand() *cobra.Command {
	root := &cobra.Command{
		Use:  "direnv-worktree",
		Long: "Prepare direnv in new linked Git worktrees of repositories that opt in.",
	}
	root.AddCommand(
		&cobra.Command{
			Use:   "enable",
			Short: "enable automatic direnv preparation for linked worktrees",
			RunE: func(cmd *cobra.Command, _ []string) error {
				dir, err := os.Getwd()
				if err != nil {
					return err
				}

				primary, err := enable(dir)
				if err != nil {
					return err
				}

				_, err = fmt.Fprintf(cmd.OutOrStdout(),
					"Enabled automatic direnv preparation for linked worktrees in %s\n", primary)

				return err
			},
		},
		&cobra.Command{
			Use:   "disable",
			Short: "disable automatic direnv preparation for linked worktrees",
			RunE: func(cmd *cobra.Command, _ []string) error {
				dir, err := os.Getwd()
				if err != nil {
					return err
				}

				if err := disable(dir); err != nil {
					return err
				}

				_, err = fmt.Fprintln(cmd.OutOrStdout(), "Disabled automatic direnv preparation for this repository")

				return err
			},
		},
		&cobra.Command{
			Use:   "post-checkout [PREVIOUS_HEAD NEW_HEAD CHECKOUT_KIND]",
			Short: "handle Git's post-checkout hook",
			Args:  cobra.ArbitraryArgs,
			RunE: func(_ *cobra.Command, args []string) error {
				if len(args) < 3 {
					return nil
				}

				// Git runs the hook at the root of the worktree it checked out.
				dir, err := os.Getwd()
				if err != nil {
					return err
				}

				worktree, err := git.AddedWorktree(dir, args[0], args[2])
				if err != nil || worktree == "" {
					return err
				}

				return prepare(worktree)
			},
		},
		&cobra.Command{
			Use:   "prepare [WORKTREE]",
			Short: "prepare a new linked worktree as the post-checkout hook does",
			Long: "Prepare WORKTREE, a new linked worktree, as the post-checkout hook does. It\n" +
				"defaults to the current directory's worktree.",
			Args:              cobra.MaximumNArgs(1),
			ValidArgsFunction: cli.CompleteDir,
			RunE: func(_ *cobra.Command, args []string) error {
				dir, err := cli.Dir(args)
				if err != nil {
					return err
				}

				worktree, err := git.WorktreeRoot(dir)
				if err != nil {
					return err
				}

				return prepare(worktree)
			},
		},
	)

	return root
}
