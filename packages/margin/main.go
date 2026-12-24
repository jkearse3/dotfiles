// Command margin shows Markdown files as pages in the browser, where the reader can
// comment on passages, and prints the comments for a coding agent.
//
// One server for each user serves all pages. The first command that needs it starts
// it, and it runs until `margin stop`. README.md describes how the parts work.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// mermaidPath is the script that draws Mermaid diagrams in the browser. The build
// sets it.
var mermaidPath string

func main() {
	cli.Main(newCommand(mermaidPath))
}

func newCommand(mermaidPath string) *cobra.Command {
	root := &cobra.Command{
		Use: "margin",
		Long: "Review local Markdown files as pages in the browser.\n\n" +
			"FILE is a path, and @ID an ID that `margin list` shows, such as @7. ./@7 is a\n" +
			"file of that name.",
	}
	root.AddCommand(
		newOpenCommand(),
		newServeCommand(),
		newListCommand(),
		newCloseCommand(),
		newPromptCommand(),
		newStatusCommand(),
		newStopCommand(),
		&cobra.Command{
			Use:    serverCommand + " STATE_HOME",
			Hidden: true,
			Args:   cobra.ExactArgs(1),
			RunE:   func(_ *cobra.Command, args []string) error { return runServer(args[0], mermaidPath) },
		},
	)

	return root
}

const servingHelp = "Print the URL and exit; the server keeps running. Markdown shows as a page, with\n" +
	"its diagrams and the files beside it. Other files show as they are, and cannot\n" +
	"run scripts.\n\n" +
	"Comments are kept in the repository's ignored .agent/margin, or outside of one in\n" +
	"$XDG_STATE_HOME/margin."

func newOpenCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "open [FILE|@ID]",
		Short:             "open a file, or the list of active documents, in the browser",
		Long:              "Open a file, or the list of active documents, in the browser.\n" + servingHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeDocument,
		RunE: func(cmd *cobra.Command, args []string) error {
			var url string
			var err error
			switch {
			case len(args) == 0:
				url, err = askServer(actionIndex, "")
			case isID(args[0]):
				url, err = askServer(actionOpenID, args[0])
			default:
				url, err = serve(args[0])
			}
			if err != nil {
				return err
			}

			if _, err := fmt.Fprintln(cmd.OutOrStdout(), url); err != nil {
				return err
			}

			inRex := os.Getenv("REX_BLOCK") != ""
			if err := openBrowser(url, os.Getenv("BROWSER"), inRex, cmd.ErrOrStderr()); err != nil {
				cmd.PrintErrf("margin: could not open a browser (%v); open the URL above\n", err)
			}

			return nil
		},
	}
}

func newServeCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "serve FILE",
		Short:             "print the URL of a file without opening the browser",
		Long:              "Give a file a URL without opening the browser.\n" + servingHelp,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			url, err := serve(args[0])
			if err != nil {
				return err
			}

			_, err = fmt.Fprintln(cmd.OutOrStdout(), url)

			return err
		},
	}
}

func newListCommand() *cobra.Command {
	var long bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "list the active documents by ID, title, and location",
		Long: "List the active documents, the newest first. An ID stays the document's own for\n" +
			"as long as the server runs.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			width := ""
			if !long {
				width = strconv.Itoa(terminalWidth(out))
			}

			listing, err := askServer(actionList, width)
			if err != nil || listing == "" {
				return err
			}

			_, err = fmt.Fprintln(out, listing)

			return err
		},
	}
	cmd.Flags().BoolVar(&long, "long", false, "show full paths and URLs")

	return cmd
}

func newCloseCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "close [FILE|@ID]...",
		Short: "retire the links of files, and keep the files",
		Long: "Retire the link of each file, and keep the file. One that has none is reported,\n" +
			"and the others still close. Without a file, pick one or more in fzf.",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeActive,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return closeDocuments(args)
			}

			table, err := askServer(actionList, strconv.Itoa(terminalWidth(cmd.OutOrStdout())-pickerMargin))
			if err != nil {
				return err
			}

			if table == "" {
				cmd.PrintErrln("margin: no active documents")
				return nil
			}

			var ids []string
			err = checkTerminal()
			if err == nil {
				ids, err = pickDocuments(table, cmd.ErrOrStderr())
			}
			if err != nil {
				return fmt.Errorf("no FILE or @ID given, and %w", err)
			}

			return closeDocuments(ids)
		},
	}
}

func newPromptCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "prompt FILE|@ID",
		Short: "print the open comments on a file as a message for an agent",
		Long: "Print the open comments on a Markdown file as a Markdown message: the path of\n" +
			"the file, and each comment with its line and the passage it is about. Without an\n" +
			"open comment it prints nothing.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeDocument,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := findDocument(args[0])
			if err != nil {
				return err
			}

			home, err := stateHome()
			if err != nil {
				return err
			}

			store := commentStore{stateHome: home}
			message, err := store.prompt(path)
			if err != nil {
				return err
			}

			if message == "" {
				cmd.PrintErrf("margin: no open comments on %s\n", args[0])
			}
			_, err = io.WriteString(cmd.OutOrStdout(), message)

			return err
		},
	}
}

func newStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "show whether the server runs, and how many documents it has",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return printReply(cmd, actionStatus)
		},
	}
}

func newStopCommand() *cobra.Command {
	var force bool

	cmd := &cobra.Command{
		Use:   "stop",
		Short: "stop the server if no document is active",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if force {
				return printReply(cmd, actionForceStop)
			}

			return printReply(cmd, actionStop)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "retire the links of all documents first")

	return cmd
}

func printReply(cmd *cobra.Command, a action) error {
	reply, err := askServer(a, "")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.OutOrStdout(), reply)

	return err
}

// serve gives the file that argument names a link, and returns its URL.
func serve(argument string) (string, error) {
	path, err := findFile(argument)
	if err != nil {
		return "", err
	}

	return askServer(actionServe, path)
}

// closeDocuments closes all documents that it can, and returns an error for each of
// the others.
func closeDocuments(arguments []string) error {
	var closed []string
	var failures []error
	for _, argument := range arguments {
		a := actionCloseID
		if !isID(argument) {
			path, err := absolute(argument)
			if err != nil {
				return err
			}

			// The file may have become a link to another document since it got its own.
			folder, name := filepath.Split(path)
			a, argument = actionClose, filepath.Join(realpath.Resolve(folder), name)
		}

		if slices.Contains(closed, argument) {
			continue
		}
		closed = append(closed, argument)

		if _, err := askServer(a, argument); err != nil {
			failures = append(failures, err)
		}
	}

	return errors.Join(failures...)
}

// isID tells an ID from the path of a file.
func isID(argument string) bool {
	return idPattern.MatchString(argument)
}

var idPattern = regexp.MustCompile(`^@[0-9]+$`)

// findDocument returns the path of the document that argument names.
func findDocument(argument string) (string, error) {
	if isID(argument) {
		return askServer(actionPromptID, argument)
	}

	return findFile(argument)
}

// findFile returns the path, without symbolic links, of the file that argument names.
func findFile(argument string) (string, error) {
	path, err := absolute(argument)
	if err != nil {
		return "", err
	}

	path = realpath.Resolve(path)
	if !isFile(path) {
		return "", cli.WithStatus(2, fmt.Errorf("%s is not a file", argument))
	}

	return path, nil
}

// absolute returns path from the root. Unlike filepath.Abs it keeps "..", which after
// a symbolic link does not lead back.
func absolute(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}

	dir, err := os.Getwd()

	return dir + "/" + path, err
}

// askServer sends a request to the user's server.
func askServer(a action, argument string) (string, error) {
	home, err := stateHome()
	if err != nil {
		return "", err
	}

	return ask(home, a, argument)
}

// stateHome returns the folder that programs keep the user's state in.
func stateHome() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Abs(dir)
	}

	home, err := os.UserHomeDir()

	return filepath.Join(home, ".local", "state"), err
}

// terminalWidth returns the columns of the terminal that out is, unless $COLUMNS says
// otherwise, or 80 when it is none.
func terminalWidth(out io.Writer) int {
	if columns, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && columns > 0 {
		return columns
	}

	if file, ok := out.(*os.File); ok {
		if columns, _, err := term.GetSize(int(file.Fd())); err == nil && columns > 0 {
			return columns
		}
	}

	return 80
}
