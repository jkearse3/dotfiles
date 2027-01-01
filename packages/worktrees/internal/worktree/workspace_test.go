package worktree_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestListAll(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	other := jjtest.Init(t)
	plain := t.TempDir()
	want := []worktree.Worktree{
		{"other", "b", other.Add(t, "b")},
		{"repo", "feature/x", repo.Add(t, "feature/x")},
		{"repo", "z", repo.Add(t, "z")},
	}
	if err := os.RemoveAll(repo.Add(t, "gone")); err != nil {
		t.Fatal(err)
	}

	worktrees, unreadable := worktree.ListAll([]worktree.Repository{
		{"repo", repo.Path},
		{"missing", plain + "/missing"},
		{"plain", plain},
		{"other", other.Path},
	})
	if !slices.Equal(worktrees, want) {
		t.Errorf("got %q; want %q", worktrees, want)
	}

	var reasons []string
	for _, u := range unreadable {
		reasons = append(reasons, u.Repository.Name+": "+u.Err.Error())
	}
	if want := []string{"missing: it does not exist", "plain: it is not a jj repository"}; !slices.Equal(reasons, want) {
		t.Errorf("got %q; want %q", reasons, want)
	}
}

func TestCreate(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repository := worktree.Repository{Name: "repo", Checkout: repo.Path}
	repo.Run(t, "describe", "-m", "work")

	created, err := worktree.Create(repository, "with space", "@", "", repo.Path, t.Output())
	if err != nil {
		t.Fatal(err)
	}
	if listed, err := worktree.List(repository); !slices.Equal(listed, []worktree.Worktree{created}) || err != nil {
		t.Errorf("got %+v; the repository has %+v, %v", created, listed, err)
	}
	if want := repo.CommitID(t, "@"); jjtest.At(created.Path).CommitID(t, "@-") != want {
		t.Errorf("it does not start on %s", want)
	}

	if _, err := worktree.Create(repository, "a2", "no-such-revision", "", repo.Path, t.Output()); err == nil || err.Error() != "jjx workspace add failed; see its output above" {
		t.Errorf("an unknown revision: got %v", err)
	}
	if _, err := worktree.Create(repository, "a/b", worktree.Trunk, "", repo.Path, t.Output()); err == nil {
		t.Error("a name with a slash: got no error")
	}
}

// jjx fails after jj added the workspace when it cannot prepare it.
func TestCreateReturnsWhatAFailureLeaves(t *testing.T) {
	repo := jjtest.Init(t)
	script := "#!/bin/sh\njj workspace add --name a1 '" + t.TempDir() + "/a1' && exit 1\n"
	bin := t.TempDir()
	clitest.WriteFile(t, filepath.Join(bin, "jjx"), script)
	if err := os.Chmod(filepath.Join(bin, "jjx"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	left, err := worktree.Create(worktree.Repository{Name: "repo", Checkout: repo.Path}, "a1", worktree.Trunk, "", repo.Path, t.Output())
	if err == nil || left.Label() != "repo/a1" || filepath.Base(left.Path) != "a1" {
		t.Errorf("got %+v, %v", left, err)
	}
}

func TestCheckNameIsFree(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repository := worktree.Repository{Name: "some repo", Checkout: repo.Path}
	repo.Add(t, "side")
	gone := repo.Add(t, "gone")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	if err := worktree.CheckNameIsFree(repository, "free"); err != nil {
		t.Error(err)
	}
	for name, want := range map[string]string{
		"default": "default names this repository's main checkout; choose another name",
		"side":    "some repo/side already exists; open it with: worktrees open 'some repo/side'",
	} {
		if err := worktree.CheckNameIsFree(repository, name); err == nil || err.Error() != want {
			t.Errorf("%s: got %v; want %s", name, err, want)
		}
	}

	err := worktree.CheckNameIsFree(repository, "gone")
	if err == nil {
		t.Fatal("a workspace without its folder: got no error")
	}
	message, command, _ := strings.Cut(err.Error(), "; to create it again, first run: ")
	if want := "jj still records workspace gone, but its folder, " + gone + ", no longer holds it"; message != want {
		t.Errorf("got %s; want %s", message, want)
	}
	if output, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
		t.Errorf("%s: %v\n%s", command, err, output)
	}
	if err := worktree.CheckNameIsFree(repository, "gone"); err != nil {
		t.Errorf("after %s: %v", command, err)
	}
	if worktrees := gittest.Run(t, repo.Path, "worktree", "list"); strings.Contains(worktrees, gone) {
		t.Errorf("after %s, Git has\n%s", command, worktrees)
	}
}

func TestRenameAndDelete(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repository := worktree.Repository{Name: "repo", Checkout: repo.Path}
	side := repo.Add(t, "side")
	repo.Add(t, "taken")
	w := worktree.Worktree{Repository: "repo", Name: "side", Path: side}

	if err := worktree.Rename(w, "taken"); err == nil || !strings.HasPrefix(err.Error(), "repo/side: Error: ") {
		t.Errorf("a name that is taken: got %v", err)
	}

	if err := worktree.Rename(w, "nice #1"); err != nil {
		t.Fatal(err)
	}
	renamed := worktree.Worktree{Repository: "repo", Name: "nice #1", Path: side}
	if listed, err := worktree.List(repository); !slices.Contains(listed, renamed) || err != nil {
		t.Errorf("got %+v, %v; want %+v", listed, err, renamed)
	}

	clitest.WriteFile(t, filepath.Join(side, "edited"), "")
	jjtest.At(side).Run(t, "bookmark", "create", "kept", "-r", "@")
	for _, dryRun := range []bool{true, false} {
		if err := worktree.Delete(renamed, dryRun, t.Output()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(side); (err == nil) != dryRun {
			t.Errorf("dry run %t: got %v", dryRun, err)
		}
	}
	if listed, err := worktree.List(repository); len(listed) != 1 || err != nil {
		t.Errorf("got %+v, %v", listed, err)
	}
	if files := repo.Run(t, "file", "list", "-r", "kept"); files != "edited\n" {
		t.Errorf("the bookmark has %q", files)
	}

	if err := worktree.Delete(worktree.Worktree{Path: repo.Path}, true, t.Output()); err == nil {
		t.Error("the main checkout: got no error")
	}
}
