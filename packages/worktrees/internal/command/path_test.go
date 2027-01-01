package command_test

import (
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/command"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex"
)

func TestPathAfterRename(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	login := d.add(t, "login")
	d.succeed(t, "rename", "login", "auth")
	clitest.WriteFile(t, filepath.Join(login.Path, "pending"), "edit")

	env := d.env()
	env.Apps[0] = rex.App("", func(args ...string) (string, error) {
		t.Errorf("named path lookup ran rex %q", args)
		return "", nil
	})
	for _, target := range []string{"auth", "repo/auth"} {
		if target == "repo/auth" {
			d.dir = t.TempDir()
		}
		if got := clitest.Run(command.New(env), "path", target); got.Status != 0 || got.Stdout != login.Path+"\n" {
			t.Errorf("%s: got %+v, want %s", target, got, login.Path)
		}
	}
	if got := clitest.Run(command.New(env), "path", "repo/login"); got.Status == 0 || got.Stdout != "" {
		t.Errorf("missing name: %+v", got)
	}
	if diff := login.Run(t, "diff", "--ignore-working-copy", "--summary"); diff != "" {
		t.Errorf("lookup took a snapshot: %s", diff)
	}
}

func TestPathPickerInsideWorktree(t *testing.T) {
	d := newDesk(t)
	d.dir = d.add(t, "current").Path
	other := d.add(t, "two words")
	path, _ := pathToPick(t, "repo/two words")
	t.Setenv("PATH", path)

	if got := d.succeed(t, "path"); got.Stdout != other.Path+"\n" {
		t.Errorf("got %+v, want %s", got, other.Path)
	}
	d.rex.CheckChanges(t)
}
