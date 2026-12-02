package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"worktrees/internal/listing"
	"worktrees/internal/messages"
	"worktrees/internal/processes"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// New creates worktree NAME of the repository CWD is in, on BASE, as
// worktree.Create does, and returns it. A repository not in REGISTERED is
// registered first under its folder name, by registerRepository's rules,
// saying so on stderr, so the new worktree is managed. It fails, before
// registering or creating anything, when CWD is outside a jj repository or
// the worktree's label is longer than one of DRIVERS' apps accepts; when
// registering refuses, creating nothing; and when creating refuses.
func New(name, base, cwd string, drivers []surface.Driver, registered []worktree.Repository) (worktree.Worktree, error) {
	if err := worktree.CheckName(name); err != nil {
		return worktree.Worktree{}, err
	}
	checkout, err := worktree.MainCheckout(cwd)
	if notFound, ok := errors.AsType[*worktree.RepositoryNotFoundError](err); ok {
		return worktree.Worktree{}, fmt.Errorf("%s; run worktrees new inside the repository the worktree belongs to", notFound)
	}
	if err != nil {
		return worktree.Worktree{}, err
	}

	repository, isRegistered := worktree.RegisteredRepositoryAt(checkout, registered)
	if isRegistered {
		if err := checkLabelFits(repository.Name, name, drivers); err != nil {
			return worktree.Worktree{}, err
		}
	} else {
		// new takes no --name, so a refusal's repo add command is followed by
		// this new again.
		suggestedAdd := func(repositoryName string) string {
			return fmt.Sprintf("worktrees repo add --name %s; then run: worktrees new %s", repositoryName, messages.ShellQuote(name))
		}
		var report string
		repository, report, err = registerRepository(checkout, "", drivers, suggestedAdd, name)
		if err != nil {
			return worktree.Worktree{}, err
		}
		fmt.Fprintln(os.Stderr, report)
	}
	return worktree.Create(name, base, cwd, repository)
}

// Open shows WORKTREE in each of APPS, creating a surface there where it has
// none. Where WORKTREE has several surfaces in an app, the first the app
// lists is shown. Showing selects the surface in the app's window on this
// machine; it never brings the app to the front. Every app is listed before
// any surface is created, and it fails, creating nothing, when WORKTREE's
// label is longer than an app it would create a surface in accepts.
func Open(shown worktree.Worktree, apps []surface.Driver) error {
	type listed struct {
		driver   surface.Driver
		surfaces []surface.Surface
	}
	var listings []listed
	var creating []surface.Driver
	for _, driver := range apps {
		found, err := driver.SurfacesOf([]worktree.Worktree{shown})
		if err != nil {
			return err
		}
		listings = append(listings, listed{
			driver:   driver,
			surfaces: found,
		})
		if len(found) == 0 {
			creating = append(creating, driver)
		}
	}
	if breach, found := surface.FindLabelLimitBreach(shown.Label, creating); found {
		return errors.New(labelLimitMessage(breach, shown.RepositoryName(), shown.Label))
	}

	for _, app := range listings {
		var target surface.Surface
		if len(app.surfaces) > 0 {
			target = app.surfaces[0]
		} else {
			created, err := app.driver.Create(shown)
			if err != nil {
				return err
			}
			target = created
			fmt.Fprintf(os.Stderr, "Created %s %s %s\n", app.driver.AppName(), app.driver.SurfaceNoun(), shown.Label)
		}

		isShown, err := app.driver.Focus(target)
		if err != nil {
			return err
		}
		if !isShown {
			fmt.Fprintf(os.Stderr, "No %s app on this machine to show %s %s in\n", app.driver.AppName(), app.driver.SurfaceNoun(), shown.Label)
		}
	}
	return nil
}

// Rename renames WORKTREE to REPO/NAME: its jj workspace, then every surface
// it is open in, in every app in DRIVERS. NAME has passed worktree.CheckName.
// The folder keeps its path and name. A new label longer than one app
// accepts is refused first, even when NAME is WORKTREE's own name; otherwise
// NAME equal to WORKTREE's name changes nothing. Before anything changes,
// NAME is checked against the workspaces of WORKTREE's repository, as new
// checks it, and every app's surfaces are listed, so a refusal or an app
// that cannot be read leaves no surface under a label nothing matches. A
// surface already labelled REPO/NAME is left as it is and belongs to the
// worktree from then on.
//
// A surface that fails to rename after jj renamed the workspace does not stop
// the others; the summary is printed, and the error returned gives each such
// surface's command to rename it by hand. The jj rename stands.
func Rename(renamed worktree.Worktree, name string, drivers []surface.Driver) error {
	if err := checkLabelFits(renamed.RepositoryName(), name, drivers); err != nil {
		return err
	}
	if name == renamed.Name() {
		fmt.Printf("%s already has that name; nothing to rename\n", renamed.Label)
		return nil
	}
	checkout, err := worktree.MainCheckout(renamed.Path)
	if err != nil {
		return err
	}
	repository := worktree.Repository{
		Name:     renamed.RepositoryName(),
		Checkout: checkout,
	}
	if err := worktree.CheckNameUnused(name, renamed.Path, repository); err != nil {
		return err
	}

	newLabel := renamed.RepositoryName() + "/" + name
	var toRename, adopted []surface.Open
	for _, driver := range drivers {
		found, err := driver.SurfacesOf([]worktree.Worktree{
			renamed,
			{
				Label: newLabel,
				Path:  renamed.Path,
			},
		})
		if err != nil {
			return err
		}
		if err := checkSurfaceIDs(driver, found); err != nil {
			return err
		}
		for _, listed := range surface.Labelled(found, renamed.Label) {
			toRename = append(toRename, surface.Open{
				Driver:  driver,
				Surface: listed,
			})
		}
		for _, listed := range surface.Labelled(found, newLabel) {
			adopted = append(adopted, surface.Open{
				Driver:  driver,
				Surface: listed,
			})
		}
	}

	result, err := worktree.RenameWorkspace(renamed, name)
	if err != nil {
		return err
	}
	var relabels []relabel
	for _, open := range toRename {
		relabels = append(relabels, relabel{
			open:  open,
			label: result.Label,
		})
	}
	done, failures := relabelSurfaces(relabels)

	fmt.Println(renameSummary(renamed, result, done, adopted))
	if len(failures) > 0 {
		return fmt.Errorf(
			"%s kept the label %s, which no worktree has now; rename %s by hand:\n%s",
			messages.Joined(surface.Counts(failedOpens(failures)), "and"), renamed.Label, itOrThem(len(failures)), handRelabelLines(failures),
		)
	}
	return nil
}

// renameSummary says that WORKTREE became RENAMED, listing the surfaces
// renamed (DONE) and those already labelled for it (ADOPTED).
func renameSummary(original, renamed worktree.Worktree, done []relabel, adopted []surface.Open) string {
	summary := fmt.Sprintf("Renamed %s to %s", original.Label, renamed.Label)
	var doneOpens []surface.Open
	for _, relabelled := range done {
		doneOpens = append(doneOpens, relabelled.open)
	}
	if len(doneOpens) > 0 {
		summary += ", with " + messages.Joined(surface.Counts(doneOpens), "and")
	} else {
		summary += "; no session or space was renamed"
	}
	if len(adopted) > 0 {
		verb := "belong"
		if len(adopted) == 1 {
			verb = "belongs"
		}
		summary += fmt.Sprintf("; %s already named %s now %s to it", messages.Joined(surface.Counts(adopted), "and"), renamed.Label, verb)
	}
	return fmt.Sprintf("%s; its folder stays %s", summary, worktree.DisplayPath(original.Path))
}

// ListReferences prints listing.References' WORKTREE arguments, one per line,
// for scripts.
func ListReferences(cwd string, registered []worktree.Repository) {
	for _, reference := range listing.References(cwd, registered) {
		fmt.Println(reference)
	}
}

// List prints every REGISTERED repository's worktrees as a table, or as JSON
// with ASJSON. The JSON is an array of objects, each with its label, path,
// state, task, error, and open: where it is open, as the app's key and its
// ID for the surface, empty when it is open nowhere. When CWD is in a
// repository that is not registered, stderr says so.
func List(drivers []surface.Driver, cwd string, registered []worktree.Repository, asJSON bool) {
	rows := listing.CollectRows(drivers, listing.RegisteredInventory(registered).Worktrees)
	listing.NoteIfUnregistered(cwd, registered)
	if asJSON {
		records := []rowRecord{}
		for _, row := range rows {
			records = append(records, newRowRecord(row))
		}
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		// Records of strings always encode, and a failed write to stdout has
		// nowhere to be reported.
		_ = encoder.Encode(records)
		return
	}

	if len(rows) == 0 {
		fmt.Fprintln(os.Stderr, "No worktrees; create one with: worktrees new NAME")
		return
	}
	for _, line := range listing.Table(rows) {
		fmt.Println(line)
	}
}

// rowRecord is one worktree in list --json: its label, path, state, and
// task, the reason it is unreadable (null otherwise), and where it is open.
type rowRecord struct {
	Label string       `json:"label"`
	Path  string       `json:"path"`
	State string       `json:"state"`
	Task  string       `json:"task"`
	Error *string      `json:"error"`
	Open  []openRecord `json:"open"`
}

// openRecord is one surface a worktree is open in: the app's ID, such as
// rex, and the app's ID for the surface.
type openRecord struct {
	App string `json:"app"`
	ID  string `json:"id"`
}

func newRowRecord(row listing.Row) rowRecord {
	var task string
	var reason *string
	switch state := row.State.(type) {
	case listing.Free:
		task = state.Task
	case listing.Busy:
		task = state.Task
	case listing.Unreadable:
		reason = &state.Reason
	}
	open := []openRecord{}
	for _, entry := range row.Surfaces {
		open = append(open, openRecord{
			App: entry.Driver.AppID(),
			ID:  entry.Surface.ID,
		})
	}
	return rowRecord{
		Label: row.Worktree.Label,
		Path:  row.Worktree.Path,
		State: listing.StateName(row.State),
		Task:  task,
		Error: reason,
		Open:  open,
	}
}

// Reset moves WORKTREE's working copy to a new empty change on trunk(). It
// refuses while the worktree has unsaved work: any revision between trunk()
// and the working copy that no bookmark keeps, other than an empty,
// undescribed working copy; uncommitted edits count, since reading the
// worktree snapshots them. Bookmarked revisions stay in the repository. The
// worktree's surfaces are left alone.
func Reset(reset worktree.Worktree, dryRun bool) error {
	status, err := worktree.ReadStatus(reset)
	if err != nil {
		return err
	}
	if unsaved := status.Unsaved(); len(unsaved) > 0 {
		return refusal("reset", reset, []string{unsavedWorkBlocker(reset, unsaved)})
	}

	fmt.Printf("Reset %s: move its working copy to a new change on %s\n", reset.Label, worktree.Trunk)
	if dryRun {
		fmt.Println("Dry run; nothing changed.")
		return nil
	}
	return worktree.StartOnTrunk(reset)
}

// Close closes every surface WORKTREE is open in, in every app in DRIVERS,
// ending their programs. The folder is left alone. A worktree open nowhere is
// already closed: that is reported, and is no failure. Every surface is
// listed before any closes, and one holding this process closes last, so the
// list is seen and the other surfaces close even when close runs inside one
// of them.
func Close(closed worktree.Worktree, drivers []surface.Driver, dryRun bool) error {
	opens, err := surface.OpenSurfaces(closed, drivers)
	if err != nil {
		return err
	}
	if len(opens) == 0 {
		var apps []string
		for _, driver := range drivers {
			apps = append(apps, driver.AppName())
		}
		fmt.Fprintf(os.Stderr, "%s is not open in %s; nothing to close\n", closed.Label, strings.Join(apps, " or "))
		return nil
	}

	holdsCaller := map[surface.Open]bool{}
	for _, open := range opens {
		holds, err := open.Driver.HoldsCaller(open.Surface)
		if err != nil {
			return err
		}
		holdsCaller[open] = holds
	}
	slices.SortStableFunc(opens, func(a, b surface.Open) int {
		switch {
		case holdsCaller[a] == holdsCaller[b]:
			return 0
		case holdsCaller[a]:
			return 1
		default:
			return -1
		}
	})
	for _, open := range opens {
		description, err := open.Driver.Describe(open.Surface)
		if err != nil {
			return err
		}
		fmt.Println("Close " + description)
	}
	if dryRun {
		fmt.Println("Dry run; nothing changed.")
		return nil
	}
	for _, open := range opens {
		if err := open.Driver.Close(open.Surface); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes WORKTREE's checkout, refusing while it is in use or has
// unsaved work. It is in use while it is open in any app's surface or
// programs run in it; programs are those processes.WorkingIn finds, which
// also catches apps with no driver. When the programs cannot be listed,
// nothing is deleted. Unsaved work is as Reset defines it. Every reason to
// refuse is reported at once, each with the commands that clear it. The
// worktree's revisions stay in the repository; ignored files in its checkout,
// such as build output, are deleted with it. When CWD is inside the
// checkout, the caller is told to leave the deleted directory.
func Remove(removed worktree.Worktree, drivers []surface.Driver, cwd string, dryRun bool) error {
	var blockers []string
	opens, err := surface.OpenSurfaces(removed, drivers)
	if err != nil {
		return err
	}
	if len(opens) > 0 {
		var places []string
		for _, count := range surface.PerApp(opens) {
			places = append(places, messages.CountedNoun(count.Count, count.Driver.AppName()+" "+count.Driver.SurfaceNoun()))
		}
		blockers = append(blockers, fmt.Sprintf(
			"it is open in %s; close %s with: worktrees close %s",
			strings.Join(places, " and "), itOrThem(len(opens)), removed.Label,
		))
	}
	running, err := processes.WorkingIn(removed.Path)
	if err != nil {
		return err
	}
	if len(running) > 0 {
		blockers = append(blockers, processesBlocker(running))
	}
	status, err := worktree.ReadStatus(removed)
	if err != nil {
		return err
	}
	if unsaved := status.Unsaved(); len(unsaved) > 0 {
		blockers = append(blockers, unsavedWorkBlocker(removed, unsaved))
	}
	if len(blockers) > 0 {
		return refusal("remove", removed, blockers)
	}

	plan := fmt.Sprintf("Remove %s: delete its folder %s; its revisions stay in the repository", removed.Label, removed.Path)
	if dryRun {
		if err := worktree.DeleteCheckout(removed, true); err != nil {
			return err
		}
		fmt.Println(plan)
		fmt.Println("Dry run; nothing changed.")
		return nil
	}

	fmt.Println(plan)
	checkout := worktree.RealPath(removed.Path)
	if err := worktree.DeleteCheckout(removed, false); err != nil {
		return err
	}
	if worktree.IsInside(cwd, checkout) {
		fmt.Fprintf(os.Stderr, "This shell's directory was inside %s, which is gone; cd elsewhere\n", removed.Path)
	}
	return nil
}
