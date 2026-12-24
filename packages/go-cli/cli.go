// Package cli runs a Cobra command the way every Go CLI of this repository
// behaves.
package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// Main runs root with the process's arguments and exits with the status Run
// returns.
func Main(root *cobra.Command) {
	os.Exit(Run(root, os.Args[1:], os.Stdout, os.Stderr))
}

// Run runs root with args and returns the exit status: 0 when it succeeds, 2 when
// it does not accept args, and 1 when a command itself fails, or the status
// WithStatus gave the error. It prints the error to stderr after root's name,
// below the usage when args are at fault. Root's name is the program's.
//
// Commands do their work in RunE and print to OutOrStdout. One that does nothing
// needs a subcommand, and one without Args takes no arguments.
//
// An argument or option value completes to nothing unless its command gives it a
// completion function, where Cobra would offer files.
func Run(root *cobra.Command, args []string, stdout, stderr io.Writer) int {
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.CompletionOptions.DisableDefaultCmd = true
	root.CompletionOptions.SetDefaultShellCompDirective(cobra.ShellCompDirectiveNoFileComp)
	root.SetHelpCommand(&cobra.Command{Hidden: true}) // Every command has --help.

	// The error of the program's own code. Any other is about the command line.
	var failure error
	prepare(root, &failure)

	if len(args) == 2 && args[0] == scriptCommand {
		return report(root, writeScript(root, args[1]))
	}

	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if failure == nil && err != nil {
		cmd.PrintErrln(cmd.UsageString())
		failure = WithStatus(2, err)
	}

	return report(root, failure)
}

// Dir returns the directory that the first of args names, or the current one when
// there is none.
func Dir(args []string) (string, error) {
	if len(args) > 0 && args[0] != "" {
		return args[0], nil
	}

	return os.Getwd()
}

// CompleteDir is the ValidArgsFunction of a command that takes one directory.
func CompleteDir(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	return nil, cobra.ShellCompDirectiveFilterDirs
}

// WithStatus returns err as an error that makes the program exit with status, from
// 1 to 255, when a command itself fails with it. It is nil when err is nil.
func WithStatus(status int, err error) error {
	if err == nil {
		return nil
	}

	return &exitError{err, status}
}

// exitError is an error and the status to exit with.
type exitError struct {
	error
	status int
}

func (e *exitError) Unwrap() error { return e.error }

// report prints err after root's name and returns the status to exit with.
func report(root *cobra.Command, err error) int {
	if err == nil {
		return 0
	}

	root.PrintErrf("%s: %v\n", root.Name(), err)
	if exit, ok := errors.AsType[*exitError](err); ok {
		return exit.status
	}

	return 1
}

// prepare makes cmd and its subcommands refuse arguments they have no use for, and
// keep the last error of their own code in failure.
func prepare(cmd *cobra.Command, failure *error) {
	for _, sub := range cmd.Commands() {
		prepare(sub, failure)
	}

	if cmd.Args == nil {
		cmd.Args = cobra.NoArgs
	}

	for _, hook := range []*func(*cobra.Command, []string) error{
		&cmd.PersistentPreRunE, &cmd.PreRunE, &cmd.RunE, &cmd.PostRunE, &cmd.PersistentPostRunE,
	} {
		if run := *hook; run != nil {
			*hook = func(cmd *cobra.Command, args []string) error {
				*failure = run(cmd, args)

				return *failure
			}
		}
	}

	if !cmd.Runnable() {
		// Cobra would show the help and report success.
		cmd.RunE = func(*cobra.Command, []string) error { return nil }
		checkArgs := cmd.Args
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if err := checkArgs(cmd, args); err != nil {
				return err
			}

			return errors.New("expected a command")
		}
	}
}
