// Command codex-worktree copies the Codex settings of single skills from a
// repository's primary checkout to its linked worktrees, and removes the copies of
// worktrees that are gone.
//
// Codex names a skill in its config.toml by the absolute path of the skill's
// SKILL.md, so a setting made in one checkout means nothing in another. README.md
// describes what each command does.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	git "github.com/jkearse3/dotfiles/packages/go-git"
)

func main() {
	cli.Main(newCommand())
}

func newCommand() *cobra.Command {
	root := &cobra.Command{
		Use:  "codex-worktree",
		Long: "Preview and apply Codex skill settings for one Git repository.",
	}
	root.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "show sync and prune previews",
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runHere(cmd, job{
					sync:  true,
					prune: true,
				})
			},
		},
		newApplyCommand("sync", "match linked worktrees to the primary checkout", job{sync: true}),
		newApplyCommand("prune", "remove unchanged copies for deleted worktrees", job{prune: true}),
		&cobra.Command{
			Use:               "prepare WORKTREE",
			Short:             "sync a new linked worktree as the post-checkout hook does",
			Args:              cobra.ExactArgs(1),
			ValidArgsFunction: cli.CompleteDir,
			RunE: func(cmd *cobra.Command, args []string) error {
				warn(cmd, syncNew(cmd.ErrOrStderr(), args[0]))
				return nil
			},
		},
		&cobra.Command{
			Use:   "post-checkout [PREVIOUS_HEAD NEW_HEAD CHECKOUT_KIND]",
			Short: "handle Git's post-checkout hook",
			Args:  cobra.ArbitraryArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				if len(args) != 3 {
					return nil
				}

				// This comes first, so that nothing can fail for an ordinary checkout. Git runs
				// the hook in the worktree it checked out.
				worktree, err := git.AddedWorktree(".", args[0], args[2])
				if err == nil && worktree != "" {
					err = syncNew(cmd.ErrOrStderr(), worktree)
				}

				warn(cmd, err)

				return nil
			},
		},
	)

	return root
}

// newApplyCommand returns a command that previews j, or does it with --apply.
func newApplyCommand(name, short string, j job) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name,
		Short: short,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runHere(cmd, j)
		},
	}
	cmd.Flags().BoolVar(&j.apply, "apply", false, "write the previewed changes")

	return cmd
}

// runHere runs j for the repository of the current directory.
func runHere(cmd *cobra.Command, j job) error {
	files, err := findFiles()
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	if !exists(files.config) {
		_, err := fmt.Fprintf(out, "No Codex config at %s\n", files.config)
		return err
	}

	messages, err := j.run(".", files)
	if err := errors.Join(printLines(out, messages), err); err != nil {
		return err
	}

	if j.apply {
		return nil
	}

	end := "No changes"
	if len(messages) > 0 {
		end = "Preview only"
	}

	return printLines(out, []string{end})
}

// syncNew syncs the linked worktree that contains dir, and prints to out what it
// changed. It does nothing for a primary checkout, and does not look at dir without a
// Codex config.
func syncNew(out io.Writer, dir string) error {
	files, err := findFiles()
	if err != nil || !exists(files.config) {
		return err
	}

	worktree, err := git.WorktreeRoot(dir)
	if err != nil {
		return err
	}

	messages, err := job{
		sync:  true,
		only:  worktree,
		apply: true,
	}.run(worktree, files)

	return errors.Join(printLines(out, messages), err)
}

// warn prints err, if it is one, for a command that whoever creates a worktree runs.
// The worktree is usable without its settings, so the command succeeds.
func warn(cmd *cobra.Command, err error) {
	if err != nil {
		cmd.PrintErrf("codex-worktree: %v\nwarning: retry with codex-worktree sync\n", err)
	}
}

func printLines(out io.Writer, lines []string) error {
	for _, line := range lines {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}

	return nil
}

// findFiles returns the files of the user, from CODEX_HOME and XDG_STATE_HOME or
// their defaults.
func findFiles() (files, error) {
	codex, state := os.Getenv("CODEX_HOME"), os.Getenv("XDG_STATE_HOME")

	home, err := os.UserHomeDir()
	if err != nil && (codex == "" || state == "") {
		return files{}, err
	}

	if codex == "" {
		codex = filepath.Join(home, ".codex")
	}
	if state == "" {
		state = filepath.Join(home, ".local/state")
	}
	if !filepath.IsAbs(codex) || !filepath.IsAbs(state) {
		return files{}, errors.New("CODEX_HOME and XDG_STATE_HOME must be absolute")
	}

	return files{
		config: filepath.Join(codex, "config.toml"),
		state:  filepath.Join(state, "codex-worktree"),
	}, nil
}

// exists reports whether there is a file at path. A sandbox can hide Codex's directory
// from an agent that creates a worktree, which then has no config like any other.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
