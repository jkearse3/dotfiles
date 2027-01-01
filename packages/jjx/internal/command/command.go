// Package command is the command line of jjx.
package command

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
)

// Env is what the commands work with.
type Env struct {
	// Dir returns the path of the current directory.
	Dir func() (string, error)
	// WorkspaceRoot is that of the workspace jj util exec runs jjx for, or "".
	WorkspaceRoot string
	// Pick has the user pick from input, as fzf.Pick does.
	Pick func(stderr io.Writer, input string, options ...string) (string, error)
	// Now returns the current time.
	Now func() time.Time
}

// New returns the command jjx.
func New(env Env) *cobra.Command {
	root := &cobra.Command{
		Use:  "jjx",
		Long: "Additional commands for Jujutsu workflows.",
	}

	root.AddCommand(
		newGroup("bookmark", "query, back up, rebase, and land bookmarks",
			append(newQueries(env), newBackup(env), newLand(env), newRebase(env))...),
		newGroup("description", "format the description of a revision", newFormat(env)),
		newEnsure(),
		newPull(env),
	)

	return root
}

func newGroup(name, short string, commands ...*cobra.Command) *cobra.Command {
	group := &cobra.Command{
		Use:   name,
		Short: short,
	}
	group.AddCommand(commands...)

	return group
}

// streams returns those of cmd, for a program that does its work.
func streams(cmd *cobra.Command) terminal.Streams {
	return terminal.Streams{
		In:  cmd.InOrStdin(),
		Out: cmd.OutOrStdout(),
		Err: cmd.ErrOrStderr(),
	}
}

// passStatus has jjx exit with the status of the program that err is about, if any.
func passStatus(err error) error {
	if exit, ok := errors.AsType[*terminal.ExitError](err); ok {
		return cli.WithStatus(max(exit.Status(), 1), err)
	}

	return err
}

func printLines(cmd *cobra.Command, lines ...string) error {
	for _, line := range lines {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), line); err != nil {
			return err
		}
	}

	return nil
}

// warner returns a function that prints a warning.
func warner(cmd *cobra.Command) func(error) {
	return func(err error) { cmd.PrintErrf("jjx: warning: %v\n", err) }
}
