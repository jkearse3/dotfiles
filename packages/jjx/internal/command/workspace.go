package command

import (
	"fmt"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/checkout"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/workspace"
)

func newAdd(env Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add [OPTION ...] [DESTINATION]",
		Short: "create a jj workspace and prepare it like a new Git worktree",
		Long: `Run jj workspace add --colocate with the arguments, and then prepare the new
workspace as Git's post-checkout hook prepares a new worktree:

  1. codex-worktree prepare syncs Codex skill overrides for the workspace.
  2. worktree-include copies the local files that the .worktreeinclude of the
     primary checkout selects.
  3. direnv-worktree prepare authorizes the .envrc of the workspace, when the
     repository has enabled it.

Each step runs even when an earlier one fails. The root of the workspace is printed,
and all other output goes to stderr.

With --name but no DESTINATION, the workspace goes to ~/.worktrees/REPOSITORY/NAME,
where REPOSITORY is the path of the primary checkout from the home directory, such as
dotfiles for ~/dotfiles. A checkout outside of it has _ and its absolute path, such as
_/srv/app. The folder may exist only when it is empty.

Only colocated workspaces are supported, so --no-colocate is refused, and so is a
workspace that gets no Git worktree. Run the command inside of the repository, as
-R/--repository is refused too. See jj workspace add --help for the other options.`,
		DisableFlagParsing:    true,
		DisableFlagsInUseLine: true,
		Args:                  cobra.ArbitraryArgs,
		ValidArgsFunction:     cli.CompleteDir,
		RunE: env.forward(func(cmd *cobra.Command, dir string, args []string) error {
			root, err := workspace.Add(dir, args, progressStreams(cmd), warner(cmd))
			if err != nil {
				return err
			}

			return printLines(cmd, root)
		}),
	}

	// jj parses them. They are here for the help and for completion.
	flags := cmd.Flags()
	flags.String("name", "", "the `NAME` of the workspace")
	flags.StringP("revision", "r", "", "start on the revisions in this `REVSET`")
	flags.StringP("message", "m", "", "describe the new change with this `MESSAGE`")
	flags.String("sparse-patterns", "", "the `MODE` for sparse patterns: copy, full, or empty")
	completeFlag(cmd, "revision", env.completeRevision)
	completeFlag(cmd, "sparse-patterns", cobra.FixedCompletions([]string{"copy", "full", "empty"}, cobra.ShellCompDirectiveNoFileComp))

	return cmd
}

func newPath(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "path [NAME]",
		Short: "print where workspace add puts a workspace",
		Long: `Print where workspace add --name NAME puts a workspace of the current repository,
whether or not it exists. Without NAME, print the folder that these are in. This is
the same in all workspaces of the repository.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}

			var path string
			if len(args) == 0 {
				path, err = jj.DefaultWorkspaceFolder(dir)
			} else {
				path, err = jj.DefaultWorkspacePath(dir, args[0])
			}
			if err != nil {
				return err
			}

			return printLines(cmd, path)
		},
	}
}

func newRemove() *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "remove [PATH]",
		Short: "remove a workspace that jj workspace add created",
		Long: `Remove the workspace that PATH is in, which defaults to the current directory. It has
to be one that jj workspace add created. Its changes stay in the repository, as jj
takes a snapshot first, but ignored files are deleted.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: cli.CompleteDir,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cli.Dir(args)
			if err != nil {
				return err
			}
			root, err := checkout.AddedRoot(dir)
			if err != nil {
				return err
			}
			name, err := workspace.Remove(root, dryRun, progressStreams(cmd))
			if err != nil {
				return err
			}

			verb := "removed"
			if dryRun {
				verb = "would remove"
			}

			return printLines(cmd, fmt.Sprintf("%s jj workspace %s at %s", verb, name, root))
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would be removed without removing it")

	return cmd
}
