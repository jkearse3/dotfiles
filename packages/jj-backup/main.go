// Command jj-backup preserves a remote bookmark across rewrites.
package main

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jj-backup/internal/bookmark"
)

func main() { cli.Main(newCommand(cmp.Or(os.Getenv("JJ_WORKSPACE_ROOT"), "."), time.Now)) }

func newCommand(dir string, now func() time.Time) *cobra.Command {
	var remote string

	cmd := &cobra.Command{
		Use:   "jj-backup BOOKMARK",
		Short: "keep what a remote has of a bookmark",
		Long: `Fetch BOOKMARK from the remote, and give what it has a local bookmark, whose name
is printed. Revisions that only the remote has are duplicated with new change IDs, so
that the backup keeps them when their changes are rewritten.`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			var names []string
			if len(args) == 0 {
				names, _ = bookmark.Everywhere(dir)
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := bookmark.Backup(dir, args[0], remote, now())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), name)
			return err
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "origin", "the `REMOTE` that has the bookmark")
	if err := cmd.RegisterFlagCompletionFunc("remote", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		names, _ := remotes(dir)
		return names, cobra.ShellCompDirectiveNoFileComp
	}); err != nil {
		panic(err)
	}

	return cmd
}

// remotes returns the names of the remotes.
func remotes(dir string) ([]string, error) {
	output, err := jj.Run(dir, "git", "remote", "list", "--ignore-working-copy")
	names := nonEmptyLines(output)
	for i, line := range names {
		names[i], _, _ = strings.Cut(line, " ") // The URL follows.
	}

	return names, err
}

func nonEmptyLines(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == '\n' })
}
