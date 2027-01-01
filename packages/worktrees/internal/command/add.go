package command

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newAdd(env Env) *cobra.Command {
	r := newRun(env, "add")
	var base, destination string
	var isShown, inBackground bool

	cmd := &cobra.Command{
		Use:   "add NAME",
		Short: "create a worktree in the current repository, optionally open it with -o or -b",
		Long: `Create a worktree in the current repository and optionally open it with -o or -b.
NAME is one path component. The folder defaults to the location printed by
worktrees path --default NAME. Give --path to choose a different folder.
Relative paths and revisions are resolved from the calling directory.`,
		Args: cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&base, "base", worktree.Trunk, "start on the revision `REV`")
	cmd.Flags().StringVar(&destination, "path", "", "create the worktree at `DIR`")
	if err := cmd.MarkFlagDirname("path"); err != nil {
		panic(err)
	}
	cmd.Flags().BoolVarP(&isShown, "open", "o", false, "open the new worktree in Rex")
	cmd.Flags().BoolVarP(&inBackground, "background", "b", false, "create the new worktree's Rex session without showing it")
	cmd.MarkFlagsMutuallyExclusive("open", "background")
	r.addJSONFlag(cmd)
	if err := cmd.RegisterFlagCompletionFunc("base", env.completeRevision); err != nil {
		panic(err) // The option is missing.
	}

	cmd.RunE = r.start(func(args []string) error {
		if cmd.Flags().Changed("path") && destination == "" {
			return errors.New("--path requires a nonempty directory name")
		}

		w, err := r.create(args[0], base, destination)
		if err != nil {
			return err
		}

		r.say("%s", w.Path)
		if !isShown && !inBackground {
			return nil
		}

		if err := r.open(w, r.Apps, inBackground); err != nil {
			return fmt.Errorf("%w; created %s, retry with: %s", err, w.Label(), openCommand(w, r.Apps, inBackground))
		}

		return nil
	})

	return cmd
}

// openCommand returns the shell command that opens w in apps.
func openCommand(w worktree.Worktree, apps []*surface.App, inBackground bool) string {
	args := []string{"worktrees", "open", w.Label()}
	for _, app := range apps {
		args = append(args, "--app", app.ID)
	}
	if inBackground {
		args = append(args, "--background")
	}

	return shell.Command(args...)
}

// create creates the worktree name of the current repository on the revision base. It
// registers the repository first if need be, under the name of its folder.
func (r *run) create(name, base, destination string) (worktree.Worktree, error) {
	if err := worktree.CheckName(name); err != nil {
		return worktree.Worktree{}, err
	}

	checkout, err := jj.MainCheckout(r.dir)
	if errors.Is(err, jj.ErrNoRepository) {
		err = fmt.Errorf("%w; run worktrees add inside the repository the worktree belongs to", err)
	}
	if err != nil {
		return worktree.Worktree{}, err
	}

	repository, ok := worktree.RepositoryAt(checkout, r.repositories)
	if ok {
		err = r.checkNewLabel(repository.Name, name)
	} else {
		repository, err = r.registerForAdd(checkout, name)
	}
	if err != nil {
		return worktree.Worktree{}, err
	}

	w, err := worktree.Create(repository, name, base, destination, r.dir, r.cmd.ErrOrStderr())
	if w.Path != "" {
		r.SetTarget(w)
	}
	r.Result.WorkspacePresent = err != nil && w.Path != ""
	r.Result.Effects.Created = err == nil

	return w, err
}

// registerForAdd registers the repository of checkout for its worktree name.
func (r *run) registerForAdd(checkout, name string) (worktree.Repository, error) {
	done, err := r.register(checkout, registration{
		newWorktree: name,
		// add has no option for the repository name.
		command: func(repository string) string {
			return shell.Command("worktrees", "repo", "add", "--name", repository) +
				"; then run: " + r.retryAdd(name)
		},
	})
	if err != nil {
		return worktree.Repository{}, err
	}

	if done.isChange {
		r.Result.Effects.Registered = done.repository.Name
	}
	r.note("%s", done.report)

	return done.repository, nil
}

// retryAdd preserves the requested checkout and session after a registration conflict.
func (r *run) retryAdd(name string) string {
	args := []string{"worktrees", "add", name}
	flags := r.cmd.Flags()
	for _, key := range []string{"path", "base", "open", "background", "json"} {
		if flags.Changed(key) {
			args = append(args, "--"+key+"="+flags.Lookup(key).Value.String())
		}
	}

	return shell.Command(args...)
}

// checkNewLabel fails when a worktree of the repository with this name cannot be open
// in all apps by the name that it is to get.
func (r *run) checkNewLabel(repository, name string) error {
	tooLong := surface.CheckLabel(repository+"/"+name, r.Apps)
	if tooLong == nil {
		return nil
	}

	room := tooLong.Room(repository + "/")
	if room < 1 {
		return noRoomError(tooLong, repository)
	}

	return fmt.Errorf("%w, so give a name of at most %d bytes", tooLong, room)
}

// noRoomError is the error for a repository name that leaves no room for that of a
// worktree.
func noRoomError(tooLong *surface.LabelError, repository string) error {
	return fmt.Errorf("%w, and %s/ alone leaves no room for a name", tooLong, repository)
}
