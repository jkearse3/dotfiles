package command_test

import (
	"os"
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

func TestPathDefaultWithoutRegistration(t *testing.T) {
	d := newDesk(t)
	d.succeed(t, "repo", "remove", "repo")
	other := d.add(t, "side")
	home := t.TempDir()
	t.Setenv("HOME", home)
	folder := filepath.Join(home, ".worktrees", "_", d.repo.Path)
	for _, dir := range []string{d.repo.Path, other.Path} {
		d.dir = dir
		if got := d.succeed(t, "path", "--default"); got.Stdout != folder+"\n" {
			t.Errorf("from %s: got %+v, want %s", dir, got, folder)
		}
		if got := d.succeed(t, "path", "--default", "auth"); got.Stdout != filepath.Join(folder, "auth")+"\n" {
			t.Errorf("from %s: got %+v", dir, got)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".worktrees")); !os.IsNotExist(err) {
		t.Errorf("unexpected default folder: %v", err)
	}
	if got := d.registered(t); len(got) != 0 {
		t.Errorf("registered %v", got)
	}
}
