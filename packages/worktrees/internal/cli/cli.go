// Package cli is worktrees' command line: reusable jj worktrees, each opened
// in terminal app sessions and spaces.
//
// A worktree is a jj workspace of a registered repository, labelled REPO/NAME
// with REPO the name its repository is registered under and NAME the jj
// workspace name (see package worktree), kept and reused across tasks or
// removed when done, and open in any number of terminal app surfaces. Its
// folder keeps jjx's path-based layout under ~/.worktrees, is named once, at
// creation, and keeps that name after a rename. Only repositories in the
// registry, repositories.json (see package registry), are managed: new
// registers its repository under its folder name, repo add registers one
// under any name, repo rename renames one and relabels its worktrees'
// sessions and spaces, repo remove unregisters one, and repo list lists them.
// While only the old plain registry exists, every command but repo migrate
// refuses; repo migrate converts it and relabels the sessions and spaces
// still under path-based labels. new creates a worktree under ~/.worktrees
// without touching any app; open shows it in the app it runs in, or the apps
// --app names, creating a surface where it has none; and list lists every
// worktree with its state and where it is open. rename renames a worktree's
// jj workspace and every surface it is open in; the folder stays where it is.
// reset moves a worktree whose work is safe onto a new change on trunk() and
// close closes every surface it is open in; each leaves the other alone.
// remove deletes a worktree's folder once it is open nowhere, no program runs
// in it, and its work is safe. Refusals name the commands that clear them.
// Given no worktree, open, rename, reset, close, and remove pick one in fzf.
//
// Help is cobra's, with each command's positional arguments listed under
// Arguments:. A command line that cannot be used exits 2, pointing to the
// command's help. Completion comes from cobra's own fish and zsh scripts,
// which cobra's hidden completion command prints.
package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"worktrees/internal/commands"
	"worktrees/internal/herdr"
	"worktrees/internal/messages"
	"worktrees/internal/registry"
	"worktrees/internal/rex"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// Main runs the worktrees command line on os.Args and returns its exit
// status: 0 on success, 1 for a failure, and 2 for a command line it cannot
// act on.
func Main() int {
	cwd, err := worktree.Cwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: could not read the current directory: %s\n", messages.Program, err)
		return 1
	}
	a := &app{
		// Rex comes first, so listings name it before Herdr. Creating a driver
		// contacts no app.
		drivers: []surface.Driver{rex.Driver{}, herdr.NewDriver()},
		cwd:     cwd,
	}
	// Help lists commands in the order they are defined.
	cobra.EnableCommandSorting = false
	root := a.rootCommand()

	err = root.Execute()
	if usage, ok := errors.AsType[*usageError](err); ok {
		fmt.Fprintf(os.Stderr, "%s: %s\nRun '%s --help' for usage.\n", messages.Program, usage.message, usage.command.CommandPath())
		return 2
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", messages.Program, err)
		return 1
	}
	return 0
}

// app holds what every command shares: the terminal app drivers and the
// directory worktrees runs in.
type app struct {
	// drivers has a driver for every supported terminal app, in a fixed
	// order: list and remove look in all of them; open and close act in the
	// ones --app names, and close in all of them without it.
	drivers []surface.Driver
	cwd     string
}

// define adds COMMAND under PARENT, nil for the root, and returns it. Its
// help starts with DESCRIPTION, or its Short when DESCRIPTION is "", then
// lists ARGUMENTS, its positional arguments, which its usage line names.
// Unless COMMAND sets its own Args, the positional words given are checked
// against ARGUMENTS; they complete with the arguments' completers.
func (a *app) define(parent, command *cobra.Command, description string, arguments []argument) *cobra.Command {
	for _, listed := range arguments {
		command.Use += " " + listed.usageWord()
	}
	command.Long = longHelp(cmp.Or(description, command.Short), arguments)
	command.Flags().SortFlags = false
	if command.Args == nil {
		command.Args = func(command *cobra.Command, args []string) error {
			return checkArguments(command, arguments, args)
		}
	}
	if command.ValidArgsFunction == nil {
		command.ValidArgsFunction = a.completeArguments(arguments)
	}
	if parent != nil {
		parent.AddCommand(command)
	}
	return command
}

// registered returns the registered repositories, loaded before any command
// acts, so a registry in the old format or breaking its rules fails every
// command but repo migrate alike.
func registered() ([]worktree.Repository, error) {
	return registry.Repositories()
}

// rootCommand returns the worktrees command and every command under it.
func (a *app) rootCommand() *cobra.Command {
	// Help names the apps the commands look in, so it never claims an app
	// they cannot see.
	var appNames, appSurfaces, appIDs []string
	for _, driver := range a.drivers {
		appNames = append(appNames, driver.AppName())
		appSurfaces = append(appSurfaces, driver.AppName()+" "+driver.SurfaceNoun())
		appIDs = append(appIDs, driver.AppID())
	}
	apps := messages.Joined(appNames, "or")
	pluralAppSurfaces := messages.Joined(plural(appSurfaces), "and")
	appChoices := strings.Join(appIDs, ", ")

	root := a.define(nil, &cobra.Command{
		Use:           messages.Program,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          unknownCommand,
		RunE:          showHelp,
		// cobra suggests subcommands this close only once it reports an
		// unknown command itself, which unknownCommand does instead.
		SuggestionsMinimumDistance: 2,
		CompletionOptions:          cobra.CompletionOptions{HiddenDefaultCmd: true},
	}, fmt.Sprintf(
		"Reusable jj worktrees, opened in %s. Only the worktrees of registered repositories are managed, "+
			"wherever their folders are: new registers its repository under its folder name, and repo add registers "+
			"others. A worktree's label is REPO/NAME, REPO being its repository's registered name. The registry is "+
			"$XDG_CONFIG_HOME/worktrees/repositories.json (~/.config when unset), shaped "+
			`{"repositories": {"REPO": {"path": "~/main/checkout"}}}; repo migrate converts the old registry, `+
			"$XDG_CONFIG_HOME/worktrees/repositories.",
		pluralAppSurfaces,
	), nil)
	root.SetFlagErrorFunc(func(command *cobra.Command, err error) error {
		return &usageError{
			command: command,
			message: err.Error(),
		}
	})
	root.SetHelpCommand(a.define(root, &cobra.Command{
		Use:               "help",
		Short:             "show the help of worktrees or of one of its commands, such as repo add",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeHelpTopics,
		RunE: func(command *cobra.Command, args []string) error {
			target, rest, err := command.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return &usageError{
					command: command,
					message: fmt.Sprintf("unknown command %q", strings.Join(args, " ")),
				}
			}
			// cobra adds --help to a command only as it runs it.
			target.InitDefaultHelpFlag()
			return target.Help()
		},
	}, "", []argument{{
		name:       "COMMAND",
		help:       "the command to show the help of; omit for worktrees itself",
		isOptional: true,
	}}))

	worktreeHelp := "NAME in the current repository, or REPO/NAME as worktrees list shows it; omit to pick with fzf"
	worktreeArgument := argument{
		name:       "WORKTREE",
		help:       worktreeHelp,
		isOptional: true,
		complete:   completeWorktrees,
	}

	a.defineNew(root)
	a.defineOpen(root, worktreeArgument, apps, appSurfaces, appIDs, appChoices)
	a.defineRename(root, worktreeHelp, appSurfaces)
	a.defineList(root, appSurfaces)
	a.defineReset(root, worktreeArgument, pluralAppSurfaces)
	a.defineClose(root, worktreeArgument, appSurfaces, appIDs, appChoices)
	a.defineRemove(root, worktreeArgument, apps)
	a.defineRepo(root, appSurfaces, pluralAppSurfaces)
	fitCompletionCommand(root)
	return root
}

// fitCompletionCommand adds cobra's hidden completion command, whose
// subcommands print the shell scripts, to ROOT with the other commands'
// handling of a command line: alone it prints its help, and an unknown
// shell or an extra word is a usage error.
func fitCompletionCommand(root *cobra.Command) {
	root.InitDefaultCompletionCmd()
	for _, completion := range root.Commands() {
		if completion.Name() != "completion" {
			continue
		}
		completion.Args = unknownCommand
		completion.RunE = showHelp
		completion.SuggestionsMinimumDistance = 2
		for _, shell := range completion.Commands() {
			shell.Args = func(shell *cobra.Command, args []string) error {
				return checkArguments(shell, nil, args)
			}
		}
	}
}

// unknownCommand is the Args of a command that only runs subcommands: a
// positional word reaching it names none of them.
func unknownCommand(command *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	message := fmt.Sprintf("unknown command %q", args[0])
	if suggestions := command.SuggestionsFor(args[0]); len(suggestions) > 0 {
		message += "; did you mean " + messages.Joined(suggestions, "or") + "?"
	}
	return &usageError{
		command: command,
		message: message,
	}
}

// showHelp is the RunE of a command that only runs subcommands, reached
// when none is given.
func showHelp(command *cobra.Command, _ []string) error {
	return command.Help()
}

func plural(nouns []string) []string {
	plurals := make([]string, len(nouns))
	for index, noun := range nouns {
		plurals[index] = noun + "s"
	}
	return plurals
}

func (a *app) defineNew(root *cobra.Command) {
	var base string
	arguments := []argument{{
		name: "NAME",
		help: "the worktree's name, one path component",
	}}
	command := a.define(root, &cobra.Command{
		Use:   "new",
		Short: "create a worktree in the current repository, registering the repository if it is not",
	}, "", arguments)
	command.Flags().StringVar(&base, "base", worktree.Trunk, "the revision `REV` to start on")
	_ = command.RegisterFlagCompletionFunc("base", func(_ *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return completeRevisions(a, toComplete, "revision to start on (default: "+worktree.Trunk+")")
	})
	command.RunE = func(_ *cobra.Command, args []string) error {
		repositories, err := registered()
		if err != nil {
			return err
		}
		created, err := commands.New(argumentValues(arguments, args)["NAME"], base, a.cwd, a.drivers, repositories)
		if err != nil {
			return err
		}
		fmt.Println(created.Path)
		return nil
	}
}
