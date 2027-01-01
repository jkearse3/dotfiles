package jj_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestWorkspaces(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	named := repo.Add(t, `a "name" #1`) // jj prints this one in quotes.
	want := []jj.Workspace{{`a "name" #1`, named}, {"default", repo.Path}, {"side", side}}

	inside := filepath.Join(side, "folder")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{repo.Path, inside} {
		if got, err := jj.Workspaces(dir); !slices.Equal(got, want) || err != nil {
			t.Errorf("%s: got %q, %v; want %q", dir, got, err, want)
		}
	}
}

func TestMainCheckout(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	side := repo.Add(t, "side")
	inside := filepath.Join(side, "deep", "folder")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{repo.Path, side, inside} {
		if got, err := jj.MainCheckout(dir); got != repo.Path || err != nil {
			t.Errorf("%s: got %s, %v; want %s", dir, got, err, repo.Path)
		}
	}

	outside := t.TempDir()
	_, err := jj.MainCheckout(outside)
	if !errors.Is(err, jj.ErrNoRepository) || !strings.HasPrefix(err.Error(), outside+" is not in a jj repository: There is no jj repo in ") {
		t.Errorf("outside a repository: got %v", err)
	}
	if _, err := jj.MainCheckout(filepath.Join(outside, "gone")); err == nil || errors.Is(err, jj.ErrNoRepository) {
		t.Errorf("in no folder: got %v", err)
	}
}

func TestDefaultPath(t *testing.T) {
	outside := jjtest.Init(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	inside := jjtest.At(filepath.Join(home, "src", "app"))
	gittest.Run(t, home, "init", "-q", inside.Path)
	inside.Run(t, "git", "init", "--colocate")

	for repo, folder := range map[jjtest.Checkout]string{
		inside:  filepath.Join(home, ".worktrees", "src", "app"),
		outside: filepath.Join(home, ".worktrees", "_", outside.Path),
	} {
		got, err := jj.DefaultWorkspaceFolder(repo.Path)
		checkDefault(t, got, err, folder, "")

		root := filepath.Join(t.TempDir(), "w")
		repo.Run(t, "workspace", "add", "--colocate", root)

		// It is the same from the new workspace.
		got, err = jj.DefaultWorkspacePath(root, "other")
		checkDefault(t, got, err, filepath.Join(folder, "other"), "")
	}

	// The path starts as the user has it, even when that is through a link.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	got, err := jj.DefaultWorkspaceFolder(inside.Path)
	checkDefault(t, got, err, filepath.Join(link, ".worktrees", "src", "app"), "")
}

func TestDefaultPathRefuses(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	for _, name := range []string{"", ".", "..", "a/b", "/"} {
		got, err := jj.DefaultWorkspacePath(repo.Path, name)
		checkDefault(t, got, err, "", "cannot name a folder under ~/.worktrees")
	}

	got, err := jj.DefaultWorkspacePath(t.TempDir(), "w")
	checkDefault(t, got, err, "", "is not in a jj repository")
}

func checkDefault(t *testing.T, got string, err error, want, problem string) {
	t.Helper()

	message := ""
	if err != nil {
		message = err.Error()
	}
	if got != want || !strings.Contains(message, problem) || (problem == "") != (err == nil) {
		t.Errorf("got %q, %v; want %q, %q", got, err, want, problem)
	}
}
