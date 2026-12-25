package worktree_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestExpandAndDisplayHome(t *testing.T) {
	temp := t.TempDir()
	home, link := filepath.Join(temp, "real"), filepath.Join(temp, "home")
	if err := errors.Join(os.Mkdir(home, 0o755), os.Symlink(home, link)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)

	for path, want := range map[string]string{
		"~":        link,
		"~/a b":    link + "/a b",
		"/abs/~/x": "/abs/~/x",
		"a/~":      "a/~",
	} {
		if got, err := worktree.ExpandHome(path); got != want || err != nil {
			t.Errorf("ExpandHome(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
	if got, err := worktree.ExpandHome("~someone/a"); err == nil {
		t.Errorf("another user's home directory: got %q", got)
	}

	for path, want := range map[string]string{
		link:        "~",
		link + "/a": "~/a",
		home + "/a": "~/a", // jj prints it so.
		link + "2":  link + "2",
		"/abs":      "/abs",
	} {
		if got := worktree.DisplayPath(path); got != want {
			t.Errorf("DisplayPath(%q) = %q; want %q", path, got, want)
		}
	}
}
