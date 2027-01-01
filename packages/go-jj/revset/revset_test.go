package revset_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/go-jj/revset"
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
		repo.Run(t, "bookmark", "create", revset.Symbol(name))
	}

	for _, name := range names {
		got, err := revset.Each(repo.Path, revset.Bookmark(name), "description.first_line()")
		if err != nil || !slices.Equal(got, []string{name}) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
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

func TestOneCountsRevisionsRegardlessOfFieldContents(t *testing.T) {
	t.Parallel()
	repo := jjtest.Init(t)
	repo.Run(t, "new", "main", "-m", "first\nsecond")
	if got, err := revset.One(repo.Path, "@", "description"); err != nil || got != "first\nsecond\n" {
		t.Errorf("multiline description: %q, %v", got, err)
	}
	if got, err := revset.One(repo.Path, "root()", "description"); err != nil || got != "" {
		t.Errorf("empty description: %q, %v", got, err)
	}
	if _, err := revset.One(repo.Path, "root() | @", "description.first_line()"); !errors.Is(err, revset.ErrNotOne) {
		t.Errorf("two revisions: %v", err)
	}
}
