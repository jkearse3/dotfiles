package command

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newRepo(env Env) *cobra.Command {
	repo := &cobra.Command{
		Use:   "repo",
		Short: "register, rename, unregister, or list the repositories whose worktrees are managed",
	}
	repo.AddCommand(
		newRepoAdd(env),
		newRepoRename(env),
		newRepoRemove(env),
		newRepoList(env),
	)

	return repo
}

func newRepoAdd(env Env) *cobra.Command {
	r := newRun(env, "repo add")
	var name string

	cmd := &cobra.Command{
		Use:   "add [PATH]",
		Short: "register a repository under a name, so its worktrees are managed",
		Long: `Register a repository under a name, so its worktrees are managed. Their labels are
NAME/<worktree name>. When NAME is registered for a folder that no longer exists,
that entry moves to this repository and keeps its labels and its other fields. jj's
and Git's links between the checkouts are not repaired.

PATH is the main checkout, one of its worktrees, or a folder inside either. Without
it, take the current directory.`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}

			return nil, cobra.ShellCompDirectiveFilterDirs
		},
		RunE: r.start(func(args []string) error {
			if name == "" && r.cmd.Flags().Changed("name") {
				return registry.NameError(name)
			}

			return r.addRepository(args, name)
		}),
	}
	cmd.Flags().StringVar(&name, "name", "",
		"the `NAME` to register it under, one path component that does not start with - (default: that of the folder of its main checkout)")

	return cmd
}

func newRepoRename(env Env) *cobra.Command {
	r := newRun(env, "repo rename")

	return &cobra.Command{
		Use:   "rename OLD NEW",
		Short: "rename a registered repository and relabel its worktrees' Rex sessions",
		Long: `Rename a registered repository, and relabel its worktrees' Rex sessions from
OLD/<worktree name> to NEW/<worktree name>. Its entry in the registry keeps its place,
its path, and its other fields. No folder moves.

NEW is one path component that does not start with -.`,
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: env.completeRepository,
		RunE:              r.start(func(args []string) error { return r.renameRepository(args[0], args[1]) }),
	}
}

func newRepoRemove(env Env) *cobra.Command {
	r := newRun(env, "repo remove")

	return &cobra.Command{
		Use:   "remove [REPOSITORY]",
		Short: "unregister a repository; its worktrees and their Rex sessions stay, unmanaged",
		Long: `Unregister a repository. Its worktrees and their Rex sessions stay, unmanaged.

REPOSITORY is its name, its main checkout as repo list prints it, or a folder in the
repository. Without it, take the current directory.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeRepository,
		RunE:              r.start(r.removeRepository),
	}
}

func newRepoList(env Env) *cobra.Command {
	r := newRun(env, "repo list")
	var asNames bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "print each registered repository's name and main checkout",
		RunE: r.start(func([]string) error {
			if len(r.repositories) == 0 {
				r.note("No repositories registered; register one with: worktrees repo add")
			}

			var width int
			for _, repository := range r.repositories {
				width = max(width, utf8.RuneCountInString(repository.Name))
			}
			for _, repository := range r.repositories {
				if asNames {
					r.say("%s", repository.Name)
				} else {
					r.say("%-*s  %s", width, repository.Name, repository.Checkout)
				}
			}

			return nil
		}),
	}
	cmd.Flags().BoolVar(&asNames, "names", false, "print only the names, one per line")

	return cmd
}

// addRepository registers the repository of the folder that args has, or else of the
// current one, as name or else as its folder is called.
func (r *run) addRepository(args []string, name string) error {
	folder := r.dir
	if len(args) > 0 {
		path, err := worktree.ExpandHome(args[0])
		if err != nil {
			return err
		}

		folder = worktree.From(r.dir, path)
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return fmt.Errorf("no folder %s; give a folder in the repository to register", args[0])
		}
	}

	checkout, err := jj.MainCheckout(folder)
	if errors.Is(err, jj.ErrNoRepository) {
		return fmt.Errorf("%s is not in a jj repository; run worktrees repo add inside the repository, or give its path",
			worktree.DisplayPath(folder))
	}
	if err != nil {
		return err
	}

	done, err := r.register(checkout, registration{
		name: name,
		command: func(name string) string {
			command := []string{"worktrees", "repo", "add", "--name", name}
			if len(args) > 0 {
				command = append(command, checkout)
			}

			return shell.Command(command...)
		},
	})
	if err != nil {
		return err
	}

	r.say("%s", done.report)

	return nil
}

// registration is how to register a repository.
type registration struct {
	// name is the one to register it under, or "" for that of its folder.
	name string
	// newWorktree is the name of a worktree that is to be created then, or "".
	newWorktree string
	// command returns the shell command that registers it under a name.
	command func(name string) string
}

// registered is a repository as it was registered, or had been.
type registered struct {
	repository worktree.Repository
	report     string
	isChange   bool
}

// register registers the repository with the main checkout at the path checkout. A name
// that is registered for a folder that is gone moves to it, so that labels stay. It
// fails when another repository has the name, or when a worktree would get a label that
// an app does not accept.
func (r *run) register(checkout string, how registration) (done registered, err error) {
	err = r.registry.Edit(func(edited *registry.Registry) error {
		done, err = r.registerIn(edited, checkout, how)
		return err
	})

	return done, err
}

func (r *run) registerIn(edited *registry.Registry, checkout string, how registration) (registered, error) {
	shown := worktree.DisplayPath(checkout)
	existing, isRegistered := worktree.RepositoryAt(checkout, edited.Repositories())
	name := cmp.Or(how.name, filepath.Base(checkout))
	if isRegistered {
		name = existing.Name
	}

	if how.newWorktree != "" {
		if err := r.checkNewLabel(name, how.newWorktree); err != nil {
			return registered{}, err
		}
	}

	if isRegistered && how.name != "" && how.name != name {
		return registered{}, fmt.Errorf("%s is already registered as %s; rename it with: %s",
			shown, name, shell.Command("worktrees", "repo", "rename", name, how.name))
	}
	if isRegistered {
		return registered{
			repository: existing,
			report:     fmt.Sprintf("%s is already registered as %s", shown, name),
		}, nil
	}

	if !worktree.IsName(name) {
		err := registry.NameError(name)
		if how.name == "" {
			err = fmt.Errorf("%w; register it under another name with: %s", err, how.command("NAME"))
		}
		return registered{}, err
	}

	added := registered{
		repository: worktree.Repository{
			Name:     name,
			Checkout: checkout,
		},
		report:   fmt.Sprintf("Registered %s as %s, so its worktrees are managed", shown, name),
		isChange: true,
	}
	if taken, ok := named(name, edited.Repositories()); ok {
		if info, err := os.Stat(taken.Checkout); err == nil && info.IsDir() {
			other := filepath.Base(filepath.Dir(checkout)) + "-" + filepath.Base(checkout)
			return registered{}, fmt.Errorf("%s already names the repository %s; register this one under another name with: %s",
				name, worktree.DisplayPath(taken.Checkout), how.command(other))
		}
		added.report = fmt.Sprintf("Moved %s from %s to %s", name, worktree.DisplayPath(taken.Checkout), shown)
	}

	worktrees, err := worktree.List(added.repository)
	if err != nil {
		return registered{}, err
	}
	for _, w := range worktrees {
		if tooLong := surface.CheckLabel(w.Label(), r.Apps); tooLong != nil {
			return registered{}, fmt.Errorf("%w; register the repository under a shorter name with: %s", tooLong, how.command("NAME"))
		}
	}

	return added, edited.Set(name, checkout)
}

func named(name string, repositories []worktree.Repository) (worktree.Repository, bool) {
	i := slices.IndexFunc(repositories, func(repository worktree.Repository) bool { return repository.Name == name })
	if i < 0 {
		return worktree.Repository{}, false
	}

	return repositories[i], true
}

// renameRepository gives the repository old the name, and the surfaces of its worktrees
// the labels that follow. It fails before it changes anything, or because a surface
// kept its label when all else was renamed.
func (r *run) renameRepository(old, name string) error {
	repository, ok := named(old, r.repositories)
	if !ok {
		return fmt.Errorf("no repository is registered as %s; see the registered repositories with: worktrees repo list", old)
	}
	if !worktree.IsName(name) {
		return registry.NameError(name)
	}
	if name == old {
		r.say("Repository %s already has that name; nothing to rename", old)
		return nil
	}
	if taken, ok := named(name, r.repositories); ok {
		return fmt.Errorf("%s already names the repository %s; choose another name", name, worktree.DisplayPath(taken.Checkout))
	}

	worktrees, err := worktree.List(repository)
	if err != nil && exists(repository.Checkout) {
		return fmt.Errorf("could not list the worktrees of %s at %s: %w; nothing changed",
			old, worktree.DisplayPath(repository.Checkout), err)
	}
	if err := r.checkRepositoryName(name, worktrees); err != nil {
		return err
	}

	renamed := slices.Clone(worktrees)
	for i := range renamed {
		renamed[i].Repository = name
	}
	relabels, adopted, err := r.planRelabels(worktrees, renamed)
	if err != nil {
		return err
	}

	if err := r.registry.Edit(func(edited *registry.Registry) error { return edited.Rename(old, name) }); err != nil {
		return err
	}

	done, failures := relabelAll(relabels)
	r.say("Renamed repository %s to %s%s", old, name, withSurfaces(append(done, adopted...)))

	return failures.err("a label under " + old + "/")
}

// checkRepositoryName fails when one of worktrees cannot be open in all apps by the
// label that it gets from the name of its repository.
func (r *run) checkRepositoryName(name string, worktrees []worktree.Worktree) error {
	if len(worktrees) == 0 {
		return nil
	}

	longest := slices.MaxFunc(worktrees, func(a, b worktree.Worktree) int { return cmp.Compare(len(a.Name), len(b.Name)) })
	tooLong := surface.CheckLabel(name+"/"+longest.Name, r.Apps)
	if tooLong == nil {
		return nil
	}

	room := tooLong.Room("/" + longest.Name)
	if room < 1 {
		return fmt.Errorf("%w, and /%s alone leaves no room for a repository name; rename the worktree first with: %s NEW",
			tooLong, longest.Name, shell.Command("worktrees", "rename", longest.Label()))
	}

	return fmt.Errorf("%w, so give the repository a name of at most %d bytes", tooLong, room)
}

// removeRepository unregisters the repository that args has, or else the current one. It
// lists the worktrees that no command shows any more then.
func (r *run) removeRepository(args []string) error {
	repository, err := r.findRepository(args)
	if err != nil {
		return err
	}

	worktrees, _ := worktree.List(repository) // Its checkout may be gone, and then it has none.
	open, _ := r.openByLabel(worktrees)
	if err := r.registry.Edit(func(edited *registry.Registry) error { return edited.Remove(repository.Name) }); err != nil {
		return err
	}

	r.say("Unregistered %s", worktree.DisplayPath(repository.Checkout))
	switch len(worktrees) {
	case 0:
		return nil
	case 1:
		r.say("Its worktree is no longer managed; it stays on disk with its work:")
	default:
		r.say("Its %d worktrees are no longer managed; they stay on disk with their work:", len(worktrees))
	}

	for _, w := range worktrees {
		line := "  " + w.Label() + "  " + w.Path
		if open := open[w.Label()]; len(open) > 0 {
			verb := "stay"
			if len(open) == 1 {
				verb = "stays"
			}
			line += fmt.Sprintf("  (open in %s, which %s open)", surface.Count(open), verb)
		}
		r.say("%s", line)
	}
	r.say("To manage %s again, run: %s", them(len(worktrees)),
		shell.Command("worktrees", "repo", "add", "--name", repository.Name, repository.Checkout))

	return nil
}

// findRepository returns the registered repository that args has, or else the current
// one. It can be given by its name, its main checkout even if that is gone, or a folder
// in it.
func (r *run) findRepository(args []string) (worktree.Repository, error) {
	if len(args) == 0 {
		checkout, err := jj.MainCheckout(r.dir)
		if errors.Is(err, jj.ErrNoRepository) {
			err = errors.New("not in a jj repository; give the name of a registered repository, as worktrees repo list prints it")
		}
		if err != nil {
			return worktree.Repository{}, err
		}

		return r.repositoryAt(checkout)
	}

	reference := args[0]
	if repository, ok := named(reference, r.repositories); ok {
		return repository, nil
	}

	path, err := worktree.ExpandHome(reference)
	if err != nil {
		return worktree.Repository{}, err
	}

	path = worktree.From(r.dir, path)
	repository, err := r.repositoryAt(path)
	if err == nil {
		return repository, nil
	}
	if !exists(path) && !strings.Contains(reference, "/") {
		return worktree.Repository{}, fmt.Errorf("no repository is registered as %s; see the registered repositories with: worktrees repo list", reference)
	}

	if checkout, checkoutErr := jj.MainCheckout(path); checkoutErr == nil {
		if repository, ok := worktree.RepositoryAt(checkout, r.repositories); ok {
			return repository, nil
		}
	}

	return worktree.Repository{}, err
}

func (r *run) repositoryAt(checkout string) (worktree.Repository, error) {
	repository, ok := worktree.RepositoryAt(checkout, r.repositories)
	if !ok {
		return worktree.Repository{}, fmt.Errorf("%s is not registered; see the registered repositories with: worktrees repo list",
			worktree.DisplayPath(checkout))
	}

	return repository, nil
}
