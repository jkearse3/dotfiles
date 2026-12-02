// Package surface defines surfaces: the terminal app containers worktrees
// open in, behind one Driver interface.
//
// A surface is the top-level container a terminal app shows a worktree's
// terminals in, such as a Rex session or a Herdr app space. A worktree can be
// open in any number of surfaces, across apps and within one. The commands
// reach a terminal app only through Driver, so supporting another app means
// writing another driver and adding it to the CLI's driver list; --app then
// accepts its AppID. "Surface" is this code's word only: what users see is
// each app's own noun, such as session or space.
//
// Each driver decides which of its surfaces belong to a worktree, from the
// worktree's label (REPO/NAME) or its path, and touches no surface the
// commands do not name, so surfaces for work outside any worktree are left
// alone. Renaming a worktree renames its surfaces in place through the
// driver, so they keep belonging to it. A driver also declares the longest
// label its app accepts, so the commands refuse a longer one before changing
// anything rather than failing inside the app.
package surface

import (
	"fmt"
	"os"

	"worktrees/internal/messages"
	"worktrees/internal/worktree"
)

// Surface is a terminal app container: the app's ID for it and its label.
type Surface struct {
	ID    string
	Label string
}

// NoWindowError is an app having no window open on this machine to ask or
// act in. Its message also says how to open one.
type NoWindowError struct {
	Message string
}

func (e *NoWindowError) Error() string { return e.Message }

// Driver is what the commands need from a terminal app. Each method that
// returns an error fails when the app does.
type Driver interface {
	// AppID is the app's stable key for scripts, such as rex; list --json
	// reports it and --app accepts it.
	AppID() string
	// AppName is the app's name for messages, such as Rex.
	AppName() string
	// SurfaceNoun is what the app calls a surface, such as session.
	SurfaceNoun() string
	// MaxLabelBytes is the longest label the app accepts for a surface, in
	// UTF-8 bytes, and whether the app has such a limit.
	MaxLabelBytes() (int, bool)

	// SurfacesOf returns the surfaces belonging to any of WORKTREES, each
	// carrying its worktree's label, in the order the app lists them. An app
	// with nowhere to show surfaces, such as Herdr with no window open, has
	// none.
	SurfacesOf(worktrees []worktree.Worktree) ([]Surface, error)
	// StrictSurfacesOf returns what SurfacesOf does, except that where the
	// app has nowhere to show surfaces it fails with a *NoWindowError. repo
	// migrate uses it to tell an app it could not check from one with no
	// surfaces to relabel.
	StrictSurfacesOf(worktrees []worktree.Worktree) ([]Surface, error)
	// Create creates a surface for WORKTREE whose first terminal starts in
	// its path. The surface is not necessarily shown.
	Create(worktree worktree.Worktree) (Surface, error)
	// Focus shows SURFACE in the app on this machine, reporting false when no
	// app window here can show it.
	Focus(surface Surface) (bool, error)
	// Describe returns one line saying what closing SURFACE closes, such as
	// its tabs and panes.
	Describe(surface Surface) (string, error)
	// HostsCaller reports whether this process runs in one of the app's
	// terminals, which makes the app the one open acts in by default.
	HostsCaller() bool
	// HoldsCaller reports whether this process runs in a terminal of SURFACE,
	// so closing SURFACE ends it.
	HoldsCaller(surface Surface) (bool, error)
	// Close closes SURFACE and ends every program running in it.
	Close(surface Surface) error
	// Rename gives SURFACE the label LABEL in place: it keeps its ID,
	// terminals, and the programs running in them.
	Rename(surface Surface, label string) error
	// RenameCommand returns the shell command, for someone to run by hand,
	// that does what Rename(SURFACE, LABEL) does.
	RenameCommand(surface Surface, label string) string
}

// Open is a surface a worktree is open in, with the driver for its app.
type Open struct {
	Driver  Driver
	Surface Surface
}

// LabelLimitBreach is a label longer than a terminal app accepts: the app's
// driver, the label, and both lengths in UTF-8 bytes.
type LabelLimitBreach struct {
	Driver        Driver
	Label         string
	LabelBytes    int
	MaxLabelBytes int
}

// String says what is too long, such as "dotfiles/x is 140 bytes; Rex
// session labels hold at most 128".
func (b LabelLimitBreach) String() string {
	return fmt.Sprintf(
		"%s is %d bytes; %s %s labels hold at most %d",
		b.Label, b.LabelBytes, b.Driver.AppName(), b.Driver.SurfaceNoun(), b.MaxLabelBytes,
	)
}

// FindLabelLimitBreach returns how LABEL breaks the label limit of one of
// DRIVERS' apps, and whether it breaks any. Lengths are UTF-8 bytes, which
// are never fewer than characters, so a label within an app's limit fits
// whether the app counts bytes or characters. Where LABEL is too long for
// several apps, the one with the smallest limit is named.
func FindLabelLimitBreach(label string, drivers []Driver) (LabelLimitBreach, bool) {
	var found LabelLimitBreach
	isFound := false
	for _, driver := range drivers {
		limit, hasLimit := driver.MaxLabelBytes()
		if !hasLimit || len(label) <= limit {
			continue
		}
		if !isFound || limit < found.MaxLabelBytes {
			found = LabelLimitBreach{
				Driver:        driver,
				Label:         label,
				LabelBytes:    len(label),
				MaxLabelBytes: limit,
			}
			isFound = true
		}
	}
	return found, isFound
}

// OpenSurfaces returns every surface WORKTREE is open in, app by app in
// DRIVERS order, failing when an app fails.
func OpenSurfaces(opened worktree.Worktree, drivers []Driver) ([]Open, error) {
	var opens []Open
	for _, driver := range drivers {
		found, err := driver.SurfacesOf([]worktree.Worktree{opened})
		if err != nil {
			return nil, err
		}
		for _, surface := range found {
			opens = append(opens, Open{
				Driver:  driver,
				Surface: surface,
			})
		}
	}
	return opens, nil
}

// ByLabel returns the surfaces each of WORKTREES is open in, by label, app by
// app in DRIVERS order. A worktree open nowhere has no entry. An app that
// fails leaves its surfaces out, with a warning on stderr, rather than
// failing the caller.
func ByLabel(drivers []Driver, worktrees []worktree.Worktree) map[string][]Open {
	opens := map[string][]Open{}
	for _, driver := range drivers {
		found, err := driver.SurfacesOf(worktrees)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: warning: %s %ss unknown: %s\n", messages.Program, driver.AppName(), driver.SurfaceNoun(), err)
			continue
		}
		for _, surface := range found {
			opens[surface.Label] = append(opens[surface.Label], Open{
				Driver:  driver,
				Surface: surface,
			})
		}
	}
	return opens
}

// Labelled returns the surfaces of SURFACES carrying LABEL, in order.
func Labelled(surfaces []Surface, label string) []Surface {
	var found []Surface
	for _, surface := range surfaces {
		if surface.Label == label {
			found = append(found, surface)
		}
	}
	return found
}

// AppCount is how many surfaces of a list are in one app.
type AppCount struct {
	Driver Driver
	Count  int
}

// PerApp counts OPENS per app, in the order the apps first appear.
func PerApp(opens []Open) []AppCount {
	var counts []AppCount
	for _, open := range opens {
		found := false
		for index := range counts {
			if counts[index].Driver.AppID() == open.Driver.AppID() {
				counts[index].Count++
				found = true
			}
		}
		if !found {
			counts = append(counts, AppCount{
				Driver: open.Driver,
				Count:  1,
			})
		}
	}
	return counts
}

// Counts counts OPENS per app in words, such as "2 Rex sessions".
func Counts(opens []Open) []string {
	var counts []string
	for _, count := range PerApp(opens) {
		counts = append(counts, messages.CountedNoun(count.Count, count.Driver.AppName()+" "+count.Driver.SurfaceNoun()))
	}
	return counts
}
