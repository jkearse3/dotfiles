// Package command is the command line of margin.
package command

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
	"github.com/jkearse3/dotfiles/packages/margin/internal/comment"
	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
	"github.com/jkearse3/dotfiles/packages/margin/internal/server"
)

// Env is what the commands work with.
type Env struct {
	// Dir returns the path of the current directory.
	Dir func() (string, error)
	// MermaidPath is the script that draws Mermaid diagrams in the browser.
	MermaidPath string
}

// New returns the command margin.
func New(env Env) *cobra.Command {
	root := &cobra.Command{
		Use: "margin",
		Long: "Review local Markdown files as pages in the browser.\n\n" +
			"FILE is a path, and @ID an ID that `margin list` shows, such as @7. ./@7 is a\n" +
			"file of that name.",
	}
	root.AddCommand(
		newOpenCommand(env),
		newServeCommand(env),
		newListCommand(),
		newCloseCommand(env),
		newPromptCommand(env),
		newStatusCommand(),
		newStopCommand(),
		&cobra.Command{
			Use:    server.Command + " STATE_HOME",
			Hidden: true,
			Args:   cobra.ExactArgs(1),
			RunE:   func(_ *cobra.Command, args []string) error { return server.Run(args[0], env.MermaidPath) },
		},
	)

	return root
}

const servingHelp = "Print the URL and exit; the server keeps running. Markdown shows as a page, with\n" +
	"its diagrams and the files beside it. Other files show as they are, and cannot\n" +
	"run scripts.\n\n" +
	"Comments are kept in the repository's ignored .agent/margin, or outside of one in\n" +
	"$XDG_STATE_HOME/margin."

func newOpenCommand(env Env) *cobra.Command {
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
				url, err = askServer(server.ActionIndex, "")
			case isID(args[0]):
				url, err = askServer(server.ActionOpenID, args[0])
			default:
				url, err = env.serve(args[0])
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

func newServeCommand(env Env) *cobra.Command {
	return &cobra.Command{
		Use:               "serve FILE",
		Short:             "print the URL of a file without opening the browser",
		Long:              "Give a file a URL without opening the browser.\n" + servingHelp,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			url, err := env.serve(args[0])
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

			listing, err := askServer(server.ActionList, width)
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

func newCloseCommand(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "close [FILE|@ID]...",
		Short: "retire the links of files, and keep the files",
		Long: "Retire the link of each file, and keep the file. One that has none is reported,\n" +
			"and the others still close. Without a file, pick one or more in fzf.",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeActive,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return env.closeDocuments(args)
			}

			table, err := askServer(server.ActionList, strconv.Itoa(terminalWidth(cmd.OutOrStdout())-pickerMargin))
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

			return env.closeDocuments(ids)
		},
	}
}

func newPromptCommand(env Env) *cobra.Command {
	return &cobra.Command{
		Use:   "prompt FILE|@ID",
		Short: "print the open comments on a file as a message for an agent",
		Long: "Print the open comments on a Markdown file as a Markdown message: the path of\n" +
			"the file, and each comment with its line and the passage it is about. Without an\n" +
			"open comment it prints nothing.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeDocument,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := env.findDocument(args[0])
			if err != nil {
				return err
			}

			home, err := stateHome()
			if err != nil {
				return err
			}

			store := comment.Store{StateHome: home}
			message, err := store.Prompt(path)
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
			return printReply(cmd, server.ActionStatus)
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
				return printReply(cmd, server.ActionForceStop)
			}

			return printReply(cmd, server.ActionStop)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "retire the links of all documents first")

	return cmd
}

func printReply(cmd *cobra.Command, a server.Action) error {
	reply, err := askServer(a, "")
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.OutOrStdout(), reply)

	return err
}

// serve gives the file that argument names a link, and returns its URL.
func (e Env) serve(argument string) (string, error) {
	path, err := e.findFile(argument)
	if err != nil {
		return "", err
	}

	return askServer(server.ActionServe, path)
}

// closeDocuments closes all documents that it can, and returns an error for each of
// the others.
func (e Env) closeDocuments(arguments []string) error {
	var closed []string
	var failures []error
	for _, argument := range arguments {
		a := server.ActionCloseID
		if !isID(argument) {
			path, err := e.absolute(argument)
			if err != nil {
				return err
			}

			// The file may have become a link to another document since it got its own.
			folder, name := filepath.Split(path)
			a, argument = server.ActionClose, filepath.Join(realpath.Resolve(folder), name)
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
func (e Env) findDocument(argument string) (string, error) {
	if isID(argument) {
		return askServer(server.ActionPromptID, argument)
	}

	return e.findFile(argument)
}

// findFile returns the path, without symbolic links, of the file that argument names.
func (e Env) findFile(argument string) (string, error) {
	path, err := e.absolute(argument)
	if err != nil {
		return "", err
	}

	path = realpath.Resolve(path)
	if !document.IsFile(path) {
		return "", cli.WithStatus(2, fmt.Errorf("%s is not a file", argument))
	}

	return path, nil
}

// absolute returns path from the root. Unlike filepath.Abs it keeps "..", which after
// a symbolic link does not lead back.
func (e Env) absolute(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}

	dir, err := e.Dir()

	return dir + "/" + path, err
}

// askServer sends a request to the user's server.
func askServer(a server.Action, argument string) (string, error) {
	home, err := stateHome()
	if err != nil {
		return "", err
	}

	return server.Ask(home, a, argument)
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
