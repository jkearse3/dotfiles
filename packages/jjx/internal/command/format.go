package command

import (
	"errors"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/jjx/internal/description"
)

func newFormat(env Env) *cobra.Command {
	var target string
	var dryRun bool
	var subjectWidth, bodyWidth width

	cmd := &cobra.Command{
		Use:   "format",
		Short: "format the description of a revision",
		Long: `Format the description of a revision with commit-message. It is only written when the
result is valid and different.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := env.Dir()
			if err != nil {
				return err
			}
			change, err := description.Format(dir, target, description.Widths{
				Subject: int(subjectWidth),
				Body:    int(bodyWidth),
			})
			if err != nil {
				return err
			}

			if change.Current == change.Formatted {
				return printLines(cmd, "description already formatted")
			}
			if dryRun {
				diff, err := change.Diff()
				if err != nil {
					return err
				}
				_, err = io.WriteString(cmd.OutOrStdout(), diff)

				return err
			}
			if err := change.Apply(); err != nil {
				return err
			}

			return printLines(cmd, "reformatted description of "+target)
		},
	}

	flags := cmd.Flags()
	flags.StringVarP(&target, "revision", "r", "@", "format the only revision in this `REVSET`")
	flags.BoolVar(&dryRun, "dry-run", false, "print the change as a diff without writing it")
	flags.Var(&subjectWidth, "subject-width", "allow a subject of `N` characters")
	flags.Var(&bodyWidth, "body-width", "wrap the lines below the subject at `N` characters")
	completeFlag(cmd, "revision", env.completeRevision)

	return cmd
}

// width is the value of an option for a number of characters, or 0 without it.
type width int

func (w *width) Set(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return errors.New("must be a positive integer")
	}
	*w = width(n)

	return nil
}

func (w *width) String() string { return strconv.Itoa(int(*w)) }

func (*width) Type() string { return "int" }
