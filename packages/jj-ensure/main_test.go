package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestEnsure(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, repo)
	gittest.Run(t, repo, "config", "user.name", "Tess")
	gittest.Run(t, repo, "config", "user.email", "tess@example.com")
	gittest.Run(t, repo, "remote", "add", "origin", "gone")
	gittest.Run(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/heads/main")

	want := "would initialize colocated jj workspace at " + repo +
		"; would mirror jj commit identity tess@example.com (signing disabled)\n"
	if got := clitest.Run(newCommand(), "--dry-run", repo); got.Status != 0 || got.Stdout != want {
		t.Fatalf("preview: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(repo, ".jj")); err == nil {
		t.Fatal("a dry run created .jj")
	}

	// Without a path, it is about the current directory. A warning is no failure.
	t.Chdir(repo)
	got := clitest.Run(newCommand())
	if got.Status != 0 || got.Stdout != repo+"\n" || !strings.HasPrefix(got.Stderr, "jj-ensure: warning: could not determine default remote bookmark: ") {
		t.Errorf("got %+v", got)
	}

	if got := clitest.Run(newCommand(), t.TempDir()); got.Status != 1 || got.Stdout != "" || !strings.Contains(got.Stderr, "git rev-parse failed in ") {
		t.Errorf("outside Git: %+v", got)
	}
	if got := clitest.Run(newCommand(), repo, repo); got.Status != 2 {
		t.Errorf("extra argument: %+v", got)
	}
}
