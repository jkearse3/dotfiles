package worktree_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestIsName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"login": true, "a.b": true, "with space": true, "é": true, "...": true, "a-": true,
		"": false, ".": false, "..": false, "-a": false, "a/b": false, "/": false,
	} {
		if got := worktree.IsName(name); got != want {
			t.Errorf("%q: got %t; want %t", name, got, want)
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
		if got, err := worktree.MainCheckout(dir); got != repo.Path || err != nil {
			t.Errorf("%s: got %s, %v; want %s", dir, got, err, repo.Path)
		}
	}

	outside := t.TempDir()
	_, err := worktree.MainCheckout(outside)
	if !errors.Is(err, worktree.ErrNoRepository) || !strings.HasPrefix(err.Error(), outside+" is not in a jj repository: There is no jj repo in ") {
		t.Errorf("outside a repository: got %v", err)
	}
	if _, err := worktree.MainCheckout(filepath.Join(outside, "gone")); err == nil || errors.Is(err, worktree.ErrNoRepository) {
		t.Errorf("in no folder: got %v", err)
	}
}

func TestFind(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	unregistered := jjtest.Init(t)
	side := repo.Add(t, "side")
	outside := t.TempDir()
	repositories := []worktree.Repository{{"repo", repo.Path}, {"gone", outside + "/gone"}}
	worktrees := []worktree.Worktree{{"other", "side", "/other"}, {"repo", "feature/x", "/x"}, {"repo", "side", side}}

	for _, tt := range []struct{ reference, dir, want string }{
		{"side", repo.Path, "repo/side"},
		{"side", side, "repo/side"},
		{"other/side", repo.Path, "other/side"},
		{"repo/feature/x", outside, "repo/feature/x"},
	} {
		if got, err := worktree.Find(tt.reference, tt.dir, worktrees, repositories); got.Label() != tt.want || err != nil {
			t.Errorf("%s in %s: got %+v, %v; want %s", tt.reference, tt.dir, got, err, tt.want)
		}
	}

	for _, tt := range []struct{ reference, dir, want string }{
		{"missing", repo.Path, "no worktree repo/missing; create it with: worktrees new NAME"},
		{"repo/", repo.Path, `invalid worktree "repo/": give NAME or REPO/NAME`},
		{"../side", repo.Path, `invalid worktree "../side": give NAME or REPO/NAME`},
		{"side", unregistered.Path, unregistered.Path + " is not registered, so its worktrees are not managed; register it with: worktrees repo add"},
		{"side", outside, "; outside a repository, give REPO/NAME"},
	} {
		_, err := worktree.Find(tt.reference, tt.dir, worktrees, repositories)
		if err == nil || !strings.HasSuffix(err.Error(), tt.want) {
			t.Errorf("%s in %s: got %v; want %s", tt.reference, tt.dir, err, tt.want)
		}
		if errors.Is(err, worktree.ErrNotFound) != (tt.reference == "missing") {
			t.Errorf("%s: got %#v", tt.reference, err)
		}
	}
}
