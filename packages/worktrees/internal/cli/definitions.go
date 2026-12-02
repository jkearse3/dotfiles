package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"worktrees/internal/commands"
	"worktrees/internal/listing"
	"worktrees/internal/messages"
	"worktrees/internal/picker"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// givenOrPicked returns the worktree COMMAND's WORKTREE argument, REFERENCE,
// names when ISGIVEN, else one picked in fzf, and whether there is one: the
// picker closing without a pick means the command does nothing. The worktree
// is one of a REGISTERED repository.
func (a *app) givenOrPicked(command *cobra.Command, reference string, isGiven bool, registered []worktree.Repository) (worktree.Worktree, bool, error) {
	inventory := listing.RegisteredInventory(registered)
	if isGiven {
		resolved, err := worktree.Resolve(reference, a.cwd, inventory, registered)
		return resolved, err == nil, err
	}
	picked, isPicked, err := picker.Pick(a.drivers, a.cwd, inventory, registered, command.Name())
	if unavailable, ok := errors.AsType[*picker.UnavailableError](err); ok {
		// Without fzf the command still works given a WORKTREE, so say so.
		return worktree.Worktree{}, false, &usageError{
			command: command,
			message: unavailable.Error() + "; give a WORKTREE instead",
		}
	}
	return picked, isPicked, err
}

// chosenApps returns the drivers for the apps --app named, APPIDS, in the
// drivers' order.
func (a *app) chosenApps(appIDs []string) []surface.Driver {
	var chosen []surface.Driver
	for _, driver := range a.drivers {
		for _, appID := range appIDs {
			if driver.AppID() == appID {
				chosen = append(chosen, driver)
				break
			}
		}
	}
	return chosen
}

// callerApp returns the driver for the terminal app this process runs in,
// which open acts in without --app. It fails, naming the --app values, when
// it runs in none of them or in more than one.
func (a *app) callerApp() (surface.Driver, error) {
	var hosts []surface.Driver
	var appIDs, appNames, hostNames []string
	for _, driver := range a.drivers {
		appIDs = append(appIDs, driver.AppID())
		appNames = append(appNames, driver.AppName())
		if driver.HostsCaller() {
			hosts = append(hosts, driver)
			hostNames = append(hostNames, driver.AppName())
		}
	}
	choices := strings.Join(appIDs, ", ")
	switch len(hosts) {
	case 1:
		return hosts[0], nil
	case 0:
		return nil, fmt.Errorf("not running in %s; choose an app with --app (%s)", messages.Joined(appNames, "or"), choices)
	default:
		return nil, fmt.Errorf("running in both %s; choose one with --app (%s)", strings.Join(hostNames, " and "), choices)
	}
}

// appFlag adds --app to COMMAND, collecting the app IDs it names into
// APPIDS, and completes its values with the apps' names. HELP names the
// flag's value `APP`, in back quotes, for help to show it as --app APP.
func (a *app) appFlag(command *cobra.Command, appIDs *[]string, choices []string, help string) {
	command.Flags().Var(&choicesValue{values: appIDs, choices: choices}, "app", help)
	_ = command.RegisterFlagCompletionFunc("app", func(_ *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		var completions []cobra.Completion
		for _, driver := range a.drivers {
			if strings.HasPrefix(driver.AppID(), toComplete) {
				completions = append(completions, cobra.CompletionWithDesc(driver.AppID(), driver.AppName()))
			}
		}
		return completions, cobra.ShellCompDirectiveNoFileComp
	})
}

// worktreeCommand returns the RunE of a command whose only positional
// argument is an optional WORKTREE: it loads the registry, finds or picks
// the worktree, and runs ACT on it.
func (a *app) worktreeCommand(act func(command *cobra.Command, target worktree.Worktree) error) func(*cobra.Command, []string) error {
	return func(command *cobra.Command, args []string) error {
		repositories, err := registered()
		if err != nil {
			return err
		}
		var reference string
		isGiven := len(args) > 0
		if isGiven {
			reference = args[0]
		}
		target, found, err := a.givenOrPicked(command, reference, isGiven, repositories)
		if err != nil || !found {
			return err
		}
		return act(command, target)
	}
}

func (a *app) defineOpen(root *cobra.Command, worktreeArgument argument, apps string, appSurfaces, appIDs []string, appChoices string) {
	var chosen []string
	command := a.define(root, &cobra.Command{
		Use:   "open",
		Short: fmt.Sprintf("show a worktree in %s, creating its %s there if needed", apps, messages.Joined(appSurfaces, "or")),
	}, "", []argument{worktreeArgument})
	a.appFlag(command, &chosen, appIDs, fmt.Sprintf("show it in `APP`; repeat for several (default: the app this runs in; %s)", appChoices))
	command.RunE = a.worktreeCommand(func(_ *cobra.Command, target worktree.Worktree) error {
		shownIn := a.chosenApps(chosen)
		if len(chosen) == 0 {
			caller, err := a.callerApp()
			if err != nil {
				return err
			}
			shownIn = []surface.Driver{caller}
		}
		if err := commands.Open(target, shownIn); err != nil {
			return err
		}
		fmt.Println(target.Path)
		return nil
	})
}

func (a *app) defineRename(root *cobra.Command, worktreeHelp string, appSurfaces []string) {
	renameHelp := fmt.Sprintf(
		"rename a worktree and every %s it is open in; its folder keeps its path and its name",
		messages.Joined(appSurfaces, "and"),
	)
	arguments := []argument{
		{
			name:       "OLD",
			help:       worktreeHelp,
			isOptional: true,
			complete:   completeWorktrees,
		},
		{
			name: "NEW",
			help: "its new name, one path component that does not start with -; the repository stays the same",
		},
	}
	command := a.define(root, &cobra.Command{
		Use:   "rename",
		Short: renameHelp,
	}, strings.ToUpper(renameHelp[:1])+renameHelp[1:]+".", arguments)
	command.RunE = func(command *cobra.Command, args []string) error {
		values := argumentValues(arguments, args)
		repositories, err := registered()
		if err != nil {
			return err
		}
		// NEW is checked before the picker opens, so a bad NEW never asks for a
		// worktree.
		if err := worktree.CheckName(values["NEW"]); err != nil {
			return err
		}
		old, isGiven := values["OLD"]
		target, found, err := a.givenOrPicked(command, old, isGiven, repositories)
		if err != nil || !found {
			return err
		}
		return commands.Rename(target, values["NEW"], a.drivers)
	}
}

func (a *app) defineList(root *cobra.Command, appSurfaces []string) {
	var asJSON, namesOnly bool
	command := a.define(root, &cobra.Command{
		Use:   "list",
		Short: "list every registered repository's worktrees with their state, where they are open, and their task",
		Args: func(command *cobra.Command, args []string) error {
			// Given at all, even as --json=false, as cobra's flag group check
			// that follows would count them.
			if command.Flags().Changed("json") && command.Flags().Changed("names") {
				return &usageError{
					command: command,
					message: "--json and --names cannot be used together",
				}
			}
			return checkArguments(command, nil, args)
		},
	}, "", nil)
	command.Flags().BoolVar(&asJSON, "json", false, fmt.Sprintf(
		`print a JSON array instead of a table; each worktree's "open" lists an {"app", "id"} object per %s it is open in, [] when none`,
		messages.Joined(appSurfaces, "or"),
	))
	command.Flags().BoolVar(&namesOnly, "names", false,
		"print only the WORKTREE arguments open, rename, reset, close, and remove accept, one per line, without reading worktree state or the app")
	// Completion then offers neither once the other is given.
	command.MarkFlagsMutuallyExclusive("json", "names")
	command.RunE = func(*cobra.Command, []string) error {
		repositories, err := registered()
		if err != nil {
			return err
		}
		if namesOnly {
			commands.ListReferences(a.cwd, repositories)
			return nil
		}
		commands.List(a.drivers, a.cwd, repositories, asJSON)
		return nil
	}
}

func (a *app) defineReset(root *cobra.Command, worktreeArgument argument, pluralAppSurfaces string) {
	var dryRun bool
	command := a.define(root, &cobra.Command{
		Use:   "reset",
		Short: fmt.Sprintf("move a worktree without unsaved work onto a new change on trunk(); its %s stay", pluralAppSurfaces),
	}, "", []argument{worktreeArgument})
	command.Flags().BoolVar(&dryRun, "dry-run", false, "say what reset would do, and do nothing")
	command.RunE = a.worktreeCommand(func(_ *cobra.Command, target worktree.Worktree) error {
		return commands.Reset(target, dryRun)
	})
}

func (a *app) defineClose(root *cobra.Command, worktreeArgument argument, appSurfaces, appIDs []string, appChoices string) {
	var chosen []string
	var dryRun bool
	var surfaceNouns []string
	for _, driver := range a.drivers {
		surfaceNouns = append(surfaceNouns, driver.SurfaceNoun()+"s")
	}
	command := a.define(root, &cobra.Command{
		Use:   "close",
		Short: fmt.Sprintf("close every %s a worktree is open in; its work stays", messages.Joined(appSurfaces, "and")),
	}, "", []argument{worktreeArgument})
	a.appFlag(command, &chosen, appIDs, fmt.Sprintf(
		"close only `APP`'s %s; repeat for several (default: every app; %s)",
		messages.Joined(surfaceNouns, "or"), appChoices,
	))
	command.Flags().BoolVar(&dryRun, "dry-run", false, "say what close would close, and do nothing")
	command.RunE = a.worktreeCommand(func(_ *cobra.Command, target worktree.Worktree) error {
		closedIn := a.drivers
		if len(chosen) > 0 {
			closedIn = a.chosenApps(chosen)
		}
		return commands.Close(target, closedIn, dryRun)
	})
}

func (a *app) defineRemove(root *cobra.Command, worktreeArgument argument, apps string) {
	var dryRun bool
	command := a.define(root, &cobra.Command{
		Use: "remove",
		Short: fmt.Sprintf(
			"delete a worktree's folder; refuses while it is open in %s, programs run in it, or it has unsaved work", apps,
		),
	}, "", []argument{worktreeArgument})
	command.Flags().BoolVar(&dryRun, "dry-run", false, "check that remove would succeed and say what it would delete")
	command.RunE = a.worktreeCommand(func(_ *cobra.Command, target worktree.Worktree) error {
		return commands.Remove(target, a.drivers, a.cwd, dryRun)
	})
}

func (a *app) defineRepo(root *cobra.Command, appSurfaces []string, pluralAppSurfaces string) {
	repo := a.define(root, &cobra.Command{
		Use:   "repo",
		Short: "register, rename, unregister, or list the repositories whose worktrees are managed, or convert the old registry",
		Args:  unknownCommand,
		RunE:  showHelp,
		// As on the root, see rootCommand.
		SuggestionsMinimumDistance: 2,
	}, "", nil)

	a.defineRepoAdd(repo)
	a.defineRepoRename(repo, pluralAppSurfaces)
	a.defineRepoRemove(repo, pluralAppSurfaces)
	a.defineRepoList(repo)
	a.defineRepoMigrate(repo, appSurfaces)
}

func (a *app) defineRepoAdd(repo *cobra.Command) {
	var name string
	addHelp := "register a repository under a name, so its worktrees are managed"
	arguments := []argument{{
		name:       "PATH",
		help:       "its main checkout, one of its worktrees, or a folder inside either (default: the current directory)",
		isOptional: true,
		complete:   completeDirectories,
	}}
	command := a.define(repo, &cobra.Command{
		Use:   "add",
		Short: addHelp,
	}, strings.ToUpper(addHelp[:1])+addHelp[1:]+"; its worktrees are labelled NAME/<worktree name>. "+
		"When NAME is registered for a folder that no longer exists, that entry moves to this repository, "+
		"keeping its name, its labels, and its other fields; jj's and Git's links between the checkouts are not repaired.",
		arguments)
	command.Flags().StringVar(&name, "name", "",
		"register it under `NAME`, one path component that does not start with - "+
			"(default: its main checkout's folder name); a NAME whose folder no longer exists moves to it")
	_ = command.RegisterFlagCompletionFunc("name", cobra.NoFileCompletions)
	command.RunE = func(_ *cobra.Command, args []string) error {
		if _, err := registered(); err != nil {
			return err
		}
		return commands.AddRepository(argumentValues(arguments, args)["PATH"], name, a.cwd, a.drivers)
	}
}

func (a *app) defineRepoRename(repo *cobra.Command, pluralAppSurfaces string) {
	renameHelp := "rename a registered repository and relabel its worktrees' " + pluralAppSurfaces
	arguments := []argument{
		{
			name:     "OLD",
			help:     "the repository's registered name, as worktrees repo list --names prints it",
			complete: completeRepositories,
		},
		{
			name: "NEW",
			help: "its new name, one path component that does not start with -",
		},
	}
	command := a.define(repo, &cobra.Command{
		Use:   "rename",
		Short: renameHelp,
	}, strings.ToUpper(renameHelp[:1])+renameHelp[1:]+" from OLD/<worktree name> to NEW/<worktree name>, "+
		"in place. The registry entry keeps its place, its path, and its other fields; no folder moves.",
		arguments)
	command.RunE = func(_ *cobra.Command, args []string) error {
		values := argumentValues(arguments, args)
		repositories, err := registered()
		if err != nil {
			return err
		}
		return commands.RenameRepository(values["OLD"], values["NEW"], a.drivers, repositories)
	}
}

func (a *app) defineRepoRemove(repo *cobra.Command, pluralAppSurfaces string) {
	arguments := []argument{{
		name:       "REPOSITORY",
		help:       "its name, its main checkout as repo list prints it, or a folder in the repository (default: the current directory)",
		isOptional: true,
		complete:   completeRepositories,
	}}
	command := a.define(repo, &cobra.Command{
		Use:   "remove",
		Short: fmt.Sprintf("unregister a repository; its worktrees and their %s stay, unmanaged", pluralAppSurfaces),
	}, "", arguments)
	command.RunE = func(_ *cobra.Command, args []string) error {
		repositories, err := registered()
		if err != nil {
			return err
		}
		return commands.RemoveRepository(argumentValues(arguments, args)["REPOSITORY"], a.cwd, a.drivers, repositories)
	}
}

func (a *app) defineRepoList(repo *cobra.Command) {
	var namesOnly bool
	command := a.define(repo, &cobra.Command{
		Use:   "list",
		Short: "print each registered repository's name and main checkout",
	}, "", nil)
	command.Flags().BoolVar(&namesOnly, "names", false, "print only the names, one per line")
	command.RunE = func(*cobra.Command, []string) error {
		repositories, err := registered()
		if err != nil {
			return err
		}
		commands.ListRepositories(repositories, namesOnly)
		return nil
	}
}

func (a *app) defineRepoMigrate(repo *cobra.Command, appSurfaces []string) {
	var dryRun bool
	migrateHelp := "convert the old registry to repositories.json, and relabel sessions and spaces from path-based labels " +
		"to repository names"
	command := a.define(repo, &cobra.Command{
		Use:   "migrate",
		Short: migrateHelp,
	}, strings.ToUpper(migrateHelp[:1])+migrateHelp[1:]+". While repositories.json does not exist, the old "+
		"registry's repositories are registered in order, each named after its folder, or "+
		"<parent folder>-<folder> when an earlier one took that name; the old file is left as it is and no "+
		"longer read. Then every "+messages.Joined(appSurfaces, "and")+
		" under a registered worktree's path-based label, such as projects/x/fix for ~/projects/x, is "+
		"relabelled to its label, such as x/fix, in place; on later runs a path-based label that another "+
		"worktree now has is left to it and reported. An app that cannot be checked is named; run migrate "+
		"again to relabel there.", nil)
	command.Flags().BoolVar(&dryRun, "dry-run", false, "say what migrate would register and relabel, and do nothing")
	command.RunE = func(*cobra.Command, []string) error {
		return commands.MigrateRegistry(a.drivers, dryRun)
	}
}
