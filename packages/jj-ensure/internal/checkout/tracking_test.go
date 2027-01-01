package checkout_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jj-ensure/internal/checkout"
)

func TestTracksTheDefaultBookmark(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		// heads are the remotes with a recorded default branch.
		heads []string
		want  string
	}{
		{"one remote", []string{"upstream"}, "main@upstream"},
		{"origin before others", []string{"another", "origin", "upstream"}, "main@origin"},
		{"several without origin", []string{"another", "upstream"}, ""},
		{"none", nil, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			source, repo := newRepo(t), newRepo(t)
			for _, remote := range []string{"another", "origin", "upstream"} {
				gittest.Run(t, repo, "remote", "add", remote, source)
				gittest.Run(t, repo, "fetch", "-q", remote)
				gittest.Run(t, repo, "remote", "set-head", remote, "--delete")
			}
			for _, remote := range test.heads {
				gittest.Run(t, repo, "remote", "set-head", remote, "main")
			}

			want := "would initialize colocated jj workspace at " + repo + "; " + identity
			if test.want != "" {
				want += "; would track default remote bookmark " + test.want
			}
			checkDescribed(t, repo, want)
			ensure(t, repo)
			if got := tracked(t, repo); got != test.want {
				t.Errorf("it tracks %q; want %q", got, test.want)
			}

			// What the user untracks stays so.
			if test.want != "" {
				jjtest.At(repo).Run(t, "bookmark", "untrack", "main", "--remote", strings.TrimPrefix(test.want, "main@"))
				ensure(t, repo)
				if got := tracked(t, repo); got != "" {
					t.Errorf("a second run tracks %q", got)
				}
			}
		})
	}
}

// The workspace works without it.
func TestAFailureToTrackIsAWarning(t *testing.T) {
	source, repo := newRepo(t), newRepo(t)
	gittest.Run(t, repo, "remote", "add", "origin", source)
	gittest.Run(t, repo, "fetch", "-q", "origin")
	gittest.Run(t, repo, "remote", "set-head", "origin", "main")
	t.Setenv("PATH", jjtest.Intercept(t, `case "$*" in *'bookmark track'*) echo no >&2; exit 1 ;; esac`))

	var warnings []string
	got, err := checkout.Ensure(repo, func(err error) { warnings = append(warnings, err.Error()) })
	if got != repo || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, repo)
	}
	want := []string{"could not track default remote bookmark main@origin: jj bookmark track failed: no"}
	if !slices.Equal(warnings, want) {
		t.Errorf("it warns %q; want %q", warnings, want)
	}
}

func TestTracksABookmarkThatNeedsQuotes(t *testing.T) {
	t.Parallel()

	source, repo := newRepo(t), newRepo(t)
	gittest.Run(t, source, "branch", "-m", "v#1")
	gittest.Run(t, repo, "remote", "add", "fork+1", source)
	gittest.Run(t, repo, "fetch", "-q", "fork+1")
	gittest.Run(t, repo, "remote", "set-head", "fork+1", "v#1")

	ensure(t, repo)
	if got, want := tracked(t, repo), `"v#1"@fork+1`; got != want {
		t.Errorf("it tracks %q; want %q", got, want)
	}
}

// tracked returns the bookmarks that follow a remote.
func tracked(t *testing.T, root string) string {
	t.Helper()

	return jjtest.At(root).Run(t, "bookmark", "list", "--all-remotes", "-T", `if(tracked && remote != "git", name ++ "@" ++ remote)`)
}

func TestUnclearDefaultBookmarkIsAWarning(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	gittest.Run(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "gone"))
	gittest.Run(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/heads/main")

	const want = "could not determine default remote bookmark: git returned an unexpected remote HEAD for origin: refs/heads/main"
	for name, do := range map[string]func(string, func(error)) (string, error){
		"Describe": checkout.Describe,
		"Ensure":   checkout.Ensure,
	} {
		if _, err := os.Stat(filepath.Join(repo, ".jj")); err == nil {
			if err := os.RemoveAll(filepath.Join(repo, ".jj")); err != nil {
				t.Fatal(err)
			}
		}

		var warnings []string
		if _, err := do(repo, func(err error) { warnings = append(warnings, err.Error()) }); err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 1 || warnings[0] != want {
			t.Errorf("%s warns %q", name, warnings)
		}
	}
}
