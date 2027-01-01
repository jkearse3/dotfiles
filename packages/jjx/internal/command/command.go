// Package command is the command line of jjx.
package command

import (
	"errors"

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
}

// New returns the command jjx.
func New(env Env) *cobra.Command {
	root := &cobra.Command{
		Use:  "jjx",
		Long: "Additional commands for Jujutsu workflows.",
	}

	root.AddCommand(
		newPull(env),
	)

	return root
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
