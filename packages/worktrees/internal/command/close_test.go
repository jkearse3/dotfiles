package command_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestClose(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "other", Label: "x"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")

	const plan = "Close Rex session repo/side: 1 tab (Window 1), 2 panes\n"
	if got := d.succeed(t, "close", "side", "--dry-run"); got.Stdout != plan+plan+"Dry run; nothing changed.\n" {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t)

	if got := d.succeed(t, "close", "side", "--app", "rex"); got.Stdout != plan+plan {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckLabels(t, "x")
	if !isThere(side.Path) {
		t.Error("the folder is gone")
	}

	if got := d.succeed(t, "close", "side"); got.Stderr != "repo/side is not open in Rex; nothing to close\n" || got.Stdout != "" {
		t.Errorf("got %+v", got)
	}
}

func TestCloseTheSessionOfTheCallerLast(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")
	d.rex.Sessions = append(d.rex.Sessions, rextest.Session{ID: "main", Label: "x", Dir: d.repo.Path})
	d.dir = side.Path
	d.block = "s1/2"

	d.succeed(t, "close")
	d.rex.CheckChanges(t, "kill s2", rextest.Shown(rextest.LocalApp, "main"), "kill s1")

	// Not finding the main checkout is no reason to keep the session.
	d.rex.Sessions = []rextest.Session{{ID: "s1", Label: "repo/side"}}
	d.rex.Changes = nil
	d.rex.Fail = map[string]string{"api call client.list": "no answer"}
	if got := d.succeed(t, "close"); got.Stderr != "Could not show the main checkout: rex api call client.list failed: no answer\n" {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t, "kill s1")
}

func TestCloseForAScript(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s2", Label: "repo/side"}, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")

	preview := d.script(t, "close", "side", "--dry-run")
	want := operation.Result{
		Command:         "close",
		OK:              true,
		DryRun:          true,
		Worktree:        "repo/side",
		Path:            side.Path,
		Apps:            []string{"rex"},
		SessionsToClose: []string{"s1", "s2"},
		Confirmation:    preview.Confirmation,
		CanProceed:      new(true),
		Blockers:        []operation.Blocker{},
	}
	if !reflect.DeepEqual(preview, want) || len(preview.Confirmation) != 24 {
		t.Errorf("got %+v; want %+v", preview, want)
	}
	d.rex.CheckChanges(t)

	// The token is only for this command and these sessions, in any order.
	if got := d.script(t, "remove", "side", "--confirm", preview.Confirmation); got.Error != operation.StaleConfirmation {
		t.Errorf("remove: got %+v", got)
	}
	replaced := d.rex.Sessions[0]
	d.rex.Sessions[0].ID = "s3"
	if got := d.script(t, "close", "side", "--confirm", preview.Confirmation); got.Error != operation.StaleConfirmation || got.Message != "repo/side or its plan changed; preview again with --dry-run --json" {
		t.Errorf("another session: got %+v", got)
	}
	d.rex.CheckChanges(t)

	d.rex.Sessions[0] = replaced
	slices.Reverse(d.rex.Sessions)
	got := d.script(t, "close", "side", "--confirm", preview.Confirmation)
	if !got.OK || !reflect.DeepEqual(got.Effects, operation.Effects{Closed: []string{"s1", "s2"}}) {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckLabels(t)
}

func TestCloseReportsWhatItClosedBeforeAFailure(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "s2", Label: "repo/side"})
	d.add(t, "side")
	d.rex.Fail = map[string]string{"kill s2": "it is busy"}

	got := d.script(t, "close", "side", "--confirm", d.preview(t, "close", "side"))
	if got.Error != operation.SessionError || !got.Partial || !slices.Equal(got.Effects.Closed, []string{"s1"}) || got.Message != "rex kill s2 failed: it is busy" {
		t.Errorf("got %+v", got)
	}

	d.rex.Fail = map[string]string{"ls": "no server"}
	if got := d.script(t, "close", "side", "--dry-run"); got.Error != operation.SessionError || got.Confirmation != "" || *got.CanProceed {
		t.Errorf("got %+v", got)
	}
}
