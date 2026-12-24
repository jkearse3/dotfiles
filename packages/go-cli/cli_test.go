package cli_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestMain(m *testing.M) {
	clitest.RunAs("demo", func() { cli.Main(newDemo()) })
	m.Run()
}

// long does not fit beside a command in a terminal of 80 columns.
const long = "enter a directory, which has to exist, from the one that --from names or else from here"

// newDemo returns a command with a subcommand of every kind: greet succeeds, fail
// fails, enter takes a directory, and group only groups.
func newDemo() *cobra.Command {
	root := &cobra.Command{
		Use:     "demo",
		Version: "1",
	}
	enter := &cobra.Command{
		Use:               "enter",
		Short:             long,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: cli.CompleteDir,
		RunE:              func(*cobra.Command, []string) error { return nil },
	}
	enter.Flags().String("from", "", "the directory to leave")
	enter.Flags().String("as", "", "the name to use")
	_ = enter.MarkFlagDirname("from")
	group := &cobra.Command{
		Use:   "group",
		Short: "group commands",
	}
	group.AddCommand(&cobra.Command{
		Use:   "add",
		Short: "add to it",
		RunE:  func(*cobra.Command, []string) error { return nil },
	})
	root.AddCommand(
		enter,
		group,
		&cobra.Command{
			Use:   "fail",
			Short: "fail -- on purpose",
			RunE:  func(*cobra.Command, []string) error { return errors.New("it broke") },
		},
		&cobra.Command{
			Use:   "greet",
			Short: "say hello",
			RunE: func(cmd *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "hello")
				return err
			},
		},
		&cobra.Command{
			Use:   "set-up",
			Short: "fail before it runs",
			PreRunE: func(*cobra.Command, []string) error {
				return errors.New("nothing to set up")
			},
			RunE: func(*cobra.Command, []string) error { return nil },
		},
		&cobra.Command{
			Use:   "refuse",
			Short: "fail in its own way",
			RunE: func(*cobra.Command, []string) error {
				return fmt.Errorf("refused: %w", cli.WithStatus(3, errors.New("too many")))
			},
		},
	)

	return root
}

func TestRun(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		args string
		want clitest.Result
	}{
		{"greet", clitest.Result{Stdout: "hello\n"}},
		{"--version", clitest.Result{Stdout: "demo version 1\n"}},
		{"group add", clitest.Result{}},
	} {
		t.Run(tt.args, func(t *testing.T) {
			t.Parallel()

			if got := clitest.Run(newDemo(), strings.Fields(tt.args)...); got != tt.want {
				t.Errorf("got %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestRunReportsAFailure(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]clitest.Result{
		"fail": {
			Status: 1,
			Stderr: "demo: it broke\n",
		},
		"refuse": {
			Status: 3,
			Stderr: "demo: refused: too many\n",
		},
		"set-up": {
			Status: 1,
			Stderr: "demo: nothing to set up\n",
		},
	} {
		if got := clitest.Run(newDemo(), command); got != want {
			t.Errorf("%s: got %+v; want %+v", command, got, want)
		}
	}
}

// Cobra takes such an error for a request for help.
func TestRunReportsAFailureToParseHelp(t *testing.T) {
	t.Parallel()

	root := &cobra.Command{
		Use: "demo",
		RunE: func(*cobra.Command, []string) error {
			return (&cobra.Command{}).ParseFlags([]string{"--help"})
		},
	}
	if got := clitest.Run(root); got.Status != 1 || got.Stderr != "demo: pflag: help requested\n" {
		t.Errorf("got %+v", got)
	}
}

func TestRunTwice(t *testing.T) {
	t.Parallel()

	for _, args := range []string{"greet", "group", "fail", cobra.ShellCompRequestCmd + " gr"} {
		root := newDemo()
		first := clitest.Run(root, strings.Fields(args)...)
		if second := clitest.Run(root, strings.Fields(args)...); second != first {
			t.Errorf("%s: got %+v; want %+v again", args, second, first)
		}
	}
}

func TestRunRefusesACommandLine(t *testing.T) {
	t.Parallel()

	for args, message := range map[string]string{
		"":             "expected a command",
		"group":        "expected a command",
		"nope":         `unknown command "nope" for "demo"`,
		"help":         `unknown command "help" for "demo"`,
		"group nope":   `unknown command "nope" for "demo group"`,
		"greet extra":  `unknown command "extra" for "demo greet"`,
		"greet --nope": "unknown flag: --nope",
		"enter":        "accepts 1 arg(s), received 0",
	} {
		t.Run(args, func(t *testing.T) {
			t.Parallel()

			got := clitest.Run(newDemo(), strings.Fields(args)...)
			if got.Status != 2 || got.Stdout != "" ||
				!strings.HasPrefix(got.Stderr, "Usage:\n  demo") || !strings.HasSuffix(got.Stderr, "\ndemo: "+message+"\n") {
				t.Errorf("got %+v; want exit 2 and the usage above %q", got, message)
			}
		})
	}
}

func TestRunShowsHelp(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]string{
		"--help":       "Available Commands:",
		"greet --help": "say hello",
	} {
		got := clitest.Run(newDemo(), strings.Fields(args)...)
		if got.Status != 0 || got.Stderr != "" || !strings.Contains(got.Stdout, want) {
			t.Errorf("demo %s: got %+v; want %q", args, got, want)
		}
	}
}

// Cobra runs only the nearest PersistentPreRunE, so one may call its parent's.
func TestWithStatusThroughAnotherHook(t *testing.T) {
	t.Parallel()

	errNoRepository := errors.New("no repository")
	for name, tt := range map[string]struct {
		inner error
		outer func(error) error
		want  int
	}{
		"status of the inner hook": {
			cli.WithStatus(3, errNoRepository),
			func(err error) error { return err },
			3,
		},
		"status of the outer hook": {
			errNoRepository,
			func(err error) error {
				if errors.Is(err, errNoRepository) {
					return cli.WithStatus(3, err)
				}

				return err
			},
			3,
		},
		"error the outer hook ignores": {
			errNoRepository,
			func(error) error { return nil },
			0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := &cobra.Command{
				Use:               "demo",
				PersistentPreRunE: func(*cobra.Command, []string) error { return tt.inner },
			}
			root.AddCommand(&cobra.Command{
				Use: "sub",
				PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
					return tt.outer(root.PersistentPreRunE(cmd, args))
				},
				RunE: func(*cobra.Command, []string) error { return nil },
			})

			want := clitest.Result{Status: tt.want}
			if tt.want != 0 {
				want.Stderr = "demo: no repository\n"
			}
			if got := clitest.Run(root, "sub"); got != want {
				t.Errorf("got %+v; want %+v", got, want)
			}
		})
	}
}

func TestWithStatusKeepsTheError(t *testing.T) {
	t.Parallel()

	if err := cli.WithStatus(3, nil); err != nil {
		t.Errorf("WithStatus(3, nil) = %#v; want nil", err)
	}
	if err := cli.WithStatus(3, fs.ErrNotExist); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WithStatus(3, fs.ErrNotExist) = %#v, which hides the error", err)
	}
}

func TestDir(t *testing.T) {
	t.Parallel()

	current, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, current},
		{[]string{""}, current},
		{[]string{"somewhere", "else"}, "somewhere"},
	} {
		if got, err := cli.Dir(tt.args); err != nil || got != tt.want {
			t.Errorf("Dir(%q) = %q, %v; want %q", tt.args, got, err, tt.want)
		}
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	const none, dirs = cobra.ShellCompDirectiveNoFileComp, cobra.ShellCompDirectiveFilterDirs

	for _, tt := range []struct {
		args       []string
		candidates []string
		directive  cobra.ShellCompDirective
	}{
		{[]string{"g"}, []string{"greet\tsay hello", "group\tgroup commands"}, none},
		{[]string{"nope", ""}, nil, none},
		{[]string{"group", ""}, []string{"add\tadd to it"}, none},
		{[]string{"greet", ""}, nil, none},
		{[]string{"enter", ""}, nil, dirs},
		{[]string{"enter", "here", ""}, nil, none},
		{[]string{"enter", "--from", ""}, nil, dirs},
		{[]string{"enter", "--as", ""}, nil, none},
		{[]string{"enter", "--as="}, nil, none},
	} {
		candidates, directive := clitest.Complete(t, newDemo(), tt.args...)
		if !slices.Equal(candidates, tt.candidates) || directive != tt.directive {
			t.Errorf("completing %q: got %q, %d; want %q, %d",
				tt.args, candidates, directive, tt.candidates, tt.directive)
		}
	}
}
