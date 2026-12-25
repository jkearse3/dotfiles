package command

import (
	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/jjx/internal/pull"
)

func newPull(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "pull",
		Short: "fetch, then rebase unpushed work onto what it sits on",
		Long: `Fetch, and rebase the unpushed changes under @ onto the newest version of what they
sit on: trunk(), or the remote bookmark they were built on. The remotes to fetch from
are those of trunk() and of the bookmarks that the changes follow or rewrite, or jj's
default ones without any.

Pushed commits are never rewritten, and changes that rewrite some stay in place. It
stops before rebasing anything when
  - the bookmark no longer contains the base of the changes, which is not on trunk(),
    such as after a force-push, a squash-merge, or a deletion without merging;
  - several bookmarks contain the base at different tips, such as stacked pull requests;
  - changes rewrite pushed commits whose bookmark has since changed on the remote.

It acts on the workspace in JJ_WORKSPACE_ROOT, which jj util exec sets, or else on the
one in the current directory.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir := env.WorkspaceRoot
			if dir == "" {
				var err error
				if dir, err = env.Dir(); err != nil {
					return err
				}
			}

			return passStatus(pull.Pull(dir, streams(cmd), func(message string) { cmd.PrintErrln(message) }))
		},
	}
}
