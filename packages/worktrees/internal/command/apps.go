package command

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
)

// addAppFlag adds the option --app, and returns where it puts the apps that the user
// chooses, which are none without it.
func (r *run) addAppFlag(cmd *cobra.Command, help string) *[]*surface.App {
	f := &appFlag{all: r.Apps}
	cmd.Flags().Var(f, "app", fmt.Sprintf("%s (%s)", help, f.choices()))
	complete := cobra.FixedCompletions(f.ids(), cobra.ShellCompDirectiveNoFileComp)
	if err := cmd.RegisterFlagCompletionFunc("app", complete); err != nil {
		panic(err) // The option is missing.
	}

	return &f.chosen
}

// appFlag is the value of an option that can be given for several apps.
type appFlag struct{ all, chosen []*surface.App }

func (f *appFlag) ids() []string {
	var ids []string
	for _, app := range f.all {
		ids = append(ids, app.ID)
	}

	return ids
}

func (f *appFlag) choices() string { return strings.Join(f.ids(), ", ") }

func (f *appFlag) Set(id string) error {
	i := slices.IndexFunc(f.all, func(app *surface.App) bool { return app.ID == id })
	if i < 0 {
		return fmt.Errorf("choose from %s", f.choices())
	}

	if !slices.Contains(f.chosen, f.all[i]) {
		f.chosen = append(f.chosen, f.all[i])
	}

	return nil
}

func (f *appFlag) String() string { return "" }
func (f *appFlag) Type() string   { return "APP" }

// callerApp returns the app that this program runs in, unless that is none or several.
func (r *run) callerApp() (*surface.App, error) {
	var hosts []*surface.App
	for _, app := range r.Apps {
		if app.HostsCaller() {
			hosts = append(hosts, app)
		}
	}

	all := appFlag{all: r.Apps}
	switch len(hosts) {
	case 1:
		return hosts[0], nil
	case 0:
		return nil, fmt.Errorf("not running in %s; choose an app with --app (%s)", english.List(namesOf(r.Apps), "or"), all.choices())
	default:
		return nil, fmt.Errorf("running in both %s; choose one with --app (%s)", english.List(namesOf(hosts), "and"), all.choices())
	}
}

func namesOf(apps []*surface.App) []string {
	names := make([]string, len(apps))
	for i, app := range apps {
		names[i] = app.Name
	}

	return names
}
