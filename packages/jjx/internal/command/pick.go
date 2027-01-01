package command

import (
	"errors"
	"os/exec"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/bookmark"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

// pickLines has the user pick from lines, and returns the picked ones.
func (e Env) pickLines(cmd *cobra.Command, lines []string, options ...string) ([]string, error) {
	if len(lines) == 0 {
		return nil, nil
	}

	output, err := e.Pick(cmd.ErrOrStderr(), strings.Join(lines, "\n")+"\n", options...)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = cli.WithStatus(max(exit.ExitCode(), 1), err)
	}

	return nonEmptyLines(output), err
}

func nonEmptyLines(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == '\n' })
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
