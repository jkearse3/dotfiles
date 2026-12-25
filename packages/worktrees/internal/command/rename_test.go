package command_test

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestRename(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "x", Label: "x"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")

	got := d.succeed(t, "rename", "side", "nice")
	if want := "Renamed repo/side to repo/nice, with 2 Rex sessions; its folder stays " + side.Path + "\n"; got.Stdout != want {
		t.Errorf("got %+v; want %s", got, want)
	}
	d.rex.CheckLabels(t, "repo/nice", "x", "repo/nice")
	if got := d.workspaces(t); got != "default nice" {
		t.Errorf("got the workspaces %s", got)
	}

	// Without the old name, it is the one that the user is in.
	d.rex.Sessions = nil
	d.dir = side.Path
	got = d.succeed(t, "rename", "nicer")
	if want := "Renamed repo/nice to repo/nicer; no session was renamed; its folder stays " + side.Path + "\n"; got.Stdout != want {
		t.Errorf("got %+v; want %s", got, want)
	}

	if got := d.succeed(t, "rename", "nicer", "nicer"); got.Stdout != "repo/nicer already has that name; nothing to rename\n" {
		t.Errorf("got %+v", got)
	}
}

func TestRenameAdoptsSessionsWithTheNewLabel(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/nice"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")

	got := d.succeed(t, "rename", "side", "nice")
	if want := "Renamed repo/side to repo/nice, with 1 Rex session; 1 Rex session already named repo/nice now belongs to it; its folder stays " + side.Path + "\n"; got.Stdout != want {
		t.Errorf("got %+v; want %s", got, want)
	}
	d.rex.CheckChanges(t, "session rename s2 repo/nice")
}

func TestRenameRefusesBeforeAnyChange(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	d.add(t, "side")
	d.add(t, "taken")
	if err := os.RemoveAll(d.add(t, "gone").Path); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"a/b":                    "the name must be one path component that does not start with -",
		"taken":                  "repo/taken already exists; open it with: worktrees open repo/taken",
		"default":                "default names this repository's main checkout; choose another name",
		"gone":                   "jj still records workspace gone, but its folder, ",
		strings.Repeat("a", 200): "is 205 bytes; Rex session labels hold at most 128, so give a name of at most 123 bytes",
	} {
		d.refuse(t, []string{"rename", "side", name}, want)
	}

	d.rex.Fail = map[string]string{"ls": "no server"}
	d.refuse(t, []string{"rename", "side", "nice"}, "rex ls --json failed: no server")

	d.rex.CheckChanges(t)
	if got := d.workspaces(t); got != "default gone side taken" {
		t.Errorf("got the workspaces %s", got)
	}
}

func TestRenameReportsASessionThatKeptItsLabel(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "s2", Label: "repo/side"})
	d.add(t, "side")
	d.rex.Fail = map[string]string{"session rename s1": "it is busy"}

	d.refuse(t, []string{"rename", "side", "nice"},
		"worktrees: 1 Rex session kept the label repo/side, which no worktree has now; rename it by hand:\n"+
			"- Rex session s1: rex session rename s1 failed: it is busy\n"+
			"  rename it with: rex session rename s1 repo/nice\n")
	d.rex.CheckLabels(t, "repo/side", "repo/nice")

	d.open("s3", "repo/nicer")
	d.rex.Fail = map[string]string{"session rename s2": "it is busy"}
	got := d.script(t, "rename", "nice", "nicer")
	if got.Error != operation.SessionError && got.Error != operation.OperationFailed || !got.Partial || got.Worktree != "repo/nicer" ||
		!reflect.DeepEqual(got.Effects, operation.Effects{RenamedFrom: "repo/nice", Relabeled: []string{}}) ||
		!reflect.DeepEqual(got.FailedSessions, []string{"s2"}) || !reflect.DeepEqual(got.Adopted, []string{"s3"}) {
		t.Errorf("got %+v", got)
	}
}

func TestResultsListSessionsAsTheAppDoes(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "z", Label: "repo/side"}, rextest.Session{ID: "a", Label: "repo/side"})
	d.add(t, "side")
	want := []string{"z", "a"}

	if got := d.script(t, "remove", "side", "--dry-run"); !slices.Equal(got.Open, want) {
		t.Errorf("got %+v; want %q open", got, want)
	}
	if got := d.script(t, "rename", "side", "nice"); !slices.Equal(got.Effects.Relabeled, want) {
		t.Errorf("got %+v; want %q relabeled", got, want)
	}

	d.rex.Fail = map[string]string{"session rename z": "it is busy", "session rename a": "it is busy"}
	if got := d.script(t, "rename", "nice", "nicer"); !slices.Equal(got.FailedSessions, want) {
		t.Errorf("got %+v; want %q failed", got, want)
	}
}

func TestRenameNextToARepositoryOfTheSameNames(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.add(t, "side")
	other := newDesk(t)
	other.add(t, "nice")
	d.register(t, "other", other.repo.Path)

	// The user is in the other repository.
	d.dir = other.repo.Path
	d.succeed(t, "rename", "repo/side", "nice")
	if got := d.workspaces(t); got != "default nice" {
		t.Errorf("got the workspaces %s", got)
	}
}
