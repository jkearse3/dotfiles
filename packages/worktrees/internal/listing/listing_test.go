package listing_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/listing"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestTable(t *testing.T) {
	t.Parallel()

	rex, tabs := surface.Open{App: &surface.App{Name: "Rex"}}, surface.Open{App: &surface.App{Name: "Tabs"}}
	header, lines := listing.Table([]listing.Row{
		{Worktree: worktree.Worktree{Repository: "r", Name: "é"}, Status: worktree.Status{IsFree: true}},
		{Worktree: worktree.Worktree{Repository: "r", Name: "long/name"}, Status: worktree.Status{Task: "fix it"}, Open: []surface.Open{rex, tabs, tabs}},
		{Worktree: worktree.Worktree{Repository: "r", Name: "b"}, Err: errors.New("no\nCaused by:\n1: that")},
	})
	want := []string{
		"r/é          free   -",
		"r/long/name  busy   Rex, Tabs (2)  fix it",
		"r/b          error  -              no Caused by: 1: that",
	}
	if header != "WORKTREE     STATE  OPEN           TASK" || !slices.Equal(lines, want) {
		t.Errorf("got %q, %q; want %q", header, lines, want)
	}
}
