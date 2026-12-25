package command

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/bookmark"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
)

// Pick runs fzf with the options on input, and returns what it prints. That is "" when
// the user picks nothing.
func Pick(stderr io.Writer, input string, options ...string) (string, error) {
	var output strings.Builder
	fzf := terminal.Streams{
		In:  strings.NewReader(input),
		Out: &output,
		Err: stderr,
	}

	err := fzf.Run("", append([]string{"fzf"}, options...)...)
	if exit, ok := errors.AsType[*terminal.ExitError](err); ok && (exit.Status() == 1 || exit.Status() == 130) {
		return "", nil
	}

	return output.String(), err
}

// pickLines has the user pick from lines, and returns the picked ones.
func (e Env) pickLines(cmd *cobra.Command, lines []string, options ...string) ([]string, error) {
	if len(lines) == 0 {
		return nil, nil
	}

	output, err := e.Pick(cmd.ErrOrStderr(), strings.Join(lines, "\n")+"\n", options...)

	return nonEmptyLines(output), passStatus(err)
}

func nonEmptyLines(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == '\n' })
}

func newPush(env Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "push [OPTION ...]",
		Short: "push the bookmarks you pick",
		Long: `Pick local bookmarks, and push them with jj git push, which gets the options. Those
that select what to push are not supported.`,
		DisableFlagParsing:    true,
		DisableFlagsInUseLine: true,
		Args: func(_ *cobra.Command, args []string) error {
			if i := slices.IndexFunc(args, isPushSelector); i >= 0 {
				return fmt.Errorf("push selector option is not supported: %s", args[i])
			}

			return nil
		},
		RunE: env.forward(func(cmd *cobra.Command, dir string, args []string) error {
			names, err := bookmark.LocalOrDeleted(dir)
			if err != nil {
				return err
			}
			picked, err := env.pickLines(cmd, names, "--multi", "--prompt=Bookmarks to push> ")
			if len(picked) == 0 || err != nil {
				return err
			}

			push := append([]string{"jj", "git", "push"}, args...)
			for _, name := range picked {
				push = append(push, "--bookmark", revset.Exact(name))
			}

			return passStatus(streams(cmd).Run(dir, push...))
		}),
	}

	// jj parses them. They are here for the help and for completion.
	flags := cmd.Flags()
	flags.String("remote", "", "push to this `REMOTE`")
	flags.Bool("allow-empty-description", false, "allow empty descriptions")
	flags.Bool("allow-private", false, "allow private commits")
	flags.Bool("allow-conflicts", false, "allow conflicted commits")
	flags.Bool("dry-run", false, "print what would be pushed without pushing it")
	flags.StringP("option", "o", "", "give the remote this push `OPTION`")
	flags.StringP("repository", "R", "", "use the repository at this `PATH`")
	flags.Bool("ignore-working-copy", false, "do not snapshot the working copy")
	flags.Bool("no-integrate-operation", false, "do not integrate the operation")
	flags.Bool("ignore-immutable", false, "allow rewriting immutable commits")
	flags.String("at-operation", "", "load the repository at this `OPERATION`")
	flags.Bool("debug", false, "enable debug logging")
	flags.String("color", "", "`WHEN` to color: always, never, debug, or auto")
	flags.Bool("quiet", false, "silence all but the primary output")
	flags.Bool("no-pager", false, "disable the pager")
	flags.String("config", "", "add this configuration, as `NAME=VALUE`")
	flags.String("config-file", "", "add the configuration in the file at this `PATH`")
	completeFlag(cmd, "remote", env.completeNames(remotes))
	completeFlag(cmd, "repository", completeDirs)
	completeFlag(cmd, "color", cobra.FixedCompletions([]string{"always", "never", "debug", "auto"}, cobra.ShellCompDirectiveNoFileComp))
	completeFlag(cmd, "config-file", cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault))

	return cmd
}

// isPushSelector tells whether arg is an option of jj git push that selects what to push.
func isPushSelector(arg string) bool {
	option, _, _ := strings.Cut(arg, "=")
	switch option {
	case "--bookmark", "--tag", "--all", "--tracked", "--deleted", "--revision", "--change", "--named":
		return true
	default:
		return len(arg) > 1 && arg[0] == '-' && strings.ContainsRune("btrc", rune(arg[1]))
	}
}

func newRebase(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "rebase [DESTINATION]",
		Short: "rebase the bookmarks you pick",
		Long: `Pick local bookmarks, and rebase their branches onto the revision DESTINATION, or
first pick the bookmark to rebase them onto.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: first(env.completeRevision),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}
			names, err := bookmark.LocalOrDeleted(dir)
			if err != nil {
				return err
			}

			var destination string
			header := "Mark the bookmarks to rebase (Tab), then Enter"
			if len(args) > 0 {
				destination = args[0]
			} else {
				picked, err := env.pickLines(cmd, names,
					"--prompt=Destination> ", "--header=Step 1 of 2: choose the bookmark to rebase onto")
				if len(picked) == 0 || err != nil {
					return err
				}

				destination = revset.Bookmark(picked[0])
				names = slices.DeleteFunc(names, func(name string) bool { return name == picked[0] })
				header = "Step 2 of 2: mark the bookmarks to rebase (Tab), then Enter"
			}

			picked, err := env.pickLines(cmd, names,
				"--multi", "--prompt=Rebase onto "+destination+"> ", "--header="+header)
			if len(picked) == 0 || err != nil {
				return err
			}

			rebase := []string{"jj", "rebase", "--destination", destination}
			for _, name := range picked {
				rebase = append(rebase, "--branch", revset.Bookmark(name))
			}

			return passStatus(streams(cmd).Run(dir, rebase...))
		},
	}
}

func newSelectBookmarks(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "select",
		Short: "print the bookmarks you pick",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}
			bookmarks, err := bookmark.ListDetails(dir)
			if err != nil {
				return err
			}

			// Each line starts with the index of the bookmark, which fzf does not show.
			picked, err := env.pickLines(cmd, detailLines(bookmarks),
				"--multi", "--delimiter=\\t", "--with-nth=2", "--prompt=Bookmark / revision> ")
			if err != nil {
				return err
			}

			for _, line := range picked {
				index, _, _ := strings.Cut(line, "\t")
				i, err := strconv.Atoi(index)
				if err != nil || i < 0 || i >= len(bookmarks) {
					return fmt.Errorf("fzf printed %q, which is no bookmark", line)
				}
				if err := printLines(cmd, bookmarks[i].Name); err != nil {
					return err
				}
			}

			return nil
		},
	}
}

func detailLines(bookmarks []bookmark.Details) []string {
	width := 0
	for _, b := range bookmarks {
		width = max(width, utf8.RuneCountInString(b.Name))
	}

	lines := make([]string, len(bookmarks))
	for i, b := range bookmarks {
		lines[i] = fmt.Sprintf("%d\t%-*s  %s  %s  %s", i, width, b.Name, b.ChangeID, b.CommitID, b.Summary)
	}

	return lines
}

func newSelectChange(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "select",
		Short: "print the ID of the change you pick",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}

			var changes strings.Builder
			jj := streams(cmd)
			jj.Out = &changes
			err = jj.Run(dir, "jj", "log", "--no-graph", "--color=always",
				"-T", `change_id.shortest() ++ "\t" ++ description.first_line() ++ " " ++ bookmarks.join("  ") ++ "\n"`)
			if err != nil {
				return err
			}

			picked, err := env.pickLines(cmd, nonEmptyLines(changes.String()), "--ansi")
			if len(picked) == 0 || err != nil {
				return err
			}
			id, _, _ := strings.Cut(picked[0], "\t")

			return printLines(cmd, id)
		},
	}
}

func newSelectWorktree(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "select",
		Short: "print the path of the Git worktree you pick",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}
			paths, _, err := git.Worktrees(dir)
			if err != nil {
				return err
			}

			// A path can have line breaks.
			picked, err := env.Pick(cmd.ErrOrStderr(), strings.Join(paths, "\x00")+"\x00",
				"--read0", "--prompt=Worktree> ", "--select-1", "--exit-0")
			if picked == "" || err != nil {
				return passStatus(err)
			}

			return printLines(cmd, strings.TrimSuffix(picked, "\n"))
		},
	}
}
