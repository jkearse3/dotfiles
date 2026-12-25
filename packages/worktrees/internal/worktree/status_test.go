package worktree_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestReadStatus(t *testing.T) {
	t.Parallel()

	// Each case starts in a new worktree on trunk().
	for name, tt := range map[string]struct {
		edit    bool
		run     [][]string
		isFree  bool
		task    string
		unsaved []string
	}{
		"new":               {false, nil, true, "", nil},
		"edited":            {true, nil, false, "", []string{""}},
		"described":         {false, [][]string{{"describe", "-m", "plan\n\nmore"}}, false, "plan", []string{"plan"}},
		"committed":         {true, [][]string{{"commit", "-m", "fix"}}, false, "fix", []string{"fix"}},
		"under a bookmark":  {true, [][]string{{"commit", "-m", "one"}, {"commit", "-m", "two"}, {"bookmark", "create", `"a,b"`, "-r", "@-"}}, false, "a,b", nil},
		"above a bookmark":  {true, [][]string{{"commit", "-m", "one"}, {"bookmark", "create", "b", "-r", "@-"}, {"describe", "-m", "two"}}, false, "b", []string{"two"}},
		"odd description":   {false, [][]string{{"describe", "-m", "a\x1fb\x1ec\t\"d\" é"}}, false, "a\x1fb\x1ec\t\"d\" é", []string{"a\x1fb\x1ec\t\"d\" é"}},
		"an empty change":   {false, [][]string{{"new"}}, false, "", []string{""}},
		"on another commit": {false, [][]string{{"new", "root()"}}, true, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := jjtest.Init(t).Add(t, "side")
			if tt.edit {
				clitest.WriteFile(t, filepath.Join(path, "edited"), "")
			}
			for _, args := range tt.run {
				jjtest.At(path).Run(t, args...)
			}

			status, err := worktree.ReadStatus(worktree.Worktree{Repository: "repo", Name: "side", Path: path})
			if err != nil {
				t.Fatal(err)
			}

			var unsaved []string
			for _, r := range status.Unsaved {
				unsaved = append(unsaved, r.Summary)
				if got := jjtest.At(path).Run(t, "log", "--no-graph", "-r", r.ChangeID, "-T", "description.first_line()"); got != r.Summary {
					t.Errorf("%s leads to %q; want %q", r.ChangeID, got, r.Summary)
				}
			}
			if status.IsFree != tt.isFree || status.Task != tt.task || !reflect.DeepEqual(unsaved, tt.unsaved) {
				t.Errorf("got %t, %q, %q; want %t, %q, %q", status.IsFree, status.Task, unsaved, tt.isFree, tt.task, tt.unsaved)
			}
		})
	}
}

func TestStartOn(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	w := worktree.Worktree{Repository: "repo", Name: "side", Path: repo.Add(t, "side")}
	side := jjtest.At(w.Path)
	side.Run(t, "commit", "-m", "work")

	trunk, err := worktree.CommitID(w, worktree.Trunk)
	if err != nil {
		t.Fatal(err)
	}
	if err := worktree.StartOn(w, trunk); err != nil {
		t.Fatal(err)
	}
	if parent := side.CommitID(t, "@-"); parent != trunk || trunk != repo.CommitID(t, "main") {
		t.Errorf("it is on %s; want %s", parent, trunk)
	}

	for revset, want := range map[string]string{
		"::@":     "::@ must resolve to one revision",
		"none()":  "none() must resolve to one revision",
		"missing": "repo/side: Error: Revision `missing` doesn't exist",
	} {
		if got, err := worktree.CommitID(w, revset); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: got %s, %v; want %s", revset, got, err, want)
		}
	}
}
