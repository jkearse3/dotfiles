package command

import (
	"strings"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// completeFlag has complete offer the values of the option name of cmd.
func completeFlag(cmd *cobra.Command, name string, complete cobra.CompletionFunc) {
	if err := cmd.RegisterFlagCompletionFunc(name, complete); err != nil {
		panic(err) // The option is missing.
	}
}

func completeDirs(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveFilterDirs
}

// first returns complete for the first argument alone.
func first(complete cobra.CompletionFunc) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		return complete(cmd, args, word)
	}
}

// completeNames offers what list returns for the current directory.
func (e Env) completeNames(list func(dir string) ([]string, error)) cobra.CompletionFunc {
	return func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		dir, err := e.Dir()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		names, _ := list(dir) // Outside of a repository there are none.

		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

// completeRevision offers revisions.
func (e Env) completeRevision(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
	bookmarks, directive := e.completeNames(bookmarkSymbols)(cmd, args, word)

	return append([]string{
		cobra.CompletionWithDesc("@", "Current revision"),
		cobra.CompletionWithDesc("@-", "Parent revision"),
	}, bookmarks...), directive
}

// bookmarkSymbols returns the local bookmarks as a revset names them. Unlike in JSON, jj
// has those in quotes that need it.
func bookmarkSymbols(dir string) ([]string, error) {
	output, err := jj.Run(dir, "bookmark", "list", "--ignore-working-copy", "-T", `if(!remote && present, name ++ "\n")`)
	return nonEmptyLines(output), err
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
