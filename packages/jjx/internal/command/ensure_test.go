package command_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestEnsure(t *testing.T) {
	d := &desk{}
	repo := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, repo)
	gittest.Run(t, repo, "config", "user.name", "Tess")
	gittest.Run(t, repo, "config", "user.email", "tess@example.com")
	gittest.Run(t, repo, "remote", "add", "origin", "gone")
	gittest.Run(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/heads/main")

	d.print(t, "would initialize colocated jj workspace at "+repo+
		"; would mirror jj commit identity tess@example.com (signing disabled)\n", "ensure", "--dry-run", repo)
	if _, err := os.Stat(filepath.Join(repo, ".jj")); err == nil {
		t.Fatal("a dry run created .jj")
	}

	// Without a path, it is about the current directory. A warning is no failure.
	t.Chdir(repo)
	got := d.run("ensure")
	if got.Status != 0 || got.Stdout != repo+"\n" || !strings.HasPrefix(got.Stderr, "jjx: warning: could not determine default remote bookmark: ") {
		t.Errorf("got %+v", got)
	}

	d.fail(t, 1, "git rev-parse failed in ", "ensure", t.TempDir())
}
