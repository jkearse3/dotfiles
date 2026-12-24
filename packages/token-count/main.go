// Command token-count counts the tokens of texts in OpenAI's o200k_base encoding,
// as a reference to compare texts by.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
)

// vocabularyPath is the file with the tokens of o200k_base. The build sets it.
var vocabularyPath string

func main() {
	cli.Main(newCommand(vocabularyPath))
}

func newCommand(vocabularyPath string) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use: "token-count [--json] FILE...",
		Long: "Count o200k_base reference tokens in UTF-8 files, or in standard input where\n" +
			"FILE is -. Counts exclude provider framing and other request context.",
		DisableFlagsInUseLine: true,
		Args:                  cobra.MatchAll(cobra.MinimumNArgs(1), checkStdin),
		ValidArgsFunction:     cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputs, err := readInputs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}

			v, err := readVocabulary(vocabularyPath)
			if err != nil {
				return err
			}

			r := newReport(inputs, v)
			if asJSON {
				out := json.NewEncoder(cmd.OutOrStdout())
				out.SetEscapeHTML(false)

				return out.Encode(r)
			}

			_, err = io.WriteString(cmd.OutOrStdout(), r.String())

			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the count of each input and the total as JSON")

	return cmd
}

func checkStdin(_ *cobra.Command, args []string) error {
	n := 0
	for _, arg := range args {
		if arg == "-" {
			n++
		}
	}
	if n > 1 {
		return errors.New("standard input (-) may be specified at most once")
	}

	return nil
}

// input is a text to count the tokens of.
type input struct {
	name, text string
}

// readInputs reads the files that args name, and stdin where one is "-".
func readInputs(args []string, stdin io.Reader) ([]input, error) {
	var inputs []input
	for _, arg := range args {
		name := arg
		var text []byte
		var err error
		if arg == "-" {
			name = "stdin"
			text, err = io.ReadAll(stdin)
		} else {
			text, err = os.ReadFile(arg)
		}
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(text) {
			return nil, fmt.Errorf("%s is not UTF-8 text", name)
		}

		inputs = append(inputs, input{name, string(text)})
	}

	return inputs, nil
}

// report is what the program prints, with --json in this form.
type report struct {
	Encoding string  `json:"encoding"`
	Inputs   []count `json:"inputs"`
	Total    int     `json:"total"`
}

type count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func newReport(inputs []input, v vocabulary) report {
	r := report{Encoding: "o200k_base"}
	for _, in := range inputs {
		n := v.count(in.text)
		r.Inputs = append(r.Inputs, count{in.name, n})
		r.Total += n
	}

	return r
}

// String returns a line for each input, and one for the total of several.
func (r report) String() string {
	lines := r.Inputs
	if len(lines) > 1 {
		lines = slices.Concat(lines, []count{{"total", r.Total}})
	}

	var text strings.Builder
	for _, line := range lines {
		fmt.Fprintf(&text, "%s: %d reference tokens (%s)\n", line.Name, line.Count, r.Encoding)
	}

	return text.String()
}
