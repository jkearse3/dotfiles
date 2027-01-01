package checkout_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

// move is a linked worktree whose repository has moved, after Git was told so.
type move struct {
	linked string
	// target and marker are the files that still have oldGitDir, which was newGitDir.
	target, marker       string
	oldGitDir, newGitDir string
}

func moveRepo(t *testing.T) move {
	t.Helper()

	repo := newRepo(t)
	linked := addWorktree(t, repo)
	ensure(t, linked)
	jjtest.At(linked).Run(t, "describe", "-m", "work")

	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(repo, moved); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, moved, "worktree", "repair", linked)

	gitDir := filepath.Join(moved, ".git", "worktrees", "linked")

	return move{
		linked:    linked,
		target:    filepath.Join(linked, ".jj", "repo", "store", "git_target"),
		marker:    filepath.Join(gitDir, "jj-ensure-target"),
		oldGitDir: filepath.Join(repo, ".git", "worktrees", "linked"),
		newGitDir: gitDir,
	}
}

func TestRepair(t *testing.T) {
	t.Parallel()

	m := moveRepo(t)
	checkDescribed(t, m.linked, "would repair eligible stale jj target from "+m.oldGitDir+" to "+m.newGitDir+
		"; post-write validation not run; "+identity)
	checkContent(t, m.target, m.oldGitDir)

	ensure(t, m.linked)
	checkContent(t, m.target, m.newGitDir)
	checkContent(t, m.marker, m.newGitDir)
	if got := jjtest.At(m.linked).Run(t, "log", "--no-graph", "-r", "@", "-T", "description"); got != "work\n" {
		t.Errorf("the working copy is %q", got)
	}
	checkDescribed(t, m.linked, "no changes: compatible jj workspace at "+m.linked)
}

// The folder that the repository was in can have a linked worktree, whose .git is a file.
func TestRepairWhenTheOldPlaceIsTaken(t *testing.T) {
	t.Parallel()

	m := moveRepo(t)
	old, _, _ := strings.Cut(m.oldGitDir, "/.git/")
	gittest.Run(t, m.linked, "worktree", "add", "-q", "--detach", old)

	ensure(t, m.linked)
	checkContent(t, m.target, m.newGitDir)
}

func checkContent(t *testing.T, path, want string) {
	t.Helper()

	got, err := os.ReadFile(path)
	if string(got) != want || err != nil {
		t.Errorf("%s has %q, %v; want %q", path, got, err, want)
	}
}

// Every other reason for jj to have a path that is gone keeps the workspace as it is.
func TestRepairRefuses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		// target and marker are what the files have instead, unless they are "".
		target, marker string
		problem        string
	}{
		{
			name:    "a folder that exists",
			target:  "/tmp",
			problem: "existing jj repository uses a different Git directory",
		},
		{
			name:    "a relative path",
			target:  "../.git",
			problem: "incompatible jj Git target is malformed",
		},
		{
			name:    "several lines",
			target:  "/gone/.git/worktrees/linked\n\n",
			problem: "incompatible jj Git target is malformed",
		},
		{
			name:    "another path than the marker",
			target:  "/gone/.git/worktrees/linked",
			problem: "stale jj target does not match this workspace's recorded attachment identity",
		},
		{
			name:    "another worktree",
			target:  "/gone/.git/worktrees/other",
			marker:  "/gone/.git/worktrees/other",
			problem: "stale jj target does not identify this Git worktree",
		},
		{
			name:    "another layout",
			target:  "/gone/repo/worktrees/linked",
			marker:  "/gone/repo/worktrees/linked",
			problem: "stale jj target cannot be tied to the current repository",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			m := moveRepo(t)
			clitest.WriteFile(t, m.target, test.target)
			if test.marker != "" {
				clitest.WriteFile(t, m.marker, test.marker)
			}

			checkRefused(t, m.linked, test.problem)
		})
	}
}

func TestRepairNeedsTheMarker(t *testing.T) {
	t.Parallel()

	m := moveRepo(t)
	if err := os.Remove(m.marker); err != nil {
		t.Fatal(err)
	}
	checkRefused(t, m.linked, "cannot establish relocation identity")

	// A link could lead to the file of another worktree.
	if err := os.Symlink(m.target, m.marker); err != nil {
		t.Fatal(err)
	}
	checkRefused(t, m.linked, "is not a regular file")
}

func TestPrimaryCheckoutIsNotRepaired(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	ensure(t, repo)
	clitest.WriteFile(t, filepath.Join(repo, ".jj", "repo", "store", "git_target"), "/gone/.git")

	checkRefused(t, repo, "existing primary jj repository is incompatible")
}

// jj can still fail with the new path. The old one shows the next run what to repair.
func TestFailedRepairPutsTheOldTargetBack(t *testing.T) {
	t.Parallel()

	m := moveRepo(t)
	if err := os.RemoveAll(filepath.Join(m.linked, ".jj", "repo", "op_store")); err != nil {
		t.Fatal(err)
	}
	clitest.WriteFile(t, m.target, m.oldGitDir+"\n")

	checkFailed(t, m.linked, "repair validation failed; restored stale target: jj ")
	checkContent(t, m.target, m.oldGitDir+"\n")
	checkContent(t, m.marker, m.oldGitDir)

	left, err := filepath.Glob(filepath.Join(filepath.Dir(m.target), ".git_target*"))
	if len(left) > 0 || err != nil {
		t.Errorf("it left %q, %v", left, strings.TrimSpace(m.target))
	}
}
