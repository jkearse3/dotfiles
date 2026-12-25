package command

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/margin/internal/server"
)

// The functions below complete a FILE or @ID. A shell offers files only when they
// return no candidate that fits.

// completeFile offers files.
func completeFile(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	return nil, cobra.ShellCompDirectiveDefault
}

// completeDocument offers IDs after an @, and else files.
func completeDocument(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 || !strings.HasPrefix(word, "@") {
		return completeFile(cmd, args, word)
	}

	return completeActive(cmd, args, word)
}

// completeActive offers the IDs of the active documents, with their titles, and files
// for a word that is not the start of an ID.
func completeActive(_ *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
	lines, err := askServer(server.ActionCompletions, "")
	if err != nil {
		return nil, cobra.ShellCompDirectiveDefault
	}

	given := map[string]bool{}
	for _, argument := range args {
		given[argument] = true
	}

	var candidates []string
	for line := range strings.SplitSeq(lines, "\n") {
		id, _, _ := strings.Cut(line, "\t")
		if id != "" && strings.HasPrefix(id, word) && !given[id] {
			candidates = append(candidates, line)
		}
	}

	return candidates, cobra.ShellCompDirectiveDefault
}
