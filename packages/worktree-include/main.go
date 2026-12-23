// Command worktree-include copies the gitignored files a `.worktreeinclude`
// selects from a repository's primary worktree into a linked one.
//
// With --post-checkout it runs as Git's post-checkout hook and populates the
// linked worktree `git worktree add` just created. README.md describes what is
// selected and how it is copied.
package main

import (
	"errors"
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
	var dryRun, isPostCheckout bool

	cmd := &cobra.Command{
		Use: "worktree-include [--dry-run] [DESTINATION]",
		Long: "Copy gitignored files selected by the primary worktree's " + includeFile + " into\n" +
			"DESTINATION, a linked worktree of the same repository. It defaults to the\n" +
			"current directory's worktree.",
		DisableFlagsInUseLine: true,
		Args: func(_ *cobra.Command, args []string) error {
			switch {
			case isPostCheckout && (dryRun || len(args) > 3):
				return errors.New("--post-checkout cannot be combined with other arguments")
			case isPostCheckout && len(args) < 3:
				return errors.New("--post-checkout needs PREVIOUS_HEAD, NEW_HEAD, and CHECKOUT_KIND")
			case !isPostCheckout && len(args) > 1:
				return fmt.Errorf("expected one DESTINATION, got %d arguments", len(args))
			}

			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
			if isPostCheckout {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}

			return cli.CompleteDir(cmd, args, word)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := destination(args, isPostCheckout)
			if err != nil || dir == "" {
				return err
			}

			files, err := populate(dir, dryRun)

			return errors.Join(err, printFiles(cmd, files))
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be copied without writing anything")
	cmd.Flags().BoolVar(&isPostCheckout, "post-checkout", false,
		"run as Git's post-checkout hook\n"+
			"with its arguments PREVIOUS_HEAD NEW_HEAD\n"+
			"CHECKOUT_KIND, populating newly added linked worktrees")

	return cmd
}

// destination returns the directory whose worktree to populate, or "" when Git ran
// its post-checkout hook for anything but a new worktree.
func destination(args []string, isPostCheckout bool) (string, error) {
	if !isPostCheckout {
		return cli.Dir(args)
	}

	// Git runs the hook at the root of the worktree it checked out.
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	return git.AddedWorktree(dir, args[0], args[2])
}

func printFiles(cmd *cobra.Command, files []populatedFile) error {
	for _, file := range files {
		if file.outcome == keptExisting {
			cmd.PrintErrf("worktree-include: kept existing %s (differs from source)\n", file.path)
			continue
		}

		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", file.outcome, file.path); err != nil {
			return err
		}
	}

	return nil
}
