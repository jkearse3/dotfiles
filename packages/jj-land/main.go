// Command jj-land moves a local bookmark and cleans up a linear stack.
package main

import (
	"cmp"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jj-land/internal/bookmark"
)

func main() { cli.Main(newCommand(cmp.Or(os.Getenv("JJ_WORKSPACE_ROOT"), "."))) }

func newCommand(dir string) *cobra.Command {
	var onto string
	var forget, dryRun bool

	cmd := &cobra.Command{
		Use:   "jj-land [REVSET]",
		Short: "move a bookmark to the end of the stack on it",
		Long: `Move a bookmark forward to the revision in REVSET, and delete the local bookmarks
that it passes. REVSET defaults to revsets.bookmark-advance-to, which is where
jj bookmark advance moves bookmarks to. Nothing is fetched or pushed.`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return completeRevision(dir), cobra.ShellCompDirectiveNoFileComp
		},
	}
	cmd.Flags().StringVarP(&onto, "onto", "o", "", "move this local `BOOKMARK` (default the one on trunk())")
	cmd.Flags().BoolVar(&forget, "forget", false, "forget the passed bookmarks, so that a push does not delete them")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would change without changing it")
	if err := cmd.RegisterFlagCompletionFunc("onto", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		names, _ := bookmark.Local(dir)
		return names, cobra.ShellCompDirectiveNoFileComp
	}); err != nil {
		panic(err)
	}

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var err error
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

		_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.Join(describe(landing, forget, dryRun), "\n"))
		return err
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

// completeRevision keeps jj quoting for names that need it in a revset.
func completeRevision(dir string) []string {
	output, _ := jj.Run(dir, "bookmark", "list", "--ignore-working-copy", "-T", `if(!remote && present, name ++ "\n")`)
	return append([]string{
		cobra.CompletionWithDesc("@", "Current revision"),
		cobra.CompletionWithDesc("@-", "Parent revision"),
	}, strings.FieldsFunc(output, func(r rune) bool { return r == '\n' })...)
}
