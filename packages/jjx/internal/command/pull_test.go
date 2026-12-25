package command_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestPullActsOnTheWorkspaceOfJJ(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	teammate := d.repo.Clone(t)
	teammate.Publish(t, "main", "theirs", "main")

	d.workspaceRoot = d.repo.Path
	d.repo = jjtest.At(t.TempDir())
	if got := d.run("pull"); got.Status != 0 || !strings.Contains(got.Stderr, "main@origin") {
		t.Errorf("got %+v", got)
	}

	d.workspaceRoot = ""
	d.fail(t, 1, "jj log failed: Error: There is no jj repo", "pull")
}
