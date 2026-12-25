package jj_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
