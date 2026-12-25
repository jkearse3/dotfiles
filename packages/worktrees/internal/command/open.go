package command

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newOpen(env Env) *cobra.Command {
	r := newRun(env, "open")
	var inBackground bool

	cmd := &cobra.Command{
		Use:               "open [WORKTREE]",
		Short:             "show a worktree in Rex, creating its session there if needed",
		Long:              "Show a worktree in Rex, creating its Rex session there if needed.\n\n" + pickHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeWorktree,
	}
	apps := r.addAppFlag(cmd, "show it in `APP`; repeat for several (default: the calling app, or the sole app with --json)")
	cmd.Flags().BoolVarP(&inBackground, "background", "b", false, "create its Rex session if needed without showing it")
	r.addJSONFlag(cmd)

	cmd.RunE = r.start(func(args []string) error {
		w, ok, err := r.target(args)
		if !ok || err != nil {
			return err
		}

		if len(*apps) == 0 && r.JSON && len(r.Apps) == 1 {
			*apps = r.Apps
		} else if len(*apps) == 0 {
			app, err := r.callerApp()
			if err != nil {
				return err
			}
			*apps = []*surface.App{app}
		}

		if err := r.open(w, *apps, inBackground); err != nil {
			return err
		}

		r.say("%s", w.Path)

		return nil
	})

	return cmd
}

// open opens w in each of apps, in the first surface it has there or else in a new one.
// Unless inBackground is set, it then shows that. It creates none when it cannot list
// those of all apps.
func (r *run) open(w worktree.Worktree, apps []*surface.App, inBackground bool) error {
	surfaces := make([]*surface.Surface, len(apps))
	var without []*surface.App
	for i, app := range apps {
		found, err := app.Surfaces([]worktree.Worktree{w})
		if err != nil {
			return err
		}

		if open := found[w.Label()]; len(open) > 0 {
			surfaces[i] = &open[0]
		} else {
			without = append(without, app)
		}
	}

	if tooLong := surface.CheckLabel(w.Label(), without); tooLong != nil {
		room := tooLong.Room(w.Repository + "/")
		if room < 1 {
			return noRoomError(tooLong, w.Repository)
		}
		return fmt.Errorf("%w, so give it a name of at most %d bytes with: %s NEW",
			tooLong, room, shell.Command("worktrees", "rename", w.Label()))
	}

	for i, app := range apps {
		if err := r.openIn(app, w, surfaces[i], inBackground); err != nil {
			return err
		}
	}

	return nil
}

// openIn opens w in app, where it has the surface s unless that is nil.
func (r *run) openIn(app *surface.App, w worktree.Worktree, s *surface.Surface, inBackground bool) error {
	isNew := s == nil
	if isNew {
		created, err := app.Create(w)
		if err != nil {
			return err
		}

		s = &created
		r.Result.Effects.CreatedSessions = append(r.Result.Effects.CreatedSessions, s.ID)
	}

	r.Result.Sessions = append(r.Result.Sessions, operation.Session{
		App:       app.ID,
		ID:        s.ID,
		IsCreated: isNew,
	})
	session := &r.Result.Sessions[len(r.Result.Sessions)-1]

	if isNew {
		if err := app.Place(*s, w); err != nil {
			r.note("Could not place %s below the main checkout: %v", w.Label(), err)
		}
		r.note("Created %s %s %s", app.Name, app.Noun, w.Label())
	} else if inBackground {
		r.note("%s is already open in %s", w.Label(), app.Name)
	}

	if inBackground {
		session.IsFocused = new(false)
		return nil
	}

	isFocused, err := app.Focus(*s)
	if err != nil {
		return err
	}

	session.IsFocused = &isFocused
	if isFocused {
		r.Result.Effects.Focused = append(r.Result.Effects.Focused, s.ID)
	} else {
		r.note("No %s app on this machine to show %s %s in", app.Name, app.Noun, w.Label())
	}

	return nil
}
