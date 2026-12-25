package revset_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// jj has to take each name for itself alone, and none of it for syntax.
func TestExactNames(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	names := []string{`plain`, `glob*`, `sp ace`, `fix/#12`, `quo"te`, `back\slash`, `a@b`, `x|y`}
	for _, name := range names {
		repo.Run(t, "new", "main", "-m", name)
		repo.Run(t, "bookmark", "create", quoted(name))
	}

	for _, name := range names {
		got, err := revset.Each(repo.Path, revset.Bookmark(name), "description.first_line()")
		if err != nil || !slices.Equal(got, []string{name}) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}

// quoted returns name as jj bookmark create takes it, which has no patterns.
func quoted(name string) string {
	pattern := revset.Exact(name)
	return pattern[len("exact:"):]
}

func TestRemoteBookmark(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	want := repo.CommitID(t, "main@origin")
	repo.Run(t, "new", "main")
	repo.Run(t, "bookmark", "move", "main", "--to", "@")

	if got, err := revset.One(repo.Path, revset.RemoteBookmark("main", "origin"), "commit_id"); got != want || err != nil {
		t.Errorf("got %s, %v; want %s", got, err, want)
	}
}

func TestOne(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	for _, set := range []string{"none()", "all()"} {
		if _, err := revset.One(repo.Path, set, "commit_id"); !errors.Is(err, revset.ErrNotOne) {
			t.Errorf("%s: got %v", set, err)
		}
	}
	if _, err := revset.One(repo.Path, "nothing", "commit_id"); err == nil || errors.Is(err, revset.ErrNotOne) {
		t.Errorf("got %v for a revision that does not exist", err)
	}
}
