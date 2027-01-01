package bookmark_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jj-land/internal/bookmark"
)

// land plans and does a landing, and returns the bookmarks that it passes.
func land(t *testing.T, repo jjtest.Checkout, target, onto string, forget bool) ([]string, error) {
	t.Helper()

	landing, err := bookmark.PlanLanding(repo.Path, target, onto)
	if err != nil {
		return nil, err
	}

	return landing.Passed, bookmark.Land(repo.Path, landing, forget)
}

func TestLand(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, target, onto string
		passed, left       []string
	}{
		{"the whole stack", "three", "main", []string{"one", "b", "two", "three"}, []string{"main"}},
		{"a part of it", "one", "main", []string{"one"}, []string{"b", "main", "three", "two"}},
		{"a revision without a bookmark", "one+", "main", []string{"one"}, []string{"b", "main", "three", "two"}},
		{"onto another bookmark", "two", "one", []string{"b", "two"}, []string{"main", "one", "three"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			repo := stack(t, "one", "no bookmark", "two b", "three")
			want := repo.CommitID(t, test.target)

			passed, err := land(t, repo, test.target, test.onto, false)
			if err != nil || !slices.Equal(passed, test.passed) {
				t.Errorf("passed %q, %v; want %q", passed, err, test.passed)
			}
			if left, err := bookmark.Local(repo.Path); err != nil || !slices.Equal(left, test.left) {
				t.Errorf("left %q, %v; want %q", left, err, test.left)
			}
			if got := repo.CommitID(t, test.onto); got != want {
				t.Errorf("%s is at %s; want %s", test.onto, got, want)
			}
		})
	}
}

// A push deletes a deleted bookmark from the remote, but not a forgotten one.
func TestLandForgets(t *testing.T) {
	t.Parallel()

	for _, forget := range []bool{false, true} {
		repo := stack(t, "one")
		repo.Run(t, "git", "push", "--bookmark", "one")

		if _, err := land(t, repo, "one", "main", forget); err != nil {
			t.Fatal(err)
		}
		if isDeleted := repo.Run(t, "bookmark", "list", "one", "-T", `if(!remote, "deleted")`) != ""; isDeleted == forget {
			t.Errorf("forget %v: the bookmark is deleted: %v", forget, isDeleted)
		}
	}
}

// The names of the passed bookmarks are no patterns.
func TestLandDeletesOnlyWhatItPasses(t *testing.T) {
	t.Parallel()

	repo := stack(t, "one")
	repo.Run(t, "bookmark", "create", `"o*"`, `"-x"`, "-r", "one")
	repo.Run(t, "bookmark", "create", "other", "-r", "main")

	passed, err := land(t, repo, "one", "main", false)
	if want := []string{"-x", "o*", "one"}; err != nil || !slices.Equal(passed, want) {
		t.Errorf("passed %q, %v; want %q", passed, err, want)
	}
	if left, err := bookmark.Local(repo.Path); err != nil || !slices.Equal(left, []string{"main", "other"}) {
		t.Errorf("left %q, %v", left, err)
	}
}

func TestPlanLandingRefuses(t *testing.T) {
	t.Parallel()

	repo := stack(t, "one", "two")
	repo.Run(t, "new", "main", "-m", "aside")
	repo.Run(t, "bookmark", "create", "aside")
	repo.Run(t, "new", "two", "aside", "-m", "merge")
	repo.Run(t, "bookmark", "create", "merge")
	repo.Run(t, "new", "one", "main", "-m", "merge with an ancestor")
	repo.Run(t, "bookmark", "create", "merge2")
	repo.Run(t, "new", "main")

	for _, test := range []struct{ target, onto, problem string }{
		{"main", "main", "main already points to main"},
		{"one", "two", "one is not a descendant of two"},
		{"aside", "one", "aside is not a descendant of one"},
		{"one", "main@origin", "not a local bookmark: main@origin"},
		{"one", "", "not a local bookmark: "},
		{"merge", "main", "revisions to land do not form a first-parent stack"},
		{"merge2", "main", "the landed range contains a merge revision"},
		{"one | two", "main", "jj log failed"},
		{"none()", "main", "jj log failed"},
	} {
		_, err := bookmark.PlanLanding(repo.Path, test.target, test.onto)
		check(t, "", err, "", test.problem)
	}
}

func TestLandMovesBackWhenItCannotDelete(t *testing.T) {
	for _, test := range []struct{ failing, problem string }{
		{
			failing: "*'bookmark delete'*",
			problem: "bookmark cleanup failed after moving main; restored its original target: jj bookmark delete failed: no",
		},
		{
			failing: "*'bookmark delete'* | *'bookmark move'*--allow-backwards*",
			problem: "bookmark cleanup failed after moving main: jj bookmark delete failed: no; " +
				`rollback also failed: jj bookmark move exact:"main" failed: no`,
		},
	} {
		t.Run(test.failing, func(t *testing.T) {
			repo := stack(t, "one")
			landing, err := bookmark.PlanLanding(repo.Path, "one", "main")
			if err != nil {
				t.Fatal(err)
			}
			want := repo.CommitID(t, "main")
			if strings.Contains(test.failing, "move") {
				want = repo.CommitID(t, "one")
			}
			t.Setenv("PATH", jjtest.Intercept(t, `case "$*" in `+test.failing+`) echo no >&2; exit 1 ;; esac`))

			err = bookmark.Land(repo.Path, landing, false)
			check(t, "", err, "", test.problem)
			if got := repo.CommitID(t, "main"); got != want {
				t.Errorf("main is at %s; want %s", got, want)
			}
		})
	}
}

func TestOnTrunk(t *testing.T) {
	t.Parallel()

	repo := stack(t, "one", "two")
	got, err := bookmark.OnTrunk(repo.Path)
	check(t, got, err, "main", "")

	// Until a push, trunk() stays where the remote has it.
	repo.Run(t, "config", "set", "--repo", `revset-aliases."trunk()"`, "main@origin")
	if _, err := land(t, repo, "one", "main", false); err != nil {
		t.Fatal(err)
	}
	got, err = bookmark.OnTrunk(repo.Path)
	check(t, got, err, "main", "")

	repo.Run(t, "bookmark", "create", "also", "-r", "main@origin")
	got, err = bookmark.OnTrunk(repo.Path)
	check(t, got, err, "", "several local bookmarks match trunk(): also, main; pass --onto BOOKMARK")

	repo.Run(t, "bookmark", "delete", "also", "main")
	got, err = bookmark.OnTrunk(repo.Path)
	check(t, got, err, "", "no local bookmark matches the bookmarks on trunk(): main; pass --onto BOOKMARK")

	repo.Run(t, "config", "set", "--repo", `revset-aliases."trunk()"`, "root()")
	got, err = bookmark.OnTrunk(repo.Path)
	check(t, got, err, "", "no local bookmark matches the bookmarks on trunk(); pass --onto BOOKMARK")
}

func TestAdvanceTarget(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	for _, test := range []struct{ value, want, problem string }{
		{"heads(::@ & mutable())", "heads(::@ & mutable())", ""},
		{"", "", "must be a one-line revset"},
		{"one |\ntwo", "", "must be a one-line revset"},
	} {
		repo.Run(t, "config", "set", "--repo", "revsets.bookmark-advance-to", "'''"+test.value+"'''")
		got, err := bookmark.AdvanceTarget(repo.Path)
		check(t, strings.TrimSpace(got), err, test.want, test.problem)
	}
}
