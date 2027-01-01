// Command jj-pull follows the upstream of unpublished changes.
package main

import (
	"cmp"
	"errors"
	"os"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jj-pull/internal/pull"
	"github.com/jkearse3/dotfiles/packages/jj-pull/internal/terminal"
)

func main() { cli.Main(newCommand(cmp.Or(os.Getenv("JJ_WORKSPACE_ROOT"), "."))) }

func newCommand(dir string) *cobra.Command {
	return &cobra.Command{
		Use:   "jj-pull",
		Short: "fetch, then rebase unpushed work onto what it sits on",
		Long: `Fetch, and rebase the unpushed changes under @ onto the newest version of what they
sit on: trunk(), or the remote bookmark they were built on. The remotes to fetch from
are those of trunk() and of the bookmarks that the changes follow or rewrite, or jj's
default ones without any.

Pushed commits are never rewritten, and changes that rewrite some stay in place. A fetch
can move work off a removed commit. The helper skips its own rebase when
  - the bookmark no longer contains the base of the changes, which is not on trunk(),
    such as after a force-push, a squash-merge, or a deletion without merging;
  - several bookmarks contain the base at different tips, such as stacked pull requests;
  - changes rewrite pushed commits whose bookmark has since changed on the remote.

It acts on the workspace in JJ_WORKSPACE_ROOT, which jj util exec sets, or else on the
one in the current directory.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return passStatus(pull.Pull(dir, streams(cmd), func(message string) { cmd.PrintErrln(message) }))
		},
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

// passStatus has jj-pull exit with the status of the program that err is about, if any.
func passStatus(err error) error {
	if exit, ok := errors.AsType[*terminal.ExitError](err); ok {
		return cli.WithStatus(max(exit.Status(), 1), err)
	}

	return err
}
