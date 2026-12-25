package command_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestWorkspaces(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	clitest.WriteFile(t, filepath.Join(d.repo.Path, ".worktreeinclude"), ".env\n")
	clitest.WriteFile(t, filepath.Join(d.repo.Path, ".gitignore"), ".env\n")
	d.repo.Run(t, "new")
	clitest.WriteFile(t, filepath.Join(d.repo.Path, ".env"), "local")

	path := filepath.Join(t.TempDir(), "w")
	d.print(t, path+"\n", "workspace", "add", "-r", "@-", path)
	if content, err := os.ReadFile(filepath.Join(path, ".env")); string(content) != "local" || err != nil {
		t.Errorf("the workspace was not prepared: %q, %v", content, err)
	}
	d.fail(t, 1, "jj workspace add failed: exit status 1\n", "workspace", "add", path)

	d.print(t, "would remove jj workspace w at "+path+"\n", "workspace", "remove", "--dry-run", filepath.Join(path, ".jj"))
	d.print(t, "removed jj workspace w at "+path+"\n", "workspace", "remove", path)
	if _, err := os.Stat(path); err == nil {
		t.Error("the workspace is still there")
	}
	d.fail(t, 1, d.repo.Path+" is not a workspace created by jj workspace add", "workspace", "remove", d.repo.Path)

	folder := filepath.Join(os.Getenv("HOME"), ".worktrees", "_", d.repo.Path)
	d.print(t, folder+"\n", "workspace", "path")
	d.print(t, filepath.Join(folder, "w")+"\n", "workspace", "path", "w")
}
