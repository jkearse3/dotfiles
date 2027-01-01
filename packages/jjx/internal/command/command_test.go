package command_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/command"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// desk is where a user of jjx sits.
type desk struct {
	repo jjtest.Checkout
	// workspaceRoot is what jj util exec sets.
	workspaceRoot string
}

func newDesk(t *testing.T) *desk {
	t.Helper()

	return &desk{
		repo: jjtest.Init(t),
	}
}

func (d *desk) env() command.Env {
	return command.Env{
		Dir:           func() (string, error) { return d.repo.Path, nil },
		WorkspaceRoot: d.workspaceRoot,
	}
}

func (d *desk) run(args ...string) clitest.Result {
	return clitest.Run(command.New(d.env()), args...)
}

// fail runs a command that has to fail with the status and an error with problem.
func (d *desk) fail(t *testing.T, status int, problem string, args ...string) {
	t.Helper()

	got := d.run(args...)
	if got.Status != status || got.Stdout != "" || !strings.Contains(got.Stderr, "jjx: "+problem) {
		t.Errorf("%q: got %+v; want %d, %q", args, got, status, problem)
	}
}
