package command_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/command"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// desk is where a user of worktrees sits: a repository registered as "repo", and Rex.
type desk struct {
	repo     jjtest.Checkout
	registry registry.File
	rex      *rextest.Server
	// dir is the current directory, at first that of repo.
	dir string
	// block is the pane that commands run in, at first none.
	block string
	// stdin is what the user types.
	stdin string
	// isOrphan tells whether the terminal is closed before a removal ends, and notices
	// are the messages that the user then gets.
	isOrphan bool
	notices  []string
	// afterDetach changes what Detach returns, if it is set.
	afterDetach func(command.Output) (command.Output, error)
}

func newDesk(t *testing.T, sessions ...rextest.Session) *desk {
	t.Helper()

	repo := jjtest.Init(t)
	d := &desk{
		repo:     repo,
		registry: registry.File(filepath.Join(t.TempDir(), "repositories.json")),
		rex:      rextest.New(sessions...),
		dir:      repo.Path,
	}
	d.register(t, "repo", repo.Path)

	return d
}

func (d *desk) register(t *testing.T, name, checkout string) {
	t.Helper()

	if err := d.registry.Edit(func(r *registry.Registry) error { return r.Set(name, checkout) }); err != nil {
		t.Fatal(err)
	}
}

// registered returns the registered repositories, as NAME=PATH.
func (d *desk) registered(t *testing.T) []string {
	t.Helper()

	repositories, err := d.registry.Repositories()
	if err != nil {
		t.Fatal(err)
	}

	var registered []string
	for _, r := range repositories {
		registered = append(registered, r.Name+"="+r.Checkout)
	}

	return registered
}

// env returns what commands work with at the desk.
func (d *desk) env() command.Env {
	return command.Env{
		Dir:      func() (string, error) { return realpath.Resolve(d.dir), nil },
		Registry: func() (registry.File, error) { return d.registry, nil },
		Apps:     []*surface.App{rex.App(d.block, d.rex.Run)},
		// main_test.go has the real one.
		Detach: func(args ...string) (command.Output, error) {
			dir := d.dir
			defer func() { d.dir = dir }()
			d.dir = "/"
			result := d.run(args...)
			output := command.Output{
				Stdout: result.Stdout,
				Stderr: result.Stderr,
			}
			if d.afterDetach != nil {
				return d.afterDetach(output)
			}

			return output, nil
		},
		IsOrphan: func() bool { return d.isOrphan },
		Notify:   func(message string) { d.notices = append(d.notices, message) },
	}
}

func (d *desk) run(args ...string) clitest.Result {
	root := command.New(d.env())
	root.SetIn(strings.NewReader(d.stdin))

	return clitest.Run(root, args...)
}

// succeed runs a command that has to succeed, and returns what it prints.
func (d *desk) succeed(t *testing.T, args ...string) clitest.Result {
	t.Helper()

	result := d.run(args...)
	if result.Status != 0 {
		t.Fatalf("worktrees %q: got %+v", args, result)
	}

	return result
}

// refuse runs a command that has to fail with an error that has all of want.
func (d *desk) refuse(t *testing.T, args []string, want ...string) string {
	t.Helper()

	result := d.run(args...)
	if result.Status != 1 {
		t.Errorf("worktrees %q: got %+v; want the status 1", args, result)
	}
	for _, text := range want {
		if !strings.Contains(result.Stderr, text) {
			t.Errorf("worktrees %q: got %s\nwant %s", args, result.Stderr, text)
		}
	}

	return result.Stderr
}

// script runs a command with --json and returns its result.
func (d *desk) script(t *testing.T, args ...string) operation.Result {
	t.Helper()

	output := d.run(append(args, "--json")...)
	var result operation.Result
	if err := json.Unmarshal([]byte(output.Stdout), &result); err != nil {
		t.Fatalf("worktrees %q: %v; got %+v", args, err, output)
	}
	if result.OK != (output.Status == 0) {
		t.Errorf("worktrees %q: got %+v", args, output)
	}

	return result
}

// preview returns the token that confirms the command.
func (d *desk) preview(t *testing.T, args ...string) string {
	t.Helper()

	result := d.script(t, append(args, "--dry-run")...)
	if !result.OK || result.Confirmation == "" {
		t.Fatalf("worktrees %q: got no token: %+v", args, result)
	}

	return result.Confirmation
}

// add creates the worktree name of the repository and returns its checkout.
func (d *desk) add(t *testing.T, name string) jjtest.Checkout {
	t.Helper()

	return jjtest.At(d.repo.Add(t, name))
}

// open creates a session for the worktree with this label.
func (d *desk) open(id, label string) {
	d.rex.Sessions = append(d.rex.Sessions, rextest.Session{ID: id, Label: label})
}

// workspaces returns the names of the workspaces that the repository has.
func (d *desk) workspaces(t *testing.T) string {
	t.Helper()

	return strings.Join(strings.Fields(d.repo.Run(t, "workspace", "list", "--ignore-working-copy", "-T", `name ++ "\n"`)), " ")
}

func isThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// pathWith returns PATH with a program that is this shell script.
func pathWith(t *testing.T, name, script string) string {
	t.Helper()

	bin := t.TempDir()
	path := filepath.Join(bin, name)
	clitest.WriteFile(t, path, "#!/bin/sh\n"+script)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}

	return bin + ":" + os.Getenv("PATH")
}

func TestCommandsWithoutARegistry(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	clitest.WriteFile(t, string(d.registry), "[]")
	want := "the registry " + string(d.registry) + " is invalid: it must be a JSON object"

	for _, args := range []string{"add a", "open a", "list", "list --names", "remove a", "repo list", "repo add"} {
		d.refuse(t, strings.Fields(args), "worktrees: "+want)
	}
	if got := d.script(t, "add", "a"); got.Error != operation.OperationFailed || got.Message != want {
		t.Errorf("got %+v", got)
	}
}

func TestUnusableCommandLines(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	for args, want := range map[string]string{
		"":                       "expected a command",
		"add":                    "accepts 1 arg(s), received 0",
		"add a --app rex":        "unknown flag: --app",
		"add a -o -b":            "none of the others can be",
		"list --json --names":    "none of the others can be",
		"open a --app other":     `invalid argument "other" for "--app" flag: choose from rex`,
		"rename":                 "accepts between 1 and 2 arg(s), received 0",
		"repo":                   "expected a command",
		"finish-removal unknown": "",
	} {
		result := d.run(strings.Fields(args)...)
		wantStatus := 2
		if want == "" {
			wantStatus = 1
		}
		if result.Status != wantStatus || result.Stdout != "" || !strings.Contains(result.Stderr, want) {
			t.Errorf("worktrees %s: got %+v; want %s", args, result, want)
		}
	}
}

func TestScriptsHaveToSayWhatTheyMean(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	d.dir = side.Path // This is the worktree that a user would get without a name.
	d.stdin = "y\n"

	for args, want := range map[string]operation.Code{
		"open --json":                              operation.TargetRequired,
		"rename new --json":                        operation.TargetRequired,
		"rename a/b --json":                        operation.TargetRequired,
		"reset --dry-run --json":                   operation.TargetRequired,
		"close --dry-run --json":                   operation.TargetRequired,
		"remove --dry-run --json":                  operation.TargetRequired,
		"remove side --dry-run --confirm x --json": operation.InvalidRequest,
		"reset side --json":                        operation.ConfirmationRequired,
		"close side --json":                        operation.ConfirmationRequired,
		"remove side --close --json":               operation.ConfirmationRequired,
		"reset side --confirm x --json":            operation.StaleConfirmation,
		"close side --confirm x --json":            operation.StaleConfirmation,
		"remove side --confirm x --json":           operation.StaleConfirmation,
		"remove gone --confirm x --json":           operation.StaleConfirmation,
		"remove gone --dry-run --json":             operation.OperationFailed,
	} {
		words := strings.Fields(args)
		got := d.script(t, words[:len(words)-1]...)
		if got.Error != want || got.Confirmation != "" || got.Partial {
			t.Errorf("worktrees %s: got %+v; want %s", args, got, want)
		}
	}

	// A token has the same effect in text, also an empty one.
	d.refuse(t, []string{"remove", "--confirm", "x"}, "give an explicit worktree name")
	d.refuse(t, []string{"remove", "side", "--confirm="}, "repo/side or its plan changed; preview again with --dry-run --json")
	if !isThere(side.Path) {
		t.Error("the worktree is gone")
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	other := jjtest.Init(t)
	d.register(t, "other", other.Path)
	d.add(t, "side")
	d.add(t, "feature/x")
	other.Add(t, "b")
	d.repo.Run(t, "bookmark", "create", "topic", "-r", "@")
	outside := t.TempDir()

	labels := []string{"other/b", "repo/feature/x", "repo/side"}
	inRepo := append([]string{"side"}, labels...)
	for _, tt := range []struct {
		dir, args string
		want      []string
	}{
		{d.repo.Path, "open ", inRepo},
		{d.repo.Path, "path ", inRepo},
		{d.repo.Path, "path --default ", nil},
		{d.repo.Path, "rename ", inRepo},
		{d.repo.Path, "reset ", inRepo},
		{d.repo.Path, "close --app rex ", inRepo},
		{d.repo.Path, "remove ", inRepo},
		{outside, "remove ", labels},
		{d.repo.Path, "open side ", nil},
		{d.repo.Path, "rename side ", nil},
		{d.repo.Path, "open --app ", []string{"rex"}},
		{d.repo.Path, "add a --base ", []string{"trunk()\tTrunk", "@\tCurrent revision", "@-\tParent revision", "main", "topic"}},
		{outside, "add a --base ", []string{"trunk()\tTrunk", "@\tCurrent revision", "@-\tParent revision"}},
		{d.repo.Path, "add ", nil},
		{outside, "repo rename ", []string{"repo", "other"}},
		{outside, "repo rename repo ", nil},
		{outside, "repo remove ", []string{"repo", "other"}},
	} {
		d.dir = tt.dir
		if got, _ := clitest.Complete(t, command.New(d.env()), strings.Split(tt.args, " ")...); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q; want %q", tt.args, got, tt.want)
		}
	}

	if _, directive := clitest.Complete(t, command.New(d.env()), "add", "auth", "--path", ""); directive != cobra.ShellCompDirectiveFilterDirs {
		t.Errorf("add --path should complete directories, got %v", directive)
	}

	commands, _ := clitest.Complete(t, command.New(d.env()), "")
	for i := range commands {
		commands[i], _, _ = strings.Cut(commands[i], "\t")
	}
	if want := []string{"add", "close", "list", "open", "path", "remove", "rename", "repo", "reset"}; !slices.Equal(commands, want) {
		t.Errorf("got the commands %q; want %q", commands, want)
	}

	clitest.WriteFile(t, string(d.registry), "no JSON")
	for _, args := range []string{"open ", "repo remove "} {
		if got, _ := clitest.Complete(t, command.New(d.env()), strings.Split(args, " ")...); len(got) > 0 {
			t.Errorf("%s: got %q with an invalid registry", args, got)
		}
	}
}

// A user runs these commands as the messages have them, which this finds.
var suggestion = regexp.MustCompile(`(?m)(?:with|run|again): worktrees (.*)$`)

// follow runs the command that message suggests.
func (d *desk) follow(t *testing.T, message string) clitest.Result {
	t.Helper()

	match := suggestion.FindStringSubmatch(message)
	if match == nil {
		t.Fatalf("no command in %s", message)
	}

	var args []string
	for _, word := range regexp.MustCompile(`'[^']*'|\S+`).FindAllString(match[1], -1) {
		args = append(args, strings.Trim(word, "'"))
	}

	return d.succeed(t, args...)
}

// answer is an input that says yes once it has called before.
type answer struct {
	before func()
	text   *strings.Reader
}

func (a *answer) Read(p []byte) (int, error) {
	if a.before != nil {
		a.before()
		a.before = nil
	}

	return a.text.Read(p)
}

// runWithAnswer runs a command that asks the user, who does something before they say
// yes.
func (d *desk) runWithAnswer(t *testing.T, before func(), args ...string) clitest.Result {
	t.Helper()

	root := command.New(d.env())
	root.SetIn(&answer{before, strings.NewReader("y\n")})

	return clitest.Run(root, args...)
}
