package command

import (
	"os/exec"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// completeWorktree offers what the argument WORKTREE can be, which is the first one:
// names in the current repository, and then the labels of all worktrees.
func (e Env) completeWorktree(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	r := newRun(e, cmd.Name())
	if err := r.load(); err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	worktrees, _ := worktree.ListAll(r.repositories)

	return references(worktrees, r.dir, r.repositories), cobra.ShellCompDirectiveNoFileComp
}

// references returns all that worktree.Find finds one of worktrees by in the folder dir.
// It does not read their state, so it is fast enough to complete with.
func references(worktrees []worktree.Worktree, dir string, repositories []worktree.Repository) []string {
	var names, labels []string
	current, err := worktree.CurrentRepository(dir, repositories)
	for _, w := range worktrees {
		labels = append(labels, w.Label())
		if err == nil && w.Repository == current.Name && !strings.Contains(w.Name, "/") {
			names = append(names, w.Name)
		}
	}

	return slices.Concat(names, labels)
}

// completeRepository offers the names of the registered repositories for the first
// argument.
func (e Env) completeRepository(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	var names []string
	if file, err := e.Registry(); err == nil && len(args) == 0 {
		names = repositoryNames(file)
	}

	return names, cobra.ShellCompDirectiveNoFileComp
}

func repositoryNames(file registry.File) []string {
	repositories, _ := file.Repositories() // Without them there is nothing to offer.
	names := make([]string, len(repositories))
	for i, repository := range repositories {
		names[i] = repository.Name
	}

	return names
}

// completeRevision offers revisions that a new worktree is likely to start on.
func (e Env) completeRevision(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	revisions := []string{
		cobra.CompletionWithDesc(worktree.Trunk, "Trunk"),
		cobra.CompletionWithDesc("@", "Current revision"),
		cobra.CompletionWithDesc("@-", "Parent revision"),
	}

	if dir, err := e.Dir(); err == nil {
		jj := exec.Command("jj", "bookmark", "list", "--ignore-working-copy", "-T", `if(!remote && present, name ++ "\n")`)
		jj.Dir = dir
		bookmarks, _ := jj.Output() // Outside of a repository there are none.
		revisions = append(revisions, strings.Fields(string(bookmarks))...)
	}

	return revisions, cobra.ShellCompDirectiveNoFileComp
}
