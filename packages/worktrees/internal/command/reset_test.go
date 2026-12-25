package command_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestReset(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	clitest.WriteFile(t, filepath.Join(side.Path, "work"), "")
	side.Run(t, "commit", "-m", "work")
	side.Run(t, "bookmark", "create", "topic", "-r", "@-")
	work, trunk := side.CommitID(t, "topic"), side.CommitID(t, "trunk()")

	const plan = "Reset repo/side: move its working copy to a new change on trunk()\n"
	if got := d.succeed(t, "reset", "side", "--dry-run"); got.Stdout != plan+"Dry run; nothing changed.\n" || side.CommitID(t, "@-") != work {
		t.Errorf("got %+v", got)
	}

	if got := d.succeed(t, "reset", "side"); got.Stdout != plan {
		t.Errorf("got %+v", got)
	}
	if parent := side.CommitID(t, "@-"); parent != trunk || side.CommitID(t, "topic") != work || isThere(filepath.Join(side.Path, "work")) {
		t.Errorf("it is on %s; want %s", parent, trunk)
	}
	d.rex.CheckChanges(t)
}

func TestResetRefusesUnsavedWork(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	clitest.WriteFile(t, filepath.Join(side.Path, "work"), "")
	side.Run(t, "commit", "-m", "work")
	clitest.WriteFile(t, filepath.Join(side.Path, "more"), "")

	message := d.refuse(t, []string{"reset", "side"},
		"worktrees: refusing to reset repo/side:\n- it has work that is not in trunk() and not under a bookmark:\n",
		" (no description)\n", " work\n", "\nthen run again: worktrees reset repo/side\n")
	got := d.script(t, "reset", "side", "--dry-run")
	if got.Error != operation.Blocked || !reflect.DeepEqual(got.Blockers, []operation.Blocker{operation.UnsavedWork}) || len(got.Unsaved) != 2 || got.Confirmation != "" {
		t.Errorf("got %+v", got)
	}

	// Either command that it suggests is enough.
	_, keep, _ := strings.Cut(message, "keep it:  jj -R "+side.Path+" ")
	keep, _, _ = strings.Cut(keep, "\n")
	side.Run(t, strings.Fields(strings.Replace(keep, "NAME", "kept", 1))...)
	d.succeed(t, "reset", "side", "--dry-run")

	side.Run(t, "bookmark", "delete", "kept")
	_, drop, _ := strings.Cut(message, "drop it:  jj -R "+side.Path+" ")
	drop, _, _ = strings.Cut(drop, "\n")
	side.Run(t, strings.Fields(drop)...)
	d.succeed(t, "reset", "side")
}

func TestResetForAScript(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	side.Run(t, "commit", "-m", "work")
	side.Run(t, "bookmark", "create", "topic", "-r", "@-")
	trunk := side.CommitID(t, "trunk()")

	preview := d.script(t, "reset", "side", "--dry-run")
	if !preview.OK || preview.Current != side.CommitID(t, "@") || preview.Destination != trunk {
		t.Errorf("got %+v", preview)
	}

	// The token is for these revisions.
	side.Run(t, "bookmark", "create", "main2", "-r", "@")
	side.Run(t, "new")
	if got := d.script(t, "reset", "side", "--confirm", preview.Confirmation); got.Error != operation.StaleConfirmation {
		t.Errorf("another working copy: got %+v", got)
	}

	got := d.script(t, "reset", "side", "--confirm", d.preview(t, "reset", "side"))
	if !got.OK || !reflect.DeepEqual(got.Effects, operation.Effects{Reset: true}) || side.CommitID(t, "@-") != trunk {
		t.Errorf("got %+v", got)
	}
}
