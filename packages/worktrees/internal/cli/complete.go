package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"worktrees/internal/command"
	"worktrees/internal/listing"
	"worktrees/internal/registry"
	"worktrees/internal/worktree"
)

// completer offers the values for one argument or flag value, each described
// by DESCRIPTION, given the word typed so far. Every candidate carries a
// description: cobra drops a candidate's tab when its description is empty,
// and zsh's completion then reads it differently.
type completer func(a *app, toComplete, description string) ([]cobra.Completion, cobra.ShellCompDirective)

// completeArguments returns the cobra completion function for ARGUMENTS:
// the argument the next positional word fills, given ARGS typed before it,
// offers its completer's values; past the last argument, nothing is offered.
func (a *app) completeArguments(arguments []argument) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) >= len(arguments) || arguments[len(args)].complete == nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		wanted := arguments[len(args)]
		return wanted.complete(a, toComplete, wanted.help)
	}
}

// described returns each of CANDIDATES starting with PREFIX, described by
// DESCRIPTION.
func described(candidates []string, prefix, description string) []cobra.Completion {
	var completions []cobra.Completion
	for _, candidate := range candidates {
		if strings.HasPrefix(candidate, prefix) {
			completions = append(completions, cobra.CompletionWithDesc(candidate, description))
		}
	}
	return completions
}

// completeWorktrees offers the WORKTREE arguments list --names prints. An
// unreadable registry offers nothing.
func completeWorktrees(a *app, toComplete, description string) ([]cobra.Completion, cobra.ShellCompDirective) {
	registered, err := registry.Repositories()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveError
	}
	references := listing.References(a.cwd, registered)
	return described(references, toComplete, description), cobra.ShellCompDirectiveNoFileComp
}

// completeRepositories offers the registered repositories' names.
func completeRepositories(_ *app, toComplete, description string) ([]cobra.Completion, cobra.ShellCompDirective) {
	registered, err := registry.Repositories()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveError
	}
	var names []string
	for _, repository := range registered {
		names = append(names, repository.Name)
	}
	return described(names, toComplete, description), cobra.ShellCompDirectiveNoFileComp
}

// completeRevisions offers --base revisions: trunk(), @, and @-, each with a
// label of its own, then the current repository's local bookmarks. Outside a
// jj repository, or when jj fails, only the first three are offered.
func completeRevisions(a *app, toComplete, description string) ([]cobra.Completion, cobra.ShellCompDirective) {
	var completions []cobra.Completion
	for _, fixed := range [][2]string{{worktree.Trunk, "Trunk"}, {"@", "Current revision"}, {"@-", "Parent revision"}} {
		completions = append(completions, described([]string{fixed[0]}, toComplete, fixed[1])...)
	}
	result, err := command.Run(command.Spec{
		Name: "jj",
		Args: []string{"bookmark", "list", "--ignore-working-copy", "-T", `if(!remote && present, name ++ "\n")`},
		Dir:  a.cwd,
	})
	if err == nil && result.ExitCode == 0 {
		completions = append(completions, described(strings.Fields(result.Stdout), toComplete, description)...)
	}
	return completions, cobra.ShellCompDirectiveNoFileComp
}

// completeDirectories offers the directories whose path starts with the typed
// word, each ending in /, sorted by name.
//
// As in fish's and default zsh's directory completion, hidden directories,
// whose names start with ., are offered only when the typed name starts with
// . too. A leading ~ or ~USER is expanded to find them and kept in each
// candidate. cobra's zsh script expands the typed word before asking, so a
// word under the home directory also gets each candidate spelled from ~;
// zsh keeps whichever spelling matches what was typed. A folder that cannot
// be listed, such as one still being typed, offers nothing.
func completeDirectories(_ *app, toComplete, description string) ([]cobra.Completion, cobra.ShellCompDirective) {
	directive := cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace | cobra.ShellCompDirectiveKeepOrder
	typedFolder, partialName := filepath.Split(toComplete)
	folder := "."
	if typedFolder != "" {
		folder = worktree.ExpandUser(typedFolder)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, directive
	}

	home := worktree.Home()
	isUnderHome := filepath.IsAbs(typedFolder) && worktree.IsInside(typedFolder, home)
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, partialName) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(partialName, ".")) {
			continue
		}
		if info, err := os.Stat(filepath.Join(folder, name)); err == nil && info.IsDir() {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	var completions []cobra.Completion
	for _, name := range names {
		completions = append(completions, cobra.CompletionWithDesc(typedFolder+name+"/", description))
	}
	if isUnderHome {
		tilde := "~" + strings.TrimPrefix(filepath.Clean(typedFolder), filepath.Clean(home))
		tilde = strings.TrimSuffix(tilde, "/") + "/"
		for _, name := range names {
			completions = append(completions, cobra.CompletionWithDesc(tilde+name+"/", description))
		}
	}
	return completions, directive
}

// completeHelpTopics offers the subcommands of the command ARGS name, for
// help: those help lists.
func completeHelpTopics(command *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	target, _, err := command.Root().Find(args)
	if err != nil || target == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var completions []cobra.Completion
	for _, subcommand := range target.Commands() {
		isListed := subcommand.IsAvailableCommand() || subcommand.Name() == "help"
		if isListed && strings.HasPrefix(subcommand.Name(), toComplete) {
			completions = append(completions, cobra.CompletionWithDesc(subcommand.Name(), subcommand.Short))
		}
	}
	return completions, cobra.ShellCompDirectiveNoFileComp
}
