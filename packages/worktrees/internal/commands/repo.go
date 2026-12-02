package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"worktrees/internal/messages"
	"worktrees/internal/registry"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// AddRepository registers the repository PATH is in, or CWD is in when PATH
// is "", under NAME, by registerRepository's rules, and prints what
// happened. PATH may be the main checkout, one of its worktrees, or a folder
// inside either, relative to CWD or starting with ~. NAME, when "", defaults
// to the main checkout's folder name. Registering a repository already
// registered under NAME, or without NAME, says so and succeeds. It fails
// when the folder is missing or outside a jj repository, and when
// registerRepository refuses.
func AddRepository(path, name, cwd string, drivers []surface.Driver) error {
	folder := cwd
	if path != "" {
		folder = worktree.Within(cwd, path)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("no folder %s; give a folder in the repository to register", path)
	}
	checkout, err := worktree.MainCheckout(folder)
	if _, ok := errors.AsType[*worktree.RepositoryNotFoundError](err); ok {
		return fmt.Errorf("%s is not in a jj repository; run worktrees repo add inside the repository, or give its path", worktree.DisplayPath(folder))
	}
	if err != nil {
		return err
	}

	suggestedAdd := func(repositoryName string) string {
		add := "worktrees repo add --name " + repositoryName
		if path == "" {
			return add
		}
		return add + " " + messages.ShellQuote(checkout)
	}
	_, report, err := registerRepository(checkout, name, drivers, suggestedAdd, "")
	if err != nil {
		return err
	}
	fmt.Println(report)
	return nil
}

// registerRepository registers the main checkout CHECKOUT under
// REQUESTEDNAME, or under its folder name when REQUESTEDNAME is "", and
// returns the registered repository and a line saying what happened.
//
// Under the registry's lock, NEWWORKTREENAME, the name of a worktree new is
// about to create, is checked first when not "": a label
// <name>/NEWWORKTREENAME longer than one of DRIVERS' apps accepts is refused,
// measured with the name CHECKOUT is, or is to be, registered under. Then
// these rules apply in order:
//
//  1. A CHECKOUT already registered is returned as it is when REQUESTEDNAME
//     is "" or its name; another REQUESTEDNAME is refused.
//  2. A name breaking the NAME rule is refused.
//  3. A name registered for a folder that no longer exists is pointed at
//     CHECKOUT, keeping its position and other fields, so its labels stay.
//  4. A name registered for another repository is refused.
//  5. A name that would make the label of one of CHECKOUT's existing
//     worktrees longer than one of DRIVERS' apps accepts is refused, before
//     rule 3's move as before a new entry.
//
// Each refusal registers nothing. Those of rules 4 and 5, and of rule 2 for
// the folder name, suggest the command SUGGESTEDADD returns for a given
// repository name.
func registerRepository(
	checkout, requestedName string,
	drivers []surface.Driver,
	suggestedAdd func(string) string,
	newWorktreeName string,
) (worktree.Repository, string, error) {
	var registered worktree.Repository
	var report string
	err := registry.Editing(func(edit *registry.Edit) error {
		existing, isRegistered := worktree.RegisteredRepositoryAt(checkout, edit.Repositories())
		if isRegistered {
			if newWorktreeName != "" {
				if err := checkLabelFits(existing.Name, newWorktreeName, drivers); err != nil {
					return err
				}
			}
			if requestedName == "" || requestedName == existing.Name {
				registered = existing
				report = fmt.Sprintf("%s is already registered as %s", worktree.DisplayPath(checkout), existing.Name)
				return nil
			}
			return fmt.Errorf(
				"%s is already registered as %s; rename it with: worktrees repo rename %s %s",
				worktree.DisplayPath(checkout), existing.Name, existing.Name, messages.ShellQuote(requestedName),
			)
		}

		name := requestedName
		if name == "" {
			name = filepath.Base(checkout)
		}
		if newWorktreeName != "" {
			if err := checkLabelFits(name, newWorktreeName, drivers); err != nil {
				return err
			}
		}
		if !worktree.FollowsNameRule(name) {
			message := worktree.NameRuleError(name)
			if requestedName == "" {
				message += "; register it under another name with: " + suggestedAdd("NAME")
			}
			return errors.New(message)
		}

		taken, isTaken := repositoryNamed(name, edit.Repositories())
		if isTaken && isDir(taken.Checkout) {
			return fmt.Errorf(
				"%s already names the repository %s; register this one under another name with: %s",
				name, worktree.DisplayPath(taken.Checkout), suggestedAdd(filepath.Base(filepath.Dir(checkout))+"-"+filepath.Base(checkout)),
			)
		}
		worktrees, err := worktree.RepositoryWorktrees(worktree.Repository{
			Name:     name,
			Checkout: checkout,
		})
		if err != nil {
			return err
		}
		for _, existingWorktree := range worktrees {
			if breach, found := surface.FindLabelLimitBreach(existingWorktree.Label, drivers); found {
				return fmt.Errorf("%s; register the repository under a shorter name with: %s", breach, suggestedAdd("NAME"))
			}
		}

		if isTaken {
			moved, err := edit.Move(name, checkout)
			if err != nil {
				return err
			}
			registered = moved
			report = fmt.Sprintf("Moved %s from %s to %s", name, worktree.DisplayPath(taken.Checkout), worktree.DisplayPath(checkout))
			return nil
		}
		added, err := edit.Add(name, checkout)
		if err != nil {
			return err
		}
		registered = added
		report = fmt.Sprintf("Registered %s as %s, so its worktrees are managed", worktree.DisplayPath(checkout), name)
		return nil
	})
	return registered, report, err
}

func repositoryNamed(name string, repositories []worktree.Repository) (worktree.Repository, bool) {
	for _, repository := range repositories {
		if repository.Name == name {
			return repository, true
		}
	}
	return worktree.Repository{}, false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// RenameRepository renames REGISTERED repository OLD to NEW, then relabels
// every surface of its worktrees, in every app in DRIVERS. The registry entry
// keeps its position, path, and other fields; no folder moves. A surface
// labelled OLD/<worktree name> is relabelled NEW/<worktree name> in place,
// and one already labelled so is left as it is and counted with them. NEW
// equal to OLD changes nothing.
//
// It fails, changing nothing, when OLD is not registered, NEW breaks the
// NAME rule or names another repository, a worktree's new label is longer
// than one app accepts, the worktrees of OLD's existing folder cannot be
// listed, or an app cannot be listed or lists a surface without an ID. Herdr
// with no window open has no spaces. A repository whose folder is gone has
// no worktrees, so no app is asked.
//
// A surface that fails to relabel after the registry changed does not stop
// the others; the summary is printed, and the error returned gives each such
// surface's command to relabel it by hand. The registry rename stands.
func RenameRepository(old, new string, drivers []surface.Driver, registered []worktree.Repository) error {
	repository, found := repositoryNamed(old, registered)
	if !found {
		return fmt.Errorf("no repository is registered as %s; see the registered repositories with: worktrees repo list", old)
	}
	if !worktree.FollowsNameRule(new) {
		return errors.New(worktree.NameRuleError(new))
	}
	if new == old {
		fmt.Printf("Repository %s already has that name; nothing to rename\n", old)
		return nil
	}
	if taken, isTaken := repositoryNamed(new, registered); isTaken {
		return fmt.Errorf("%s already names the repository %s; choose another name", new, worktree.DisplayPath(taken.Checkout))
	}

	worktrees, err := repositoryWorktreesToRelabel(repository)
	if err != nil {
		return err
	}
	if len(worktrees) > 0 {
		// A label grows with its worktree's name, so the longest name breaks a
		// limit whenever any does.
		longest := worktrees[0]
		for _, candidate := range worktrees[1:] {
			if len(candidate.Name()) > len(longest.Name()) {
				longest = candidate
			}
		}
		if breach, found := surface.FindLabelLimitBreach(new+"/"+longest.Name(), drivers); found {
			return errors.New(repositoryNameLimitMessage(breach, longest))
		}
	}

	// Every app is listed, and its surfaces checked for IDs, before the
	// registry changes, so a refusal changes nothing.
	relabels, kept, err := surfacesToRelabel(drivers, worktrees, new)
	if err != nil {
		return err
	}

	err = registry.Editing(func(edit *registry.Edit) error {
		_, err := edit.Rename(old, new)
		return err
	})
	if err != nil {
		return err
	}
	done, failures := relabelSurfaces(relabels)

	// Listed app by app, so the summary names the apps in DRIVERS order.
	counted := slices.Clone(kept)
	for _, relabelled := range done {
		counted = append(counted, relabelled.open)
	}
	appOrder := func(open surface.Open) int {
		return slices.IndexFunc(drivers, func(driver surface.Driver) bool { return driver.AppID() == open.Driver.AppID() })
	}
	slices.SortStableFunc(counted, func(a, b surface.Open) int { return appOrder(a) - appOrder(b) })
	summary := fmt.Sprintf("Renamed repository %s to %s", old, new)
	if len(counted) > 0 {
		summary += ", with " + messages.Joined(surface.Counts(counted), "and")
	} else {
		summary += "; no session or space was renamed"
	}
	fmt.Println(summary)
	if len(failures) > 0 {
		return fmt.Errorf(
			"%s kept a label under %s/, which no worktree has now; rename %s by hand:\n%s",
			messages.Joined(surface.Counts(failedOpens(failures)), "and"), old, itOrThem(len(failures)), handRelabelLines(failures),
		)
	}
	return nil
}

// repositoryWorktreesToRelabel returns REPOSITORY's worktrees, none when its
// folder is gone, failing when the worktrees of its existing folder cannot be
// listed.
func repositoryWorktreesToRelabel(repository worktree.Repository) ([]worktree.Worktree, error) {
	worktrees, err := worktree.RepositoryWorktrees(repository)
	if err == nil {
		return worktrees, nil
	}
	if !isDir(repository.Checkout) {
		return nil, nil
	}
	return nil, fmt.Errorf(
		"could not list the worktrees of %s at %s: %s; nothing changed",
		repository.Name, worktree.DisplayPath(repository.Checkout), err,
	)
}

// surfacesToRelabel lists each of WORKTREES' surfaces to relabel for
// repository name NEW, and those already labelled for NEW, both app by app in
// DRIVERS order. It fails when an app cannot be listed or lists a surface
// without an ID. With no worktrees, no app is asked.
func surfacesToRelabel(drivers []surface.Driver, worktrees []worktree.Worktree, new string) ([]relabel, []surface.Open, error) {
	var relabels []relabel
	var kept []surface.Open
	if len(worktrees) == 0 {
		return relabels, kept, nil
	}
	asked := slices.Clone(worktrees)
	renamed := make([]worktree.Worktree, len(worktrees))
	for index, original := range worktrees {
		renamed[index] = worktree.Worktree{
			Label: new + "/" + original.Name(),
			Path:  original.Path,
		}
		asked = append(asked, renamed[index])
	}
	for _, driver := range drivers {
		found, err := driver.SurfacesOf(asked)
		if err != nil {
			return nil, nil, err
		}
		if err := checkSurfaceIDs(driver, found); err != nil {
			return nil, nil, err
		}
		for index, original := range worktrees {
			for _, listed := range surface.Labelled(found, original.Label) {
				relabels = append(relabels, relabel{
					open: surface.Open{
						Driver:  driver,
						Surface: listed,
					},
					label: renamed[index].Label,
				})
			}
			for _, listed := range surface.Labelled(found, renamed[index].Label) {
				kept = append(kept, surface.Open{
					Driver:  driver,
					Surface: listed,
				})
			}
		}
	}
	return relabels, kept, nil
}

// repositoryNameLimitMessage says that a repository name makes BREACH's
// label, WORKTREE's under the new name, too long, and how long the name may
// be in UTF-8 bytes. When WORKTREE's own name fills the limit, no repository
// name fits, and the message says to rename the worktree first instead.
func repositoryNameLimitMessage(breach surface.LabelLimitBreach, limited worktree.Worktree) string {
	room := breach.MaxLabelBytes - len("/"+limited.Name())
	if room < 1 {
		return fmt.Sprintf(
			"%s, and /%s alone leaves no room for a repository name; rename the worktree first with: worktrees rename %s NEW",
			breach, limited.Name(), limited.Label,
		)
	}
	return fmt.Sprintf("%s, so give the repository a name of at most %d bytes", breach, room)
}

// RemoveRepository unregisters the REGISTERED repository REFERENCE names, or
// the one CWD is in when REFERENCE is "", leaving its worktrees and their
// surfaces as they are. REFERENCE is a registered name, tried first, or a
// registered main checkout as repo list prints it, which need not exist any
// more, or a folder in a registered repository. The worktrees the repository
// still has are listed, with the surfaces each is open in, since they then
// disappear from every other command, followed by the command that manages
// them again under the same labels. It fails when the repository is not
// registered.
func RemoveRepository(reference, cwd string, drivers []surface.Driver, registered []worktree.Repository) error {
	repository, err := registeredRepository(reference, cwd, registered)
	if err != nil {
		return err
	}
	// A checkout that is gone, or no longer a repository, has no worktrees to
	// list.
	worktrees, _ := worktree.RepositoryWorktrees(repository)
	opens := surface.ByLabel(drivers, worktrees)

	err = registry.Editing(func(edit *registry.Edit) error {
		if _, found := repositoryNamed(repository.Name, edit.Repositories()); found {
			edit.Remove(repository.Name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("Unregistered %s\n", worktree.DisplayPath(repository.Checkout))
	if len(worktrees) == 0 {
		return nil
	}

	if len(worktrees) == 1 {
		fmt.Println("Its worktree is no longer managed; it stays on disk with its work:")
	} else {
		fmt.Printf("Its %d worktrees are no longer managed; they stay on disk with their work:\n", len(worktrees))
	}
	for _, unmanaged := range worktrees {
		openIn := opens[unmanaged.Label]
		line := fmt.Sprintf("  %s  %s", unmanaged.Label, unmanaged.Path)
		if len(openIn) > 0 {
			var places []string
			for _, count := range surface.PerApp(openIn) {
				places = append(places, messages.CountedNoun(count.Count, count.Driver.AppName()+" "+count.Driver.SurfaceNoun()))
			}
			verb := "stay"
			if len(openIn) == 1 {
				verb = "stays"
			}
			line += fmt.Sprintf("  (open in %s, which %s open)", strings.Join(places, " and "), verb)
		}
		fmt.Println(line)
	}
	fmt.Printf(
		"To manage %s again, run: worktrees repo add --name %s %s\n",
		itOrThem(len(worktrees)), messages.ShellQuote(repository.Name), messages.ShellQuote(repository.Checkout),
	)
	return nil
}

// registeredRepository returns the REGISTERED repository REFERENCE names, or
// the one CWD is in when REFERENCE is "". A registered name is tried first;
// otherwise REFERENCE is a path, relative to CWD or starting with ~.
func registeredRepository(reference, cwd string, registered []worktree.Repository) (worktree.Repository, error) {
	if reference != "" {
		if named, found := repositoryNamed(reference, registered); found {
			return named, nil
		}
	}

	var target string
	if reference == "" {
		checkout, err := worktree.MainCheckout(cwd)
		if _, ok := errors.AsType[*worktree.RepositoryNotFoundError](err); ok {
			return worktree.Repository{}, errors.New("not in a jj repository; give the name of a registered repository, as worktrees repo list prints it")
		}
		if err != nil {
			return worktree.Repository{}, err
		}
		target = checkout
	} else {
		target = worktree.Within(cwd, reference)
	}

	candidates := []string{target}
	if reference != "" && isDir(target) {
		// A folder inside the repository, such as one of its worktrees, names
		// its main checkout.
		if checkout, err := worktree.MainCheckout(target); err == nil {
			candidates = append(candidates, checkout)
		} else if _, ok := errors.AsType[*worktree.RepositoryNotFoundError](err); !ok {
			return worktree.Repository{}, err
		}
	}
	for _, candidate := range candidates {
		if repository, found := worktree.RegisteredRepositoryAt(candidate, registered); found {
			return repository, nil
		}
	}
	if _, err := os.Stat(target); err != nil && reference != "" && !strings.Contains(reference, "/") {
		return worktree.Repository{}, fmt.Errorf("no repository is registered as %s; see the registered repositories with: worktrees repo list", reference)
	}
	return worktree.Repository{}, fmt.Errorf("%s is not registered; see the registered repositories with: worktrees repo list", worktree.DisplayPath(target))
}

// ListRepositories prints each REGISTERED repository's name and main
// checkout, with ~ expanded, in aligned columns; with NAMESONLY, only the
// names, one per line, for scripts. stderr says when there are none.
func ListRepositories(registered []worktree.Repository, namesOnly bool) {
	if len(registered) == 0 {
		fmt.Fprintln(os.Stderr, "No repositories registered; register one with: worktrees repo add")
		return
	}
	width := 0
	for _, repository := range registered {
		width = max(width, utf8.RuneCountInString(repository.Name))
	}
	for _, repository := range registered {
		if namesOnly {
			fmt.Println(repository.Name)
			continue
		}
		padding := strings.Repeat(" ", width-utf8.RuneCountInString(repository.Name))
		fmt.Printf("%s%s  %s\n", repository.Name, padding, repository.Checkout)
	}
}
