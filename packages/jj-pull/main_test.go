package main

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestPullActsOnTheWorkspaceOfJJ(t *testing.T) {
	t.Parallel()
	repo := jjtest.Init(t)
	teammate := repo.Clone(t)
	teammate.Publish(t, "main", "theirs", "main")
	if got := clitest.Run(newCommand(repo.Path)); got.Status != 0 || !strings.Contains(got.Stderr, "main@origin") {
		t.Errorf("got %+v", got)
	}
	if got := clitest.Run(newCommand(t.TempDir())); got.Status != 1 || !strings.Contains(got.Stderr, "jj log failed: Error: There is no jj repo") {
		t.Errorf("outside a checkout: %+v", got)
	}
	if got := clitest.Run(newCommand(repo.Path), "unexpected"); got.Status != 2 {
		t.Errorf("extra argument: %+v", got)
	}
}
