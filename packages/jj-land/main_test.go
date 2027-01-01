package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// addStack adds a change for each of names, each on the one before and with a bookmark of
// that name, and a new change on top.
func addStack(t *testing.T, repo jjtest.Checkout, names ...string) {
	t.Helper()

	repo.Run(t, "new", "main")
	for _, name := range names {
		repo.Run(t, "describe", "-m", name)
		repo.Run(t, "bookmark", "create", name)
		repo.Run(t, "new")
	}
}

func TestLand(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ args, want, left string }{
		{"one", "Moved main to ONE\nDeleted bookmarks: one\n", "base main two "},
		{"one --forget", "Moved main to ONE\nForgot bookmarks: one\n", "base main two "},
		{"one --dry-run", "Would move main to ONE\nWould delete bookmarks: one\n", "base main one two "},
		{"one --dry-run --forget", "Would move main to ONE\nWould forget bookmarks: one\n", "base main one two "},
		{"one --onto base", "Moved base to ONE\nDeleted bookmarks: main, one\n", "base two "},
		{"-o main two-- --dry-run", "", ""},
		{"", "Moved main to TWO\nDeleted bookmarks: one, two\n", "base main "},
	} {
		t.Run(test.args, func(t *testing.T) {
			t.Parallel()

			repo := jjtest.Init(t)
			addStack(t, repo, "one", "two")
			repo.Run(t, "bookmark", "create", "base", "-r", "root()")
			repo.Run(t, "config", "set", "--repo", "revsets.bookmark-advance-to", "@-")
			id := func(name string) string {
				return repo.Run(t, "log", "--no-graph", "-r", name, "-T", "change_id.short()")
			}
			want := strings.NewReplacer("ONE", id("one"), "TWO", id("two")).Replace(test.want)

			got := clitest.Run(newCommand(repo.Path), strings.Fields(test.args)...)
			if want == "" {
				if got.Status != 1 || !strings.Contains(got.Stderr, "main already points to") {
					t.Errorf("got %+v", got)
				}
				return
			}
			if got.Status != 0 || got.Stdout != want {
				t.Errorf("got %+v, want %q", got, want)
			}
			if left := repo.Run(t, "bookmark", "list", "-T", `name ++ " "`); left != test.left {
				t.Errorf("left %q; want %q", left, test.left)
			}
		})
	}
}

func TestExtraArguments(t *testing.T) {
	t.Parallel()

	if got := clitest.Run(newCommand("."), "one", "two"); got.Status != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestCompletions(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "bookmark", "create", "gone", `"sp ace"`, "-r", "main")
	repo.Run(t, "git", "push", "--bookmark", "gone")
	repo.Run(t, "bookmark", "delete", "gone")

	revisions := []string{"@\tCurrent revision", "@-\tParent revision", "main", `"sp ace"`}
	local := []string{"main", "sp ace"}

	for _, test := range []struct {
		args string
		want []string
	}{
		{"", revisions},
		{"--onto", local},
	} {
		got, _ := clitest.Complete(t, newCommand(repo.Path), append(strings.Fields(test.args), "")...)
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q; want %q", test.args, got, test.want)
		}
	}
}
