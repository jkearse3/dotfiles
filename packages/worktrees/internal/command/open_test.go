package command_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestOpen(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")
	d.block = "elsewhere/1"

	for _, args := range [][]string{{"open", "side"}, {"open", "repo/side", "--app", "rex", "--app", "rex"}} {
		d.rex.Changes = nil
		if got := d.succeed(t, args...); got.Stdout != side.Path+"\n" {
			t.Errorf("got %+v; want %s", got, side.Path)
		}
		d.rex.CheckChanges(t, rextest.Shown(rextest.LocalApp, "s1"))
	}

	d.rex.Changes = nil
	if got := d.succeed(t, "open", "side", "-b"); got.Stderr != "repo/side is already open in Rex\n" {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t)

	d.rex.Sessions = nil
	if got := d.succeed(t, "open", "side", "-b"); got.Stderr != "Created Rex session repo/side\n" {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t, "new repo/side --cwd "+side.Path+" --json")
}

func TestOpenOutsideOfRex(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.add(t, "side")

	d.refuse(t, []string{"open", "side"}, "worktrees: not running in Rex; choose an app with --app (rex)\n")
	d.rex.CheckChanges(t)

	d.succeed(t, "open", "side", "--app", "rex")
	d.rex.CheckLabels(t, "repo/side")

	if got := d.script(t, "open", "side"); !got.OK || len(got.Effects.Focused) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestOpenWithoutAnAppToShowItIn(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	d.rex.Apps = nil

	result := d.succeed(t, "open", "side", "--app", "rex")
	if want := "Created Rex session repo/side\nNo Rex app on this machine to show session repo/side in\n"; result.Stderr != want || result.Stdout != side.Path+"\n" {
		t.Errorf("got %+v; want %s", result, want)
	}

	got := d.script(t, "open", "side")
	want := []operation.Session{{App: "rex", ID: d.rex.Sessions[0].ID, IsFocused: new(false)}}
	if !got.OK || !reflect.DeepEqual(got.Sessions, want) || !reflect.DeepEqual(got.Effects, operation.Effects{}) {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestOpenReportsWhatItDidBeforeAFailure(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.add(t, "side")
	d.rex.Fail = map[string]string{"api call client.perform": "the app is gone"}

	got := d.script(t, "open", "side")
	id := d.rex.Sessions[0].ID
	wantSessions := []operation.Session{{App: "rex", ID: id, IsCreated: true}}
	if got.Error != operation.SessionError || !got.Partial || !reflect.DeepEqual(got.Sessions, wantSessions) ||
		!reflect.DeepEqual(got.Effects, operation.Effects{CreatedSessions: []string{id}}) {
		t.Errorf("got %+v", got)
	}

	// Where the session is in the list is no reason to fail.
	d.rex.Fail = map[string]string{"block call": "no such pane"}
	d.rex.Sessions = []rextest.Session{{ID: "main", Label: "main", Dir: d.repo.Path}}
	result := d.succeed(t, "open", "side", "--app", "rex")
	if want := "Could not place repo/side below the main checkout: rex block call -s failed: no such pane\n"; !strings.HasPrefix(result.Stderr, want) {
		t.Errorf("got %+v; want %s", result, want)
	}
}

func TestOpenRefusesALongLabelOnlyForANewSession(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	name := strings.Repeat("é", 63)
	d.add(t, name)

	message := d.refuse(t, []string{"open", name, "--app", "rex"},
		"is 131 bytes; Rex session labels hold at most 128, so give it a name of at most 123 bytes with: worktrees rename 'repo/")
	d.rex.CheckChanges(t)

	d.follow(t, strings.Replace(message, " NEW", " short", 1))
	d.succeed(t, "open", "short", "--app", "rex")

	long := strings.Repeat("r", 128)
	d.register(t, "repo", d.repo.Path+"/gone")
	d.register(t, long, d.repo.Path)
	d.refuse(t, []string{"open", long + "/short", "--app", "rex"}, ", and "+long+"/ alone leaves no room for a name")
}
