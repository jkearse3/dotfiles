// Package surface is what the commands need of the terminal apps that worktrees open
// in. An app is supported by a Driver, and all that is particular to it is there.
//
// Only this code says surface. Messages have the app's own word, such as "session".
package surface

import (
	"fmt"
	"slices"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Surface is what an app shows the terminals of a worktree in, such as a Rex session.
type Surface struct {
	// ID is never empty, and no other surface of the app has it.
	ID string
	// Label is its title. The driver sets it to that of the worktree.
	Label string
}

// App is a terminal app.
type App struct {
	// ID is what --app and --json call it, such as "rex".
	ID string
	// Name is what messages call it, such as "Rex".
	Name string
	// Noun is what the app calls a surface, such as "session".
	Noun string
	// MaxLabelBytes is how long a label may be, in UTF-8, or 0 without a limit.
	MaxLabelBytes int

	Driver
}

// Driver controls an app. It changes no surface but the ones it is given, so that those
// for other work stay as they are. Its errors are of the type Error.
type Driver interface {
	// Surfaces returns the surfaces of each of worktrees that has any, by its label. The
	// driver decides by the label or the path what belongs to a worktree.
	Surfaces(worktrees []worktree.Worktree) (map[string][]Surface, error)
	// Create creates a surface for w, with a terminal in its folder, and need not show it.
	Create(w worktree.Worktree) (Surface, error)
	// Place moves created, a surface that Create returned for w, to where the user looks
	// for it.
	Place(created Surface, w worktree.Worktree) error
	// Focus shows s in the app on this machine, or returns false when it is not running
	// here. It does not bring the app to the front.
	Focus(s Surface) (bool, error)
	// Describe says in one line what closing s closes, such as its tabs.
	Describe(s Surface) (string, error)
	// HostsCaller tells whether this program runs in a terminal of the app.
	HostsCaller() bool
	// HoldsCaller tells whether this program runs in a terminal of s, so that closing it
	// ends the program.
	HoldsCaller(s Surface) (bool, error)
	// ReturnToCheckout shows the surface of the main checkout in the place of caller,
	// which holds this program, if there is exactly one.
	ReturnToCheckout(caller Surface, checkout string) error
	// Close closes s and ends all that runs in it.
	Close(s Surface) error
	// Rename gives s the label. All that runs in it keeps running.
	Rename(s Surface, label string) error
	// RenameCommand returns the shell command that does what Rename does.
	RenameCommand(s Surface, label string) string
}

// Error is a failure of a terminal app.
type Error struct{ Err error }

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Errorf returns an Error with the message that fmt.Errorf makes.
func Errorf(format string, args ...any) error {
	return &Error{fmt.Errorf(format, args...)}
}

// Open is a surface that a worktree is open in.
type Open struct {
	App *App
	Surface
}

// Keys returns what tells the surfaces from all others, sorted. The user can move them
// in the app without a change of it.
func Keys(open []Open) []string {
	keys := make([]string, len(open))
	for i, o := range open {
		keys[i] = o.App.ID + "/" + o.ID
	}
	slices.Sort(keys)

	return keys
}

// OpenIn returns the surfaces of w, in the order of apps.
func OpenIn(w worktree.Worktree, apps []*App) ([]Open, error) {
	var open []Open
	for _, app := range apps {
		surfaces, err := app.Surfaces([]worktree.Worktree{w})
		if err != nil {
			return nil, err
		}

		for _, s := range surfaces[w.Label()] {
			open = append(open, Open{app, s})
		}
	}

	return open, nil
}

// AppError is why the surfaces of an app are not known.
type AppError struct {
	App *App
	Err error
}

func (e AppError) Error() string {
	return fmt.Sprintf("%s %ss unknown: %v", e.App.Name, e.App.Noun, e.Err)
}

// OpenByLabel returns the surfaces of each of worktrees that has any, by its label and
// in the order of apps, and the errors of the apps that it could not ask.
func OpenByLabel(worktrees []worktree.Worktree, apps []*App) (map[string][]Open, []AppError) {
	open := map[string][]Open{}
	var failures []AppError
	for _, app := range apps {
		surfaces, err := app.Surfaces(worktrees)
		if err != nil {
			failures = append(failures, AppError{app, err})
		}

		for label, found := range surfaces {
			for _, s := range found {
				open[label] = append(open[label], Open{app, s})
			}
		}
	}

	return open, failures
}

// AppCount is how many of some surfaces are in an app.
type AppCount struct {
	App   *App
	Count int
}

// CountByApp counts the surfaces in each app that has any, in the order of the first.
func CountByApp(open []Open) []AppCount {
	var counts []AppCount
	for _, o := range open {
		i := slices.IndexFunc(counts, func(c AppCount) bool { return c.App == o.App })
		if i < 0 {
			i = len(counts)
			counts = append(counts, AppCount{App: o.App})
		}
		counts[i].Count++
	}

	return counts
}

// Count says how many surfaces there are in each app, such as "2 Rex sessions".
func Count(open []Open) string {
	var counts []string
	for _, c := range CountByApp(open) {
		counts = append(counts, english.Count(c.Count, c.App.Name+" "+c.App.Noun))
	}

	return english.List(counts, "and")
}

// LabelError is the error for a label that is longer than an app accepts.
type LabelError struct {
	App   *App
	Label string
}

func (e *LabelError) Error() string {
	return fmt.Sprintf("%s is %d bytes; %s %s labels hold at most %d",
		e.Label, len(e.Label), e.App.Name, e.App.Noun, e.App.MaxLabelBytes)
}

// Room returns how many bytes the limit leaves for the rest of a label that has part,
// which is less than 1 when part alone fills it.
func (e *LabelError) Room(part string) int {
	return e.App.MaxLabelBytes - len(part)
}

// CheckLabel returns nil when all of apps accept label, and otherwise the error for the
// one that accepts the least.
func CheckLabel(label string, apps []*App) *LabelError {
	var failure *LabelError
	for _, app := range apps {
		isTooLong := app.MaxLabelBytes > 0 && len(label) > app.MaxLabelBytes
		if isTooLong && (failure == nil || app.MaxLabelBytes < failure.App.MaxLabelBytes) {
			failure = &LabelError{app, label}
		}
	}

	return failure
}
