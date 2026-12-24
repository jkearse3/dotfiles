package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// repository is a repository with two checkouts, which keeps its stores in main.
type repository struct{ main, other string }

// newGit returns a Git repository with a linked worktree.
func newGit(t *testing.T) repository {
	t.Helper()

	temp := t.TempDir()
	r := repository{filepath.Join(temp, "main"), filepath.Join(temp, "linked")}
	gittest.Init(t, r.main)
	gittest.Run(t, r.main, "worktree", "add", "-q", "--detach", r.other)

	return r
}

// newJJ returns a jj repository with a second workspace. Neither is a Git worktree.
func newJJ(t *testing.T) repository {
	t.Helper()

	return newJJWith(t, "--no-colocate")
}

// newColocatedJJ is newJJ with workspaces that are Git worktrees too.
func newColocatedJJ(t *testing.T) repository {
	t.Helper()

	return newJJWith(t, "--colocate")
}

func newJJWith(t *testing.T, option string) repository {
	t.Helper()

	temp := t.TempDir()
	r := repository{filepath.Join(temp, "default"), filepath.Join(temp, "second")}
	runJJ(t, temp, "git", "init", option, r.main)
	runJJ(t, r.main, "workspace", "add", option, r.other)

	return r
}

// runJJ runs jj in dir, where it has to succeed, and returns its output.
func runJJ(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.Command("jj", args...)
	cmd.Dir = dir
	output, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		t.Fatalf("jj %q: %v: %s", args, err, exit.Stderr)
	}
	if err != nil {
		t.Fatal(err)
	}

	return string(output)
}

// pathWithOnly returns a PATH on which there is only the program called name.
func pathWithOnly(t *testing.T, name string) string {
	t.Helper()

	program, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.Symlink(program, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}

	return dir
}

func TestMainCheckout(t *testing.T) {
	t.Parallel()

	for name, newRepository := range map[string]func(t *testing.T) repository{
		"git":          newGit,
		"jj":           newJJ,
		"colocated jj": newColocatedJJ,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newRepository(t)
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(r.other, link); err != nil {
				t.Fatal(err)
			}

			for _, workspace := range []string{r.main, r.other, link} {
				if got, err := mainCheckout(workspace); err != nil || got != r.main {
					t.Errorf("mainCheckout(%q) = %q, %v; want %q", workspace, got, err, r.main)
				}
			}
		})
	}
}

func TestMainCheckoutNeedsOnlyTheRepositorysOwnProgram(t *testing.T) {
	colocated, jj := newColocatedJJ(t), newJJ(t)

	for name, r := range map[string]repository{"git": colocated, "jj": jj} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", pathWithOnly(t, name))

			if got, err := mainCheckout(r.other); err != nil || got != r.main {
				t.Errorf("got %q, %v; want %q", got, err, r.main)
			}
		})
	}
}

func TestMainCheckoutIsTheOnlyWorkspace(t *testing.T) {
	t.Parallel()

	workspace := filepath.Join(t.TempDir(), "only")
	runJJ(t, filepath.Dir(workspace), "git", "init", "--no-colocate", workspace)
	runJJ(t, workspace, "workspace", "rename", "renamed")

	if got, err := mainCheckout(workspace); err != nil || got != workspace {
		t.Errorf("got %q, %v; want %q", got, err, workspace)
	}
}

// The command's exit status tells these apart for its callers.
func TestRootFails(t *testing.T) {
	t.Parallel()

	outside := t.TempDir()
	bare, file := filepath.Join(outside, "bare.git"), filepath.Join(outside, "file")
	gittest.Run(t, outside, "init", "-q", "--bare", bare)
	clitest.WriteFile(t, file, "")
	several, none := newJJ(t), newJJ(t)
	runJJ(t, several.main, "workspace", "rename", "renamed")
	runJJ(t, none.main, "workspace", "forget", "default", "second")

	const (
		noRepository = "not inside a Git worktree or jj workspace"
		noDefault    = "multiple jj workspaces exist without a default; choose a canonical workspace"
	)

	for name, tt := range map[string]struct {
		workspace string
		status    int
		message   string
	}{
		"missing":              {file + "/none", 1, "workspace is not a directory: " + file + "/none"},
		"file":                 {file, 1, "workspace is not a directory: " + file},
		"outside a repository": {outside, 2, noRepository},
		"bare repository":      {bare, 2, noRepository},
		"several workspaces":   {several.other, 3, noDefault},
		"forgotten workspaces": {none.main, 3, noDefault},
	} {
		want := clitest.Result{
			Status: tt.status,
			Stderr: "agent-store: " + tt.message + "\n",
		}
		if got := clitest.Run(newCommand(), "root", "--workspace", tt.workspace); got != want {
			t.Errorf("%s: got %+v; want %+v", name, got, want)
		}
	}
}
