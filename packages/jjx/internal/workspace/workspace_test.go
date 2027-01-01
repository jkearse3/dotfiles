package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/workspace"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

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

func TestRemove(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	const added = "with #1"
	path := repo.Add(t, added)
	clitest.WriteFile(t, filepath.Join(path, "new"), "unsaved")

	name, err := workspace.Remove(path, true, terminal.Streams{})
	check(t, name, err, added, "")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a dry run: %v", err)
	}

	name, err = workspace.Remove(path, false, terminal.Streams{})
	check(t, name, err, added, "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if saved := repo.Run(t, "file", "show", "-r", `heads(all()) & files("new")`, "new"); saved != "unsaved" {
		t.Errorf("the repository has %q", saved)
	}

	name, err = workspace.Remove(repo.Path, true, terminal.Streams{})
	check(t, name, err, "default", "")
}
