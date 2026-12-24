// Command agent-store locates and prepares the ignored `.agent/<name>` folder
// where agent tools keep a repository's local state, such as records of what they
// implemented, and reserves dated entries in it.
//
// Every Git worktree and jj workspace of a repository shares one store, kept in
// the main checkout: Git's main worktree, or jj's `default` workspace.
package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
)

func main() {
	cli.Main(newCommand())
}

func newCommand() *cobra.Command {
	var workspace string

	root := &cobra.Command{
		Use: "agent-store",
		Long: "Locate and prepare a repository's ignored .agent folders, and reserve dated\n" +
			"entries in them. All worktrees and workspaces of a repository share them.\n\n" +
			"Exit status: 0 on success, 1 on failure, 2 for a command line it does not\n" +
			"accept or a WORKSPACE folder that is neither in a Git worktree nor the root of\n" +
			"a jj workspace, and 3 when several jj workspaces exist and none is named\n" +
			"default.",
	}
	root.AddCommand(
		&cobra.Command{
			Use:   "root --workspace WORKSPACE",
			Short: "print the main checkout whose .agent folder WORKSPACE shares",
			Args:  cobra.NoArgs,
			RunE:  printPath(func([]string) (string, error) { return mainCheckout(workspace) }),
		},
		&cobra.Command{
			Use:   "dir --workspace WORKSPACE NAME",
			Short: "prepare the store .agent/NAME and print its path",
			Long: "Create .agent/NAME in the main checkout if needed, make sure that it is\n" +
				"untracked and ignores everything it holds, and print its absolute path. NAME\n" +
				"is lowercase letters, digits, and hyphens.",
			Args: func(cmd *cobra.Command, args []string) error {
				if err := cobra.ExactArgs(1)(cmd, args); err != nil {
					return err
				}

				return checkName(args[0])
			},
			RunE: printPath(func(args []string) (string, error) { return prepareStore(workspace, args[0]) }),
		},
		newEntryCommand(&workspace),
	)

	for _, cmd := range root.Commands() {
		cmd.DisableFlagsInUseLine = true
		cmd.Args = afterWorkspace(&workspace, cmd.Args)
		addWorkspaceOption(cmd, &workspace)
	}

	return root
}

func newEntryCommand(workspace *string) *cobra.Command {
	var isDir bool

	cmd := &cobra.Command{
		Use:   "new --workspace WORKSPACE [--dir] NAME SLUG",
		Short: "reserve a dated entry in the store .agent/NAME and print its path",
		Long: "Prepare .agent/NAME as dir does, create an empty file named\n" +
			"YYYY-MM-DD-HHMMSS-SLUG.md in it, or a folder without the .md with --dir, and\n" +
			"print its absolute path.\n\n" +
			"SLUG is lowercased, and every run of characters other than letters and digits\n" +
			"becomes one hyphen. It needs at least one letter or digit. When the name is\n" +
			"taken, -2, -3, and so on are appended to it.",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(2)(cmd, args); err != nil {
				return err
			}

			if normalizeSlug(args[1]) == "" {
				return fmt.Errorf("SLUG needs a letter or digit, got %q", args[1])
			}

			return checkName(args[0])
		},
		RunE: printPath(func(args []string) (string, error) {
			store, err := prepareStore(*workspace, args[0])
			if err != nil {
				return "", err
			}

			return reserveEntry(store, normalizeSlug(args[1]), time.Now(), isDir)
		}),
	}

	cmd.Flags().BoolVar(&isDir, "dir", false, "reserve a folder instead of a file")

	return cmd
}

// addWorkspaceOption gives cmd the option that names the repository, which never
// comes from the current directory. Options end at the first argument, so a SLUG
// may start with a hyphen.
func addWorkspaceOption(cmd *cobra.Command, workspace *string) {
	flags := cmd.Flags()
	flags.StringVar(workspace, "workspace", "", "absolute path of a Git worktree or jj workspace")
	flags.SetInterspersed(false)

	// These fail only for an option the command does not have.
	_ = cmd.MarkFlagRequired("workspace")
	_ = cmd.MarkFlagDirname("workspace")
}

// afterWorkspace is the Args that checks the workspace before the arguments.
func afterWorkspace(workspace *string, checkArgs cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if !filepath.IsAbs(*workspace) {
			return errors.New("expected --workspace and an absolute path before the arguments")
		}

		return checkArgs(cmd, args)
	}
}

// printPath is the RunE that prints the path find returns, or fails with the status
// the help gives for its error.
func printPath(find func(args []string) (string, error)) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		path, err := find(args)
		switch {
		case errors.Is(err, errNoRepository):
			return cli.WithStatus(2, err)
		case errors.Is(err, errNoDefault):
			return cli.WithStatus(3, err)
		case err != nil:
			return err
		}

		_, err = fmt.Fprintln(cmd.OutOrStdout(), path)

		return err
	}
}
