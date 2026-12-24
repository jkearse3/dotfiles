package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// environment is an .envrc that writes a line to the file evaluated beside it. It
// fails beside a file called broken, and when it can see a Git hook's repository.
const environment = `
echo "output of ${PWD##*/}"
echo "error of ${PWD##*/}" >&2
[ ! -e broken ] && [ -z "$GIT_DIR" ] || exit 1
echo evaluated >>evaluated
`

// newWorktrees returns the primary checkout of a repository, whose environment
// direnv may evaluate, and a worktree linked to it, whose environment it may not.
func newWorktrees(t *testing.T) (primary, linked string) {
	t.Helper()

	temp := t.TempDir()
	primary, linked = filepath.Join(temp, "primary"), filepath.Join(temp, "linked")
	gittest.Init(t, primary)
	clitest.WriteFile(t, envrc(primary), environment)
	gittest.Run(t, primary, "add", ".envrc")
	gittest.Run(t, primary, "commit", "-qm", "environment")
	gittest.Run(t, primary, "worktree", "add", "-q", "--detach", linked)
	mustDirenv(t, "allow", envrc(primary))

	return primary, linked
}

// newEnrolled is newWorktrees for a repository that opted in.
func newEnrolled(t *testing.T) (primary, linked string) {
	t.Helper()

	primary, linked = newWorktrees(t)
	gittest.Run(t, primary, "config", enrollmentKey, "true")

	return primary, linked
}

func mustDirenv(t *testing.T, args ...string) {
	t.Helper()

	if err := direnv(args...); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// evaluate tries to evaluate worktree's environment, and returns how often that
// has ever succeeded.
func evaluate(t *testing.T, worktree string) int {
	t.Helper()

	_ = direnv("exec", worktree, "true")
	evaluated, err := os.ReadFile(filepath.Join(worktree, "evaluated"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}

	return strings.Count(string(evaluated), "\n")
}

// checkPrepared fails the test unless worktree's environment was evaluated once,
// and direnv may evaluate it again.
func checkPrepared(t *testing.T, worktree string) {
	t.Helper()

	if times := evaluate(t, worktree); times != 2 {
		t.Errorf("%s was evaluated %d times; want 2", worktree, times)
	}
}

// checkBlocked fails the test unless worktree's environment was never evaluated,
// and direnv may not evaluate it.
func checkBlocked(t *testing.T, worktree string) {
	t.Helper()

	if times := evaluate(t, worktree); times != 0 {
		t.Errorf("%s was evaluated %d times; want none", worktree, times)
	}
}

func TestPrepare(t *testing.T) {
	t.Parallel()

	_, linked := newEnrolled(t)

	if err := prepare(linked); err != nil {
		t.Fatal(err)
	}

	checkPrepared(t, linked)
}

func TestPrepareLeavesOtherWorktreesAlone(t *testing.T) {
	t.Parallel()

	primary, linked := newWorktrees(t)

	if err := prepare(linked); err != nil {
		t.Error(err)
	}
	checkBlocked(t, linked)

	gittest.Run(t, primary, "config", enrollmentKey, "true")
	remove(t, envrc(linked))
	if err := prepare(linked); err != nil {
		t.Errorf("without an .envrc: %v", err)
	}

	mustDirenv(t, "deny", envrc(primary))
	if err := prepare(primary); err != nil {
		t.Errorf("the primary checkout: %v", err)
	}
}

func TestPrepareRefusesAnotherEnvironment(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change func(t *testing.T, primary, linked string)
		want   string
	}{
		"blocked primary": {
			func(t *testing.T, primary, _ string) {
				t.Helper()
				clitest.WriteFile(t, envrc(primary), "echo other\n")
			},
			"primary worktree .envrc is not authorized and evaluable",
		},
		"denied primary": {
			func(t *testing.T, primary, _ string) {
				t.Helper()

				mustDirenv(t, "deny", envrc(primary))
			},
			"primary worktree .envrc is not authorized and evaluable",
		},
		"broken primary": {
			func(t *testing.T, primary, _ string) {
				t.Helper()

				clitest.WriteFile(t, filepath.Join(primary, "broken"), "")
			},
			"primary worktree .envrc is not authorized and evaluable",
		},
		"no primary": {
			func(t *testing.T, primary, _ string) {
				t.Helper()

				remove(t, envrc(primary))
			},
			"primary worktree has no .envrc",
		},
		"different content": {
			func(t *testing.T, _, linked string) {
				t.Helper()

				clitest.WriteFile(t, envrc(linked), "echo other\n")
			},
			"target .envrc differs from the authorized primary worktree",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary, linked := newEnrolled(t)
			tt.change(t, primary, linked)

			if err := prepare(linked); err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("got %v; want %q", err, tt.want)
			}
			checkBlocked(t, linked)
		})
	}
}

func TestPrepareHidesTheRepositoryOfAGitHook(t *testing.T) {
	_, linked := newEnrolled(t)
	other := filepath.Join(t.TempDir(), "other")
	gittest.Init(t, other)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))

	if err := prepare(linked); err != nil {
		t.Fatal(err)
	}

	checkPrepared(t, linked)
}

func TestPrepareShowsWhyDirenvFailed(t *testing.T) {
	primary, linked := newEnrolled(t)
	config := t.TempDir()
	clitest.WriteFile(t, filepath.Join(config, "direnv/direnv.toml"), "not TOML")
	t.Setenv("XDG_CONFIG_HOME", config)

	for name, err := range map[string]error{"prepare": prepare(linked), "requireNotDenied": requireNotDenied(primary)} {
		if err == nil || !strings.Contains(err.Error(), "direnv.toml") {
			t.Errorf("%s: got %v; want what direnv said about direnv.toml", name, err)
		}
	}
}

func TestPrepareRevokesAnEnvironmentThatFails(t *testing.T) {
	t.Parallel()

	_, linked := newEnrolled(t)
	broken := filepath.Join(linked, "broken")
	clitest.WriteFile(t, broken, "")

	err := prepare(linked)
	if err == nil || !strings.HasPrefix(err.Error(), "target .envrc failed evaluation after authorization: "+linked+"\n") {
		t.Errorf("got %v", err)
	}

	remove(t, broken)
	checkBlocked(t, linked)
}

func TestPrepareReportsAnAuthorizationItCannotRevoke(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	_, linked := newEnrolled(t)
	clitest.WriteFile(t, filepath.Join(linked, "broken"), "")
	if err := os.Mkdir(filepath.Join(data, "direnv/deny"), 0o555); err != nil {
		t.Fatal(err)
	}

	err := prepare(linked)
	if err == nil || !strings.Contains(err.Error(), "target .envrc failed evaluation after authorization: ") ||
		!strings.Contains(err.Error(), "\ncould not revoke the failed target authorization: "+linked+"\n") {
		t.Errorf("got %v", err)
	}
}
