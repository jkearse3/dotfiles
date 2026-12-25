package command

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/margin/internal/comment"
)

// A command starts the server with the test binary, which RunAs makes margin.
func TestMain(m *testing.M) {
	clitest.RunAs("margin", func() { cli.Main(New(env)) })
	defer gittest.Isolate()()
	m.Run()
}

// env has the commands run in the folder that t.Chdir chose, which it also sets $PWD to.
var env = Env{
	Dir: func() (string, error) { return os.Getenv("PWD"), nil },
}

// run runs a command line, which has to succeed, and returns what it prints without
// the final newline.
func run(t *testing.T, args ...string) string {
	t.Helper()

	got := clitest.Run(New(env), args...)
	if got.Status != 0 {
		t.Fatalf("margin %q: got %+v", args, got)
	}

	return strings.TrimSuffix(got.Stdout, "\n")
}

// stopAfter stops the server of $XDG_STATE_HOME when the test ends.
func stopAfter(t *testing.T) {
	t.Helper()

	t.Cleanup(func() {
		if got := clitest.Run(New(env), "stop", "--force"); got.Status != 0 {
			t.Errorf("stopping the server: got %+v", got)
		}
	})
}

// link makes path a symbolic link to target.
func link(t *testing.T, target, path string) {
	t.Helper()

	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// pathWith returns a $PATH on which a shell script called name comes first.
func pathWith(t *testing.T, name, script string) string {
	t.Helper()

	bin := t.TempDir()
	clitest.WriteFile(t, filepath.Join(bin, name), "#!/bin/sh\n"+script)
	if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
		t.Fatal(err)
	}

	return bin + string(os.PathListSeparator) + os.Getenv("PATH")
}

// get returns the page at url.
func get(t *testing.T, url string) string {
	t.Helper()

	answer, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()

	content, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	if answer.StatusCode != http.StatusOK {
		t.Fatalf("%s: got %s, %s", url, answer.Status, content)
	}

	return string(content)
}

func TestCommands(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COLUMNS", "60")
	stopAfter(t)
	opened := filepath.Join(t.TempDir(), "opened")
	t.Setenv("PATH", pathWith(t, "browser", `echo "$@" >> "`+opened+`"; echo Opened`))
	t.Setenv("BROWSER", "browser %s")

	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "plan.md"), "# Plan\n")
	clitest.WriteFile(t, filepath.Join(dir, "@1"), "a file that is named like an ID\n")
	link(t, filepath.Join(dir, "plan.md"), filepath.Join(dir, "alias.md"))
	t.Chdir(dir)

	// None of these starts the server.
	for command, want := range map[string]string{"list": "", "status": "stopped", "stop": "stopped", "stop --force": "stopped"} {
		if got := run(t, strings.Fields(command)...); got != want {
			t.Errorf("%s without a server: got %q; want %q", command, got, want)
		}
	}

	plan := run(t, "serve", "plan.md")
	if got := get(t, plan); !strings.Contains(got, "<title>Plan</title>") {
		t.Errorf("got the page %s", got)
	}
	named := run(t, "serve", "@1")
	for _, args := range [][]string{{"serve", "alias.md"}, {"open", dir + "/plan.md"}, {"open", "@1"}} {
		if got := run(t, args...); got != plan {
			t.Errorf("%q: got %s; want %s", args, got, plan)
		}
	}
	if got := run(t, "open", "./@1"); got != named {
		t.Errorf("open ./@1: got %s; want %s", got, named)
	}
	index := run(t, "open")
	if got := get(t, index); !strings.Contains(got, "Active documents") {
		t.Errorf("got the page %s", got)
	}
	if got, err := os.ReadFile(opened); err != nil || string(got) != strings.Join([]string{plan, plan, named, index, ""}, "\n") {
		t.Errorf("the browser opened\n%s%v", got, err)
	}

	folder := "…/" + filepath.Base(dir)
	if got, want := run(t, "list"), "ID  TITLE  LOCATION\n@2  @1     "+folder+"/@1\n@1  Plan   "+folder+"/plan.md"; got != want {
		t.Errorf("list: got\n%s\nwant\n%s", got, want)
	}
	if got := run(t, "list", "--long"); !strings.HasSuffix(got, "@1  Plan\n  "+dir+"/plan.md\n  "+plan) {
		t.Errorf("list --long: got\n%s", got)
	}

	if got := clitest.Run(New(env), "stop"); got.Status != 1 || !strings.Contains(got.Stderr, "margin stop --force") {
		t.Errorf("stop with documents: got %+v", got)
	}
	got := clitest.Run(New(env), "close", "@1", "@9", "@1", "gone.md", "./@1")
	if want := "margin: not registered: @9. Check margin list\nnot registered: " + dir + "/gone.md\n"; got.Status != 1 || got.Stderr != want {
		t.Errorf("close: got %+v; want %s", got, want)
	}
	if got := run(t, "status"); !strings.HasSuffix(got, " — 0 registered") {
		t.Errorf("status: got %s", got)
	}
	if got := run(t, "stop") + run(t, "status"); got != "stoppedstopped" {
		t.Errorf("stop and status: got %s", got)
	}
}

// A document keeps its link when its file becomes a symbolic link to another one. However
// its path is typed, closing it must not close the other.
func TestCloseAReplacedFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	dir, alias := t.TempDir(), filepath.Join(t.TempDir(), "alias")
	link(t, dir, alias)
	t.Chdir(dir)
	clitest.WriteFile(t, "kept.md", "# Kept\n")
	run(t, "serve", "kept.md")

	for _, path := range []string{"plan.md", "./plan.md", alias + "/plan.md", alias + "/../" + filepath.Base(dir) + "/plan.md"} {
		clitest.WriteFile(t, "plan.md", "# Plan\n")
		run(t, "serve", "plan.md")
		if err := os.Remove("plan.md"); err != nil {
			t.Fatal(err)
		}
		link(t, "kept.md", "plan.md")

		run(t, "close", path, "plan.md")
		if got := run(t, "list", "--long"); strings.Contains(got, "plan.md") || !strings.Contains(got, "@1  Kept") {
			t.Errorf("close %s: got the list\n%s", path, got)
		}

		if err := os.Remove("plan.md"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCloseInADeletedFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	dir := filepath.Join(t.TempDir(), "notes")
	path := filepath.Join(dir, "plan.md")
	clitest.WriteFile(t, path, "")
	run(t, "serve", path)

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	run(t, "close", path)
	if got := run(t, "status"); !strings.HasSuffix(got, " — 0 registered") {
		t.Errorf("got %s", got)
	}
}

func TestCommandsRefuse(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()

	for _, tt := range []struct {
		args   []string
		status int
		want   string
	}{
		{[]string{"serve", dir}, 2, dir + " is not a file"},
		{[]string{"prompt", dir + "/gone.md"}, 2, dir + "/gone.md is not a file"},
		{[]string{"open", "@1"}, 1, "not registered: @1"},
		{[]string{"close", "@1"}, 1, "not registered: @1"},
	} {
		if got := clitest.Run(New(env), tt.args...); got.Status != tt.status || got.Stderr != "margin: "+tt.want+"\n" {
			t.Errorf("%q: got %+v", tt.args, got)
		}
	}

	if got := clitest.Run(New(env), "close"); got.Status != 0 || got.Stderr != "margin: no active documents\n" {
		t.Errorf("close: got %+v", got)
	}
}

func TestPromptCommand(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "This is the plan.\n")

	if got := clitest.Run(New(env), "prompt", path); got != (clitest.Result{Stderr: "margin: no open comments on " + path + "\n"}) {
		t.Errorf("without a comment: got %+v", got)
	}

	change, err := comment.ParseChange([]byte(`{"action": "add", "comment": {"quote": "the plan", "body": "Which one?"}}`))
	if err != nil {
		t.Fatal(err)
	}
	store := comment.Store{StateHome: state}
	if _, err := store.Change(path, change.Apply); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "prompt", path); !strings.HasSuffix(got, "1. Line 1:\n   > the plan\n   Which one?") {
		t.Errorf("got %s", got)
	}

	stopAfter(t)
	run(t, "serve", path)
	if got := run(t, "prompt", "@1"); !strings.Contains(got, path) {
		t.Errorf("by ID: got %s", got)
	}
}

func TestOpenWithoutABrowser(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("BROWSER", filepath.Join(t.TempDir(), "gone"))
	stopAfter(t)

	got := clitest.Run(New(env), "open")
	if got.Status != 0 || !strings.HasPrefix(got.Stdout, "http://localhost:") || !strings.HasSuffix(got.Stderr, "open the URL above\n") {
		t.Errorf("got %+v", got)
	}
}

func TestCompletion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	dir := t.TempDir()
	for _, name := range []string{"plan", "other"} {
		clitest.WriteFile(t, filepath.Join(dir, name+".md"), "# The "+name+"\n")
		run(t, "serve", filepath.Join(dir, name+".md"))
	}

	const files, noFiles = cobra.ShellCompDirectiveDefault, cobra.ShellCompDirectiveNoFileComp
	plan, other := "@1\tThe plan", "@2\tThe other"
	for _, tt := range []struct {
		args string
		want []string
		or   cobra.ShellCompDirective
	}{
		{"open @", []string{other, plan}, files},
		{"prompt @1", []string{plan}, files},
		{"open ", nil, files},
		{"open @1 ", nil, noFiles},
		{"serve @", nil, files},
		{"serve plan.md ", nil, noFiles},
		{"close ", []string{other, plan}, files},
		{"close @2 @", []string{plan}, files},
		{"close pl", nil, files},
		{"status ", nil, noFiles},
	} {
		got, or := clitest.Complete(t, New(env), strings.Split(tt.args, " ")...)
		if !slices.Equal(got, tt.want) || or != tt.or {
			t.Errorf("%s: got %q, %d; want %q, %d", tt.args, got, or, tt.want, tt.or)
		}
	}
}

func TestCommandsShareAServer(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	margin := clitest.Install(t)
	dir := t.TempDir()

	var commands sync.WaitGroup
	urls := make([]string, 8)
	for i := range urls {
		path := filepath.Join(dir, strconv.Itoa(i)+".md")
		clitest.WriteFile(t, path, "")
		commands.Go(func() {
			url, err := exec.Command(margin, "serve", path).Output()
			if err != nil {
				t.Error(err)
			}
			urls[i] = string(url)
		})
	}
	commands.Wait()

	origin := regexp.MustCompile(`^http://localhost:\d+/`)
	for _, url := range urls {
		if got, want := origin.FindString(url), origin.FindString(urls[0]); got == "" || got != want {
			t.Errorf("got the server %q; want %q", got, want)
		}
	}
	if got := run(t, "status"); !strings.HasSuffix(got, " — 8 registered") {
		t.Errorf("got %s", got)
	}
}

func TestServerThatWasKilled(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "# Plan\n")
	before := run(t, "serve", path)

	_, rest, _ := strings.Cut(run(t, "status"), "(PID ")
	digits, _, _ := strings.Cut(rest, ")")
	pid, err := strconv.Atoi(digits)
	if err != nil {
		t.Fatal(err)
	}
	// It is a child of this process, since the command ran in it.
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if _, err := syscall.Wait4(pid, nil, 0, nil); err != nil {
		t.Fatal(err)
	}

	if got := run(t, "status"); got != "stopped" {
		t.Errorf("status: got %s", got)
	}
	after := run(t, "serve", path)
	if got := get(t, after); after == before || !strings.Contains(got, "<title>Plan</title>") {
		t.Errorf("got the page %s at %s", got, after)
	}
}

// A program that the server runs may leave another one running, such as Git its
// file monitor. That must not keep the server's lock.
func TestServerDoesNotShareItsLock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PATH", pathWith(t, "agent-store", `
sleep 20 > /dev/null 2>&1 &
echo $! > "`+dir+`/pid"
echo "`+dir+`"
`))
	clitest.WriteFile(t, filepath.Join(dir, ".git"), "")
	clitest.WriteFile(t, filepath.Join(dir, "plan.md"), "")

	url := run(t, "serve", filepath.Join(dir, "plan.md"))
	get(t, url+"?margin=comments")
	pid, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("kill", strings.TrimSpace(string(pid))).Run() })

	run(t, "stop", "--force")
	if got := run(t, "status"); got != "stopped" {
		t.Errorf("got %s", got)
	}
}

func TestCloseWithoutATerminal(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stopAfter(t)
	t.Setenv("PATH", pathWith(t, "fzf", "echo '@1  Plan'"))
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "")
	run(t, "serve", path)

	command := exec.Command(clitest.Install(t), "close")
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // A new session has no terminal.
	_, err := command.Output()
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		t.Fatalf("got the error %v; want an exit status", err)
	}
	if exit.ExitCode() != 1 || !strings.HasPrefix(string(exit.Stderr), "margin: no FILE or @ID given, and there is no terminal") {
		t.Errorf("got %v, %s", err, exit.Stderr)
	}
	if got := run(t, "status"); !strings.HasSuffix(got, " — 1 registered") {
		t.Errorf("got %s", got)
	}
}
