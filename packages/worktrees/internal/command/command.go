// Package command is the command line of worktrees, with a file for each command.
package command

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Env is what the commands work with.
type Env struct {
	// Dir returns the real path of the current directory.
	Dir func() (string, error)
	// Registry returns where the registry is.
	Registry func() (registry.File, error)
	// Apps are the terminal apps that worktrees can open in.
	Apps []*surface.App
	// Detach runs the program itself with args, as the function Detach does.
	Detach func(args ...string) (Output, error)
	// IsOrphan tells whether what Detach runs has nobody left to report to, and Notify
	// then shows the user a message, as the functions with these names do.
	IsOrphan func() bool
	Notify   func(message string)
}

// New returns the command worktrees.
func New(env Env) *cobra.Command {
	root := &cobra.Command{
		Use: "worktrees",
		Long: `Reusable jj worktrees, opened in Rex sessions.

Only the worktrees of registered repositories are managed, wherever their folders
are: add registers its repository under the name of its folder, and repo add
registers others. The label of a worktree is REPO/NAME, where REPO is the name its
repository is registered under. The registry is
$XDG_CONFIG_HOME/worktrees/repositories.json (~/.config when unset), such as
{"repositories": {"REPO": {"path": "~/main/checkout"}}}.`,
	}
	root.AddCommand(
		newAdd(env),
		newOpen(env),
		newPath(env),
		newRename(env),
		newList(env),
		newReset(env),
		newClose(env),
		newRemove(env),
		newFinishRemoval(env),
		newRepo(env),
	)

	return root
}

// run is a run of a command.
type run struct {
	Env
	operation.Operation

	cmd *cobra.Command
	// dir is the real path of the current directory.
	dir      string
	registry registry.File
	// repositories are the registered ones.
	repositories []worktree.Repository
	// printErr is the first error of say.
	printErr error
}

// newRun returns the run of the command name. RunE of its Cobra command is start.
func newRun(env Env, name string) *run {
	r := &run{Env: env}
	r.Result.Command = name

	return r
}

// start returns a RunE that runs do for the arguments, and with --json prints the
// result.
func (r *run) start(do func(args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		r.cmd = cmd

		err := r.load()
		if err == nil {
			err = do(args)
		}
		if err == nil {
			err = r.printErr
		}

		if r.JSON {
			if err := printJSON(cmd.OutOrStdout(), r.Finish(err)); err != nil {
				return err
			}
		}

		return err
	}
}

func (r *run) load() (err error) {
	if r.dir, err = r.Dir(); err != nil {
		return err
	}
	if r.registry, err = r.Registry(); err != nil {
		return err
	}

	r.repositories, err = r.registry.Repositories()

	return err
}

func printJSON(w io.Writer, value any, options ...json.Options) error {
	// macOS cuts the names of programs short, also within a letter.
	options = append(options, jsontext.AllowInvalidUTF8(true))
	if err := json.MarshalWrite(w, value, options...); err != nil {
		return err
	}

	_, err := io.WriteString(w, "\n")

	return err
}

// say prints a line of what the command is for. With --json, stdout is only for the
// result.
func (r *run) say(format string, args ...any) {
	out := r.cmd.OutOrStdout()
	if r.JSON {
		out = r.cmd.ErrOrStderr()
	}

	_, err := fmt.Fprintf(out, format+"\n", args...)
	if r.printErr == nil {
		r.printErr = err
	}
}

// note prints a line about how the command went.
func (r *run) note(format string, args ...any) {
	r.cmd.PrintErrf(format+"\n", args...)
}

// warn prints a warning.
func (r *run) warn(format string, args ...any) {
	r.note("worktrees: warning: "+format, args...)
}
