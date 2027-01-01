package command_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaces(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	path := d.repo.Add(t, "w")

	d.print(t, "would remove jj workspace w at "+path+"\n", "workspace", "remove", "--dry-run", filepath.Join(path, ".jj"))
	d.print(t, "removed jj workspace w at "+path+"\n", "workspace", "remove", path)
	if _, err := os.Stat(path); err == nil {
		t.Error("the workspace is still there")
	}
	d.fail(t, 1, d.repo.Path+" is not a workspace created by jj workspace add", "workspace", "remove", d.repo.Path)
}
