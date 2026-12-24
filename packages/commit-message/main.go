// Command commit-message formats and checks commit descriptions, which it reads from
// its input.
package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
)

func main() {
	cli.Main(newCommand())
}

func newCommand() *cobra.Command {
	root := &cobra.Command{
		Use:  "commit-message",
		Long: "Format or validate a commit description, read from standard input.",
	}
	root.AddCommand(newFormatCommand(), newValidateCommand())

	return root
}

func newFormatCommand() *cobra.Command {
	bodyWidth := width(72)

	cmd := &cobra.Command{
		Use:   "format",
		Short: "wrap the body of a commit description",
		Long: "Print the commit description from standard input with its prose, list items,\n" +
			"and trailers wrapped. The subject and lines with a structure of their own, such\n" +
			"as code, tables, and issue references, stay as they are.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			message, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return err
			}

			_, err = io.WriteString(cmd.OutOrStdout(), format(string(message), int(bodyWidth)))

			return err
		},
	}
	addBodyWidth(cmd, &bodyWidth)

	return cmd
}

func newValidateCommand() *cobra.Command {
	subjectWidth, bodyWidth := width(72), width(72)
	var r rules

	cmd := &cobra.Command{
		Use:   "validate",
		Short: "check a commit description",
		Long: "Check the commit description from standard input: the width of its lines, and\n" +
			"the form and place of its issue references and trailers. Exit with status 1\n" +
			"and list what is wrong when something is.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			message, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return err
			}

			r.subjectWidth, r.bodyWidth = int(subjectWidth), int(bodyWidth)
			if problems := validate(string(message), r); len(problems) > 0 {
				return fmt.Errorf("commit description validation failed:\n- %s", strings.Join(problems, "\n- "))
			}

			return nil
		},
	}

	flags := cmd.Flags()
	flags.Var(&subjectWidth, "subject-width", "maximum width of the subject in characters")
	addBodyWidth(cmd, &bodyWidth)
	flags.StringArrayVar(&r.footers, "require-footer", nil, "require exactly this footer; can be repeated")
	flags.BoolVar(&r.conventional, "conventional", false, "require a Conventional Commits subject with a default type")
	flags.BoolVar(&r.body, "require-body", false, "require a body before the footers")

	return cmd
}

func addBodyWidth(cmd *cobra.Command, w *width) {
	cmd.Flags().Var(w, "body-width", "maximum width of a line below the subject in characters")
}

// width is the value of an option for a number of characters.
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
