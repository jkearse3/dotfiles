// Package command is the command line of jjx.
package command

import (
	"errors"
	"fmt"
	"io"
	"slices"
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
	// Pick has the user pick from input, as the function Pick does.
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

	forwarding := []*cobra.Command{newPush(env), newAdd(env)}
	root.AddCommand(
		newGroup("bookmark", "query, select, back up, push, rebase, and land bookmarks",
			append(newQueries(env), newBackup(env), newLand(env), forwarding[0], newRebase(env), newSelectBookmarks(env))...),
		newGroup("change", "select a change", newSelectChange(env)),
		newGroup("description", "format the description of a revision", newFormat(env)),
		newGroup("workspace", "create, locate, and remove prepared jj workspaces",
			forwarding[1], newPath(env), newRemove()),
		newGroup("worktree", "select a Git worktree", newSelectWorktree(env)),
		newEnsure(),
		newPull(env),
	)

	// These commands get their arguments unparsed. Cobra can only complete them parsed.
	root.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		for _, c := range forwarding {
			c.DisableFlagParsing = cmd.Name() != cobra.ShellCompRequestCmd
		}
	}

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

// forward returns a RunE that gives do the current directory and the arguments as they
// are, unless they ask for help.
func (e Env) forward(do func(cmd *cobra.Command, dir string, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		options := args
		if i := slices.Index(args, "--"); i >= 0 {
			options = args[:i]
		}
		if slices.Contains(options, "-h") || slices.Contains(options, "--help") {
			return cmd.Help()
		}

		dir, err := e.Dir()
		if err != nil {
			return err
		}

		return do(cmd, dir, args)
	}
}

// streams returns those of cmd, for a program that does its work.
func streams(cmd *cobra.Command) terminal.Streams {
	return terminal.Streams{
		In:  cmd.InOrStdin(),
		Out: cmd.OutOrStdout(),
		Err: cmd.ErrOrStderr(),
	}
}

// progressStreams returns those of cmd, for a program whose output is not its result.
func progressStreams(cmd *cobra.Command) terminal.Streams {
	s := streams(cmd)
	s.Out = s.Err

	return s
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
