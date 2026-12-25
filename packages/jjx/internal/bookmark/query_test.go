package bookmark_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/bookmark"
)

// stack returns a repository with a change on main for each of changes, each on the one
// before, and a new change on top. The words in a change are its bookmarks.
func stack(t *testing.T, changes ...string) jjtest.Checkout {
	t.Helper()

	repo := jjtest.Init(t)
	repo.Run(t, "new", "main")
	for _, bookmarks := range changes {
		repo.Run(t, "describe", "-m", bookmarks)
		if names := strings.Fields(bookmarks); !strings.HasPrefix(bookmarks, "no ") {
			repo.Run(t, append([]string{"bookmark", "create"}, names...)...)
		}
		repo.Run(t, "new")
	}

	return repo
}

func TestCurrent(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		changes []string
		at      string
		want    string
		problem string
	}{
		{
			name:    "the one below",
			changes: []string{"one", "two"},
			at:      "@",
			want:    "two",
		},
		{
			name:    "the one above before the one below",
			changes: []string{"one", "no bookmark", "two", "three"},
			at:      "one+",
			want:    "two",
		},
		{
			name:    "several above",
			changes: []string{"no bookmark", "two b"},
			at:      "two-",
			problem: "multiple descendant bookmarks found:\nb\ntwo",
		},
		{
			name:    "several below",
			changes: []string{"two b"},
			at:      "@",
			problem: "multiple ancestor bookmarks found:\nb\ntwo",
		},
		{
			name: "none",
			at:   "root()+ ~ main",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			repo := stack(t, test.changes...)
			if test.name == "none" {
				repo.Run(t, "new", "root()")
			} else {
				repo.Run(t, "edit", test.at)
			}

			got, err := bookmark.Current(repo.Path)
			check(t, got, err, test.want, test.problem)
		})
	}
}

// check compares what a function returned with want, or its error with problem.
func check(t *testing.T, got string, err error, want, problem string) {
	t.Helper()

	message := ""
	if err != nil {
		message = err.Error()
	}
	if got != want || !strings.Contains(message, problem) || (problem == "") != (err == nil) {
		t.Errorf("got %q, %v; want %q, %q", got, err, want, problem)
	}
}

func TestTrunk(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	got, err := bookmark.Trunk(repo.Path)
	check(t, got, err, "main", "")

	repo.Run(t, "bookmark", "create", "also", "-r", "main")
	got, err = bookmark.Trunk(repo.Path)
	check(t, got, err, "", "multiple trunk bookmarks found:\nalso\nmain")

	repo.Run(t, "bookmark", "delete", "also", "main")
	got, err = bookmark.Trunk(repo.Path)
	check(t, got, err, "", "no trunk bookmark found")
}

func TestStackGoesDownToTrunk(t *testing.T) {
	t.Parallel()

	repo := stack(t, "one", "no bookmark", "two b", "three")
	for _, test := range []struct {
		at       string
		stack    [][]string
		previous string
		problem  string
	}{
		{"@", [][]string{{"three"}, {"b", "two"}, {"one"}, {"main"}}, "", "multiple bookmarks found:\nb\ntwo"},
		{"three", [][]string{{"b", "two"}, {"one"}, {"main"}}, "one", ""},
		{"two", [][]string{{"one"}, {"main"}}, "main", ""},
		{"one", [][]string{{"main"}}, "main", ""},
	} {
		repo.Run(t, "edit", test.at)

		got, err := bookmark.Stack(repo.Path)
		if err != nil || !slices.EqualFunc(got, test.stack, slices.Equal) {
			t.Errorf("at %s: got %q, %v; want %q", test.at, got, err, test.stack)
		}
		previous, err := bookmark.Previous(repo.Path)
		check(t, previous, err, test.previous, test.problem)
	}
}

// A merge can have trunk() as its second parent.
func TestStackEndsWithTrunkThatIsNoFirstParent(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "new", "root()", "-m", "aside")
	repo.Run(t, "bookmark", "create", `"a,b"`)
	repo.Run(t, "new", `"a,b"`, "main")

	got, err := bookmark.Stack(repo.Path)
	if want := [][]string{{"a,b"}, {"main"}}; err != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestLists(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "bookmark", "create", `"sp ace"`, "both", "-r", "main")
	repo.Run(t, "git", "push", "--bookmark", "both")
	repo.Run(t, "bookmark", "track", "main", "--remote", "origin")
	repo.Run(t, "bookmark", "delete", "main")

	for name, test := range map[string]struct {
		list func(dir string) ([]string, error)
		want []string
	}{
		"Local":          {bookmark.Local, []string{"both", "sp ace"}},
		"LocalOrDeleted": {bookmark.LocalOrDeleted, []string{"both", "main", "sp ace"}},
		"Everywhere":     {bookmark.Everywhere, []string{"both", "main", "sp ace"}},
	} {
		got, err := test.list(repo.Path)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, test.want)
		}
	}
}

// The user picks from these, and may have just made a branch with Git.
func TestListsToPickFromHaveNewGitBranches(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	gittest.Run(t, repo.Path, "branch", "one")
	names, err := bookmark.LocalOrDeleted(repo.Path)
	if !slices.Contains(names, "one") || err != nil {
		t.Errorf("LocalOrDeleted: got %q, %v", names, err)
	}

	gittest.Run(t, repo.Path, "branch", "two")
	details, err := bookmark.ListDetails(repo.Path)
	if !slices.ContainsFunc(details, func(d bookmark.Details) bool { return d.Name == "two" }) || err != nil {
		t.Errorf("ListDetails: got %+v, %v", details, err)
	}
}

// tear creates the bookmark name, and moves it to two places at once.
func tear(t *testing.T, repo jjtest.Checkout, name string) {
	t.Helper()

	repo.Run(t, "new", "main", "-m", "here")
	repo.Run(t, "new", "main", "-m", "there")
	repo.Run(t, "bookmark", "create", name, "-r", "main")
	repo.Run(t, "bookmark", "move", name, "--to", "description(substring:here) ~ @")
	repo.Run(t, "bookmark", "move", name, "--to", "@", "--at-operation", "@-")
}

func TestListDetails(t *testing.T) {
	t.Parallel()

	repo := stack(t, "fine")
	repo.Run(t, "describe", "fine", "-m", "say \"it\"\n\nbody")
	tear(t, repo, "torn")
	repo.Run(t, "bookmark", "track", "main", "--remote", "origin")
	repo.Run(t, "bookmark", "delete", "main")

	got, err := bookmark.ListDetails(repo.Path)
	if err != nil {
		t.Fatal(err)
	}

	want := []bookmark.Details{
		{
			Name:     "fine",
			ChangeID: repo.Run(t, "log", "--no-graph", "-r", "fine", "-T", "change_id.short(8)"),
			CommitID: repo.CommitID(t, "fine")[:8],
			Summary:  `say "it"`,
		},
		{
			Name:     "main",
			ChangeID: "deleted",
			CommitID: "deleted",
			Summary:  "deleted bookmark",
		},
		{
			Name:     "torn",
			ChangeID: "conflicted",
			CommitID: "conflicted",
			Summary:  "conflicted bookmark",
		},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v; want %+v", got, want)
	}
}
