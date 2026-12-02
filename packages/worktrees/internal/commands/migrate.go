package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"worktrees/internal/listing"
	"worktrees/internal/messages"
	"worktrees/internal/registry"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// MigrateRegistry converts the old plain registry to repositories.json, then
// relabels surfaces from path-based labels to registry names.
//
// Conversion runs while repositories.json does not exist and the old
// registry does, and needs no app: it registers the old registry's
// repositories as convertedRepositories names them, and refuses, writing
// nothing, when one cannot be named.
//
// Relabelling then gives every surface in DRIVERS' apps carrying a registered
// worktree's path-based label (REPO as worktree.PathBasedRepositoryLabel
// reports it) that differs from its current label the current label, in
// place. On a run that does not convert, a path-based label that is another
// registered worktree's current label is left to that worktree and reported
// with the commands that relabel it by hand. A worktree's surfaces are not
// relabelled in an app whose label limit its current label breaks; that, like
// every conversion's worktree breaking a limit, is warned about. Every app is
// listed before anything is relabelled; an app that cannot be listed, Herdr
// with no window open included, is reported as not checked and the rest go
// on.
//
// stdout gets one line per change, or "Nothing to migrate"; stderr then gets
// the warnings, the labels left alone, and the apps not checked. With
// DRYRUN, the same is printed and nothing changes. It fails when conversion
// refuses or a relabel fails, giving each failure's hand command, and,
// relabelling nothing, when an app lists a surface without an ID.
func MigrateRegistry(drivers []surface.Driver, dryRun bool) error {
	isConverting := registry.IsConverting()
	var repositories []worktree.Repository
	if isConverting {
		checkouts, err := registry.ReadOld()
		if err != nil {
			return err
		}
		repositories, err = convertedRepositories(checkouts)
		if err != nil {
			return err
		}
		for _, repository := range repositories {
			fmt.Printf("Register %s as %s\n", worktree.DisplayPath(repository.Checkout), repository.Name)
		}
		fmt.Printf("Stop reading %s, which stays as it is and can be deleted\n", worktree.DisplayPath(registry.OldPath()))
		if !dryRun {
			if err := registry.WriteConverted(repositories); err != nil {
				return err
			}
		}
	} else {
		registered, err := registry.Repositories()
		if err != nil {
			return err
		}
		repositories = registered
	}

	inventory := worktree.DiscoverWorktrees(repositories)
	var warnings []string
	for _, unreadable := range inventory.Unreadable {
		warnings = append(warnings, listing.UnreadableWarning(unreadable))
	}
	pathBased, pathLabels := worktreesByPathBasedLabel(repositories, inventory.Worktrees, &warnings)
	// Conversion warns about every worktree whose label breaks a limit; later
	// runs only about those it then does not relabel.
	var breaching []worktree.Worktree
	if isConverting {
		for _, converted := range inventory.Worktrees {
			if _, found := surface.FindLabelLimitBreach(converted.Label, drivers); found {
				breaching = append(breaching, converted)
			}
		}
	}

	// Every app is listed before anything is relabelled, so a surface is
	// relabelled by its ID even after another took its old label.
	listed, notChecked := surfacesByPathBasedLabel(drivers, pathBased, pathLabels)
	current := map[string]worktree.Worktree{}
	for _, registered := range inventory.Worktrees {
		current[registered.Label] = registered
	}
	var relabels []relabel
	var leftLabels []string
	left := map[string][]surface.Open{}
	for _, app := range listed {
		if err := checkSurfaceIDs(app.driver, app.found); err != nil {
			return err
		}
		for _, pathLabel := range labelsInOrder(app.found) {
			surfaces := surface.Labelled(app.found, pathLabel)
			target := pathBased[pathLabel]
			var opens []surface.Open
			for _, listedSurface := range surfaces {
				opens = append(opens, surface.Open{
					Driver:  app.driver,
					Surface: listedSurface,
				})
			}
			switch decide(pathLabel, target, app.driver, isConverting, current) {
			case leaveToOwner:
				if _, seen := left[pathLabel]; !seen {
					leftLabels = append(leftLabels, pathLabel)
				}
				left[pathLabel] = append(left[pathLabel], opens...)
			case skipOverLimit:
				if !containsWorktree(breaching, target) {
					breaching = append(breaching, target)
				}
			case relabelToCurrent:
				for _, open := range opens {
					relabels = append(relabels, relabel{
						open:  open,
						label: target.Label,
					})
				}
			}
		}
	}

	for _, wanted := range relabels {
		driver := wanted.open.Driver
		fmt.Printf("Rename %s %s %s to %s\n", driver.AppName(), driver.SurfaceNoun(), wanted.open.Surface.Label, wanted.label)
	}
	if !isConverting && len(relabels) == 0 {
		fmt.Println("Nothing to migrate")
	}
	for _, limited := range breaching {
		if breach, found := surface.FindLabelLimitBreach(limited.Label, drivers); found {
			warnings = append(warnings, fmt.Sprintf(
				"%s: warning: %s",
				messages.Program, labelLimitMessage(breach, limited.RepositoryName(), limited.Label),
			))
		}
	}
	var reports []string
	for _, label := range leftLabels {
		reports = append(reports, leftLabelReport(label, left[label], current[label], pathBased[label]))
	}
	for _, line := range append(append(warnings, reports...), notChecked...) {
		fmt.Fprintln(os.Stderr, line)
	}
	if dryRun {
		fmt.Println("Dry run; nothing changed.")
		return nil
	}

	_, failures := relabelSurfaces(relabels)
	if len(failures) > 0 {
		return fmt.Errorf(
			"%s kept a path-based label; rename %s by hand:\n%s",
			messages.Joined(surface.Counts(failedOpens(failures)), "and"), itOrThem(len(failures)), handRelabelLines(failures),
		)
	}
	return nil
}

// migration is what migrate does with the surfaces under one path-based
// label in one app.
type migration int

const (
	// relabelToCurrent relabels the surfaces to their worktree's current
	// label.
	relabelToCurrent migration = iota
	// leaveToOwner leaves the surfaces to the worktree whose current label is
	// the path-based label, reporting them in case they were meant for the
	// other.
	leaveToOwner
	// skipOverLimit leaves the surfaces under their path-based label, since
	// the worktree's current label is longer than the app accepts.
	skipOverLimit
)

// decide returns what migrate does with DRIVER's surfaces under PATHLABEL,
// the path-based label of TARGET. Only a run that does not convert leaves a
// label to another worktree whose current label it is.
func decide(pathLabel string, target worktree.Worktree, driver surface.Driver, isConverting bool, current map[string]worktree.Worktree) migration {
	if _, isCurrent := current[pathLabel]; isCurrent && !isConverting {
		return leaveToOwner
	}
	if _, found := surface.FindLabelLimitBreach(target.Label, []surface.Driver{driver}); found {
		return skipOverLimit
	}
	return relabelToCurrent
}

func containsWorktree(worktrees []worktree.Worktree, wanted worktree.Worktree) bool {
	for _, listed := range worktrees {
		if listed == wanted {
			return true
		}
	}
	return false
}

// appSurfaces is one app's surfaces, in the app's order.
type appSurfaces struct {
	driver surface.Driver
	found  []surface.Surface
}

// labelsInOrder returns the labels SURFACES carry, each once, in the order
// they first appear.
func labelsInOrder(surfaces []surface.Surface) []string {
	var labels []string
	for _, listed := range surfaces {
		if !slices.Contains(labels, listed.Label) {
			labels = append(labels, listed.Label)
		}
	}
	return labels
}

// surfacesByPathBasedLabel lists the surfaces carrying each of PATHLABELS,
// app by app in DRIVERS order, and a report line for each app that could not
// be listed, Herdr with no window open included. With no labels to look for,
// no app is asked.
func surfacesByPathBasedLabel(drivers []surface.Driver, pathBased map[string]worktree.Worktree, pathLabels []string) ([]appSurfaces, []string) {
	if len(pathLabels) == 0 {
		return nil, nil
	}
	var standIns []worktree.Worktree
	for _, label := range pathLabels {
		standIns = append(standIns, worktree.Worktree{
			Label: label,
			Path:  pathBased[label].Path,
		})
	}
	var listed []appSurfaces
	var notChecked []string
	for _, driver := range drivers {
		found, err := driver.StrictSurfacesOf(standIns)
		if err != nil {
			// A missing window's own message ends by saying to run again, which
			// this line says already.
			reason := err.Error()
			if _, ok := errors.AsType[*surface.NoWindowError](err); ok {
				reason = "no window is open"
			}
			notChecked = append(notChecked, fmt.Sprintf(
				"%s: %s not checked: %s; run worktrees repo migrate again to relabel its %ss",
				messages.Program, driver.AppName(), reason, driver.SurfaceNoun(),
			))
			continue
		}
		listed = append(listed, appSurfaces{
			driver: driver,
			found:  found,
		})
	}
	return listed, notChecked
}

// convertedRepositories names each of CHECKOUTS, the old registry's main
// checkouts in order, as conversion registers them: after its folder, or
// <parent folder>-<folder> when an earlier one took that name. It fails,
// naming every checkout that cannot be named so, when a name breaks the NAME
// rule or is still taken.
func convertedRepositories(checkouts []string) ([]worktree.Repository, error) {
	var repositories []worktree.Repository
	var problems []string
	for _, checkout := range checkouts {
		name := filepath.Base(checkout)
		if _, taken := repositoryNamed(name, repositories); taken {
			name = filepath.Base(filepath.Dir(checkout)) + "-" + filepath.Base(checkout)
		}
		taken, isTaken := repositoryNamed(name, repositories)
		switch {
		case !worktree.FollowsNameRule(name):
			problems = append(problems, fmt.Sprintf(
				"- %s: %q is not one path component that does not start with -",
				worktree.DisplayPath(checkout), name,
			))
		case isTaken:
			problems = append(problems, fmt.Sprintf(
				"- %s: %s already names %s",
				worktree.DisplayPath(checkout), name, worktree.DisplayPath(taken.Checkout),
			))
		default:
			repositories = append(repositories, worktree.Repository{
				Name:     name,
				Checkout: checkout,
			})
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf(
			"cannot name every repository in %s:\n%s\nwrite %s by hand instead, in the shape worktrees --help shows; nothing changed",
			registry.OldPath(), strings.Join(problems, "\n"), registry.Path(),
		)
	}
	return repositories, nil
}

// worktreesByPathBasedLabel returns each of WORKTREES, of REPOSITORIES, whose
// path-based label differs from its label, keyed by that path-based label,
// with the labels in order. A repository whose path-based REPO jjx cannot
// report is skipped, with a warning appended to WARNINGS.
func worktreesByPathBasedLabel(
	repositories []worktree.Repository,
	worktrees []worktree.Worktree,
	warnings *[]string,
) (map[string]worktree.Worktree, []string) {
	byName := map[string]worktree.Repository{}
	for _, repository := range repositories {
		byName[repository.Name] = repository
	}
	prefixes := map[string]string{}
	unknown := map[string]bool{}
	found := map[string]worktree.Worktree{}
	var labels []string
	for _, listed := range worktrees {
		repository := byName[listed.RepositoryName()]
		if _, known := prefixes[repository.Name]; !known && !unknown[repository.Name] {
			prefix, err := worktree.PathBasedRepositoryLabel(repository.Checkout)
			if err != nil {
				unknown[repository.Name] = true
				*warnings = append(*warnings, listing.UnreadableWarning(worktree.UnreadableRepository{
					Repository: repository,
					Reason:     err.Error(),
				}))
			} else {
				prefixes[repository.Name] = prefix
			}
		}
		prefix, known := prefixes[repository.Name]
		if !known {
			continue
		}
		pathLabel := prefix + "/" + listed.Name()
		if pathLabel == listed.Label {
			continue
		}
		if _, seen := found[pathLabel]; !seen {
			labels = append(labels, pathLabel)
		}
		found[pathLabel] = listed
	}
	return found, labels
}

// leftLabelReport says that OPENS, carrying LABEL, are left to OWNER, whose
// label it is. LABEL is OTHER's path-based label too, so the report gives the
// commands that relabel them for OTHER, in case they were meant for it.
func leftLabelReport(label string, opens []surface.Open, owner, other worktree.Worktree) string {
	var commands []string
	for _, open := range opens {
		commands = append(commands, "  "+open.Driver.RenameCommand(open.Surface, other.Label))
	}
	return fmt.Sprintf(
		"%s: left %s labelled %s to worktree %s at %s, whose label it is; if meant for worktree %s at %s, whose old path-based label it was, relabel by hand:\n%s",
		messages.Program, messages.Joined(surface.Counts(opens), "and"), label, owner.Label, worktree.DisplayPath(owner.Path),
		other.Label, worktree.DisplayPath(other.Path), strings.Join(commands, "\n"),
	)
}
