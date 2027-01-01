package command

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/jjx/internal/bookmark"
)

func newBackup(env Env) *cobra.Command {
	var remote string

	cmd := &cobra.Command{
		Use:   "backup BOOKMARK",
		Short: "keep what a remote has of a bookmark",
		Long: `Fetch BOOKMARK from the remote, and give what it has a local bookmark, whose name
is printed. Revisions that only the remote has are duplicated with new change IDs, so
that the backup keeps them when their changes are rewritten.`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: first(env.completeNames(bookmark.Everywhere)),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}
			name, err := bookmark.Backup(dir, args[0], remote, env.Now())
			if err != nil {
				return err
			}
			return printLines(cmd, name)
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "origin", "the `REMOTE` that has the bookmark")
	completeFlag(cmd, "remote", env.completeNames(remotes))

	return cmd
}

func newLand(env Env) *cobra.Command {
	var onto string
	var forget, dryRun bool

	cmd := &cobra.Command{
		Use:   "land [REVSET]",
		Short: "move a bookmark to the end of the stack on it",
		Long: `Move a bookmark forward to the revision in REVSET, and delete the local bookmarks
that it passes. REVSET defaults to revsets.bookmark-advance-to, which is where
jj bookmark advance moves bookmarks to. Nothing is fetched or pushed.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: first(env.completeRevision),
	}
	cmd.Flags().StringVarP(&onto, "onto", "o", "", "move this local `BOOKMARK` (default the one on trunk())")
	cmd.Flags().BoolVar(&forget, "forget", false, "forget the passed bookmarks, so that a push does not delete them")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would change without changing it")
	completeFlag(cmd, "onto", env.completeNames(bookmark.Local))

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		dir, err := env.Dir()
		if err != nil {
			return err
		}

		var target string
		if len(args) > 0 {
			target = args[0]
		} else if target, err = bookmark.AdvanceTarget(dir); err != nil {
			return err
		}
		if !cmd.Flags().Changed("onto") {
			if onto, err = bookmark.OnTrunk(dir); err != nil {
				return err
			}
		}

		landing, err := bookmark.PlanLanding(dir, target, onto)
		if err != nil {
			return err
		}
		if !dryRun {
			if err := bookmark.Land(dir, landing, forget); err != nil {
				return err
			}
		}

		return printLines(cmd, describe(landing, forget, dryRun)...)
	}

	return cmd
}

// describe returns what landing does, or with dryRun would do.
func describe(landing bookmark.Landing, forget, dryRun bool) []string {
	move, remove := "Moved", "Deleted"
	switch {
	case dryRun && forget:
		move, remove = "Would move", "Would forget"
	case dryRun:
		move, remove = "Would move", "Would delete"
	case forget:
		remove = "Forgot"
	}

	lines := []string{fmt.Sprintf("%s %s to %s", move, landing.Onto, landing.ChangeID)}
	if len(landing.Passed) > 0 {
		lines = append(lines, remove+" bookmarks: "+strings.Join(landing.Passed, ", "))
	}

	return lines
}
