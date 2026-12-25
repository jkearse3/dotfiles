package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestMain(m *testing.M) {
	rextest.Main()
	clitest.RunAs("worktrees", main)

	defer gittest.Isolate()()
	m.Run()
}

// program is worktrees with a home directory of its own and a rex.
type program struct {
	path string
	home string
	rex  rextest.Program
	env  []string
}

func install(t *testing.T, server *rextest.Server) program {
	t.Helper()

	home := t.TempDir()
	rex := server.Install(t)
	env := append(os.Environ(), rex.Env...)

	return program{
		path: clitest.Install(t),
		home: home,
		rex:  rex,
		env:  append(env, "HOME="+home, "PATH="+rex.Dir+":"+os.Getenv("PATH"), "REX_BLOCK=caller/1"),
	}
}

// command returns the program with args, to run in dir.
func (p program) command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(p.path, args...)
	cmd.Args[0] = "worktrees"
	cmd.Dir = dir
	cmd.Env = p.env

	return cmd
}

// run runs a command that has to succeed, and returns what it prints to stdout.
func (p program) run(t *testing.T, dir string, args ...string) string {
	t.Helper()

	var stderr strings.Builder
	cmd := p.command(dir, args...)
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("worktrees %q: %v\n%s", args, err, stderr.String())
	}

	return string(output)
}

func TestEnvironment(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	p := install(t, rextest.New())

	// Through a link, the shell has another name for the current directory.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo.Path, link); err != nil {
		t.Fatal(err)
	}
	p.env = append(p.env, "PWD="+link)

	path := strings.TrimSuffix(p.run(t, link, "new", "a1"), "\n")
	if got := p.run(t, path, "open", "a1"); got != path+"\n" {
		t.Errorf("got %q; want %s", got, path)
	}
	p.rex.Server(t).CheckLabels(t, "repo/a1")

	if _, err := os.Stat(filepath.Join(p.home, ".config", "worktrees", "repositories.json")); err != nil {
		t.Error(err)
	}

	config := t.TempDir()
	p.env = append(p.env, "XDG_CONFIG_HOME="+config)
	p.run(t, link, "repo", "add")
	if _, err := os.Stat(filepath.Join(config, "worktrees", "repositories.json")); err != nil {
		t.Error(err)
	}

	// A relative one does not count.
	p.env = append(p.env, "XDG_CONFIG_HOME=config")
	if got := p.run(t, link, "repo", "list", "--names"); got != "repo\n" {
		t.Errorf("got %q", got)
	}
}

// Closing the session of the user's shell ends the command before it is done.
func TestRemoveOutlivesItsTerminal(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	p := install(t, rextest.New(rextest.Session{ID: "caller", Label: "repo/side"}))
	p.run(t, repo.Path, "repo", "add")

	state := removeInTerminal(t, p.command(side, "remove", "--close"), func(pid int) { p.rex.EndWithSession(t, "caller", pid) })
	if status, ok := state.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGHUP {
		t.Fatalf("the command ended with %v; want it to end with its session", state)
	}

	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(side); err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the folder is still there")
		}
	}
	p.rex.Server(t).CheckLabels(t)
}

func TestRemoveStopsAtCtrlC(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	p := install(t, rextest.New(rextest.Session{ID: "caller", Label: "repo/side"}))
	p.run(t, repo.Path, "repo", "add")

	state := removeInTerminal(t, p.command(side, "remove", "--close"), func(pid int) { p.rex.InterruptAtEnd(t, "caller", pid) })
	if status, ok := state.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGINT {
		t.Errorf("the command ended with %v; want it to end by the signal, as a shell expects", state)
	}
	if err := syscall.Kill(p.rex.Server(t).Caller, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("its second half still runs: got %v", err)
	}

	// What that was running, which could be jj deleting the folder, finishes.
	for deadline := time.Now().Add(20 * time.Second); len(p.rex.Server(t).Sessions) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("rex did not finish")
		}
	}
	if _, err := os.Stat(side); err != nil {
		t.Error(err)
	}
}

func TestRemoveInTheBackgroundIgnoresCtrlC(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	p := install(t, rextest.New(rextest.Session{ID: "caller", Label: "repo/side"}))
	p.run(t, repo.Path, "repo", "add")

	cmd := exec.Command("/bin/sh", "-c", `trap "" INT; exec "$0" "$@"`, p.path, "remove", "side", "--close")
	cmd.Dir = repo.Path
	cmd.Env = p.env
	if state := removeInTerminal(t, cmd, func(pid int) { p.rex.InterruptAtEnd(t, "caller", pid) }); !state.Success() {
		t.Errorf("the command ended with %v", state)
	}
	if _, err := os.Stat(side); err == nil {
		t.Error("the folder is still there")
	}
}

// removeInTerminal runs cmd, which removes a worktree, in a process group of its own, as
// a shell does. It calls confirm with the ID of the group before it confirms the removal.
func removeInTerminal(t *testing.T, cmd *exec.Cmd, confirm func(pid int)) *os.ProcessState {
	t.Helper()

	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	// While it waits for the answer, it does not run rex.
	if _, err := bufio.NewReader(stderr).ReadString('?'); err != nil {
		t.Fatal(err)
	}
	confirm(cmd.Process.Pid)
	if _, err := io.WriteString(stdin, "y\n"); err != nil {
		t.Fatal(err)
	}

	_ = cmd.Wait() // The state has it too.

	return cmd.ProcessState
}

func TestRemoveReportsWhatItsSecondHalfDid(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	server := rextest.New(rextest.Session{ID: "caller", Label: "repo/side"})
	server.Fail = map[string]string{"block call": "no such pane"}
	server.Sessions = append(server.Sessions, rextest.Session{ID: "main", Label: "main"})
	p := install(t, server)
	p.run(t, repo.Path, "repo", "add")

	var stderr strings.Builder
	cmd := p.command(repo.Path, "remove", "side", "--close")
	cmd.Env = append(cmd.Env, "REX_BLOCK=caller/2") // The focused pane.
	cmd.Stdin = strings.NewReader("y\n")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	if want := "Could not show the main checkout: rex block call -s failed: "; !strings.Contains(stderr.String(), want) {
		t.Errorf("got %s; want %s", stderr.String(), want)
	}
	if _, err := os.Stat(side); err == nil {
		t.Error("the folder is still there")
	}
}
