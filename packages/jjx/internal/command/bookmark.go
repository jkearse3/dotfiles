package command

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/jjx/internal/bookmark"
)

// newQueries returns the commands that print the names of bookmarks, and nothing when
// they find none.
func newQueries(env Env) []*cobra.Command {
	nearest := &cobra.Command{
		Use:               "nearest REVSET",
		Short:             "print the bookmarks on the revisions in REVSET",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: first(env.completeRevision),
		RunE: func(cmd *cobra.Command, args []string) error {
			return env.printNames(cmd, func(dir string) ([]string, error) { return bookmark.At(dir, args[0]) })
		},
	}

	commands := []*cobra.Command{nearest}
	for _, query := range []struct {
		name, short string
		find        func(dir string) ([]string, error)
	}{
		{"current", "print the bookmark nearest to the current revision", one(bookmark.Current)},
		{"default", "print the bookmark on trunk()", one(bookmark.Trunk)},
		{"previous", "print the bookmark that the current one is stacked on", one(bookmark.Previous)},
		{"stacked", "print the bookmarks from the current revision to trunk()", stackLines},
	} {
		commands = append(commands, &cobra.Command{
			Use:   query.name,
			Short: query.short,
			RunE:  func(cmd *cobra.Command, _ []string) error { return env.printNames(cmd, query.find) },
		})
	}

	return commands
}

func (e Env) printNames(cmd *cobra.Command, find func(dir string) ([]string, error)) error {
	dir, err := e.Dir()
	if err != nil {
		return err
	}
	names, err := find(dir)
	if err != nil {
		return err
	}

	return printLines(cmd, names...)
}

// one returns find for a list of names, which is empty when find returns "".
func one(find func(dir string) (string, error)) func(dir string) ([]string, error) {
	return func(dir string) ([]string, error) {
		name, err := find(dir)
		if name == "" || err != nil {
			return nil, err
		}

		return []string{name}, nil
	}
}

// stackLines returns the bookmarks of the stack, those on one revision in one line.
func stackLines(dir string) ([]string, error) {
	stack, err := bookmark.Stack(dir)
	lines := make([]string, len(stack))
	for i, names := range stack {
		lines[i] = strings.Join(names, ",")
	}

	return lines, err
}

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
			return env.printNames(cmd, one(func(dir string) (string, error) {
				return bookmark.Backup(dir, args[0], remote, env.Now())
			}))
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
