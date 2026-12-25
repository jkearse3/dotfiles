package command_test

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestList(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/busy"}, rextest.Session{ID: "s2", Label: "repo/busy"}, rextest.Session{ID: "s3", Label: "repo/named"}, rextest.Session{ID: "s4", Label: "x"})
	d.add(t, "free")
	d.add(t, "busy").Run(t, "describe", "-m", "fix the login")
	named := d.add(t, "named")
	named.Run(t, "describe", "-m", "work")
	named.Run(t, "bookmark", "create", "topic", "-r", "@")
	other := jjtest.Init(t)
	other.Add(t, "a")
	d.register(t, "other", other.Path)

	got := d.succeed(t, "list")
	want := "WORKTREE    STATE  OPEN     TASK\n" +
		"other/a     free   -\n" +
		"repo/busy   busy   Rex (2)  fix the login\n" +
		"repo/free   free   -\n" +
		"repo/named  busy   Rex      topic\n"
	if got.Stdout != want || got.Stderr != "" {
		t.Errorf("got %s; want %s", got.Stdout+got.Stderr, want)
	}

	d.dir = other.Path
	if got := d.succeed(t, "list", "--current").Stdout; got != "WORKTREE  STATE  OPEN  TASK\nother/a   free   -\n" {
		t.Errorf("got %s", got)
	}

	d.rex.Fail = map[string]string{"": "no server"}
	if got := d.succeed(t, "list", "--names").Stdout; got != "a\nother/a\nrepo/busy\nrepo/free\nrepo/named\n" {
		t.Errorf("got %s", got)
	}
	if got := d.succeed(t, "list", "--names", "--current").Stdout; got != "a\nother/a\n" {
		t.Errorf("got %s", got)
	}
}

func TestListJSON(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	side.Run(t, "describe", "-m", "fix <a> & \"é\"")
	id := side.Run(t, "log", "--no-graph", "-r", "@", "-T", "change_id.shortest(8)")
	pid := startIn(t, side.Path)

	want := fmt.Sprintf(`[
  {
    "label": "repo/side",
    "path": %q,
    "state": "busy",
    "task": "fix <a> & \"é\"",
    "error": null,
    "unsaved": [
      %q
    ],
    "processes": [
      {
        "pid": %d,
        "command": "sleep",
        "cwd": %q
      }
    ],
    "process_error": null,
    "open_errors": {},
    "open": [
      {
        "app": "rex",
        "id": "s1"
      }
    ]
  }
]
`, side.Path, id, pid, side.Path)
	if got := d.succeed(t, "list", "--json").Stdout; got != want {
		t.Errorf("got %s; want %s", got, want)
	}

	if got := d.run("reset", "side", "--dry-run", "--json").Stdout; !strings.Contains(got, ` fix <a> & \"é\" (empty)\n`) {
		t.Errorf("got %s", got)
	}
}

func TestListTellsUnknownFromNone(t *testing.T) {
	d := newDesk(t)
	side := d.add(t, "side")
	list := func() map[string]any {
		var records []map[string]any
		if err := json.Unmarshal([]byte(d.succeed(t, "list", "--json").Stdout), &records); err != nil || len(records) != 1 {
			t.Fatalf("got %+v, %v", records, err)
		}

		return records[0]
	}

	if got := fmt.Sprint(list()); !strings.Contains(got, "open:[] open_errors:map[]") || !strings.Contains(got, "process_error:<nil> processes:[]") || !strings.Contains(got, "unsaved:[]") {
		t.Errorf("got %s", got)
	}

	d.rex.Fail = map[string]string{"ls": "no server"}
	t.Setenv("PATH", pathWith(t, "lsof", "exit 1\n"))
	if err := os.WriteFile(filepath.Join(side.Path, ".jj", "working_copy", "checkout"), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := list()
	if got["state"] != "error" || got["unsaved"] != nil || !strings.HasPrefix(fmt.Sprint(got["error"]), "repo/side: ") {
		t.Errorf("got %+v", got)
	}
	if got["processes"] != nil || got["process_error"] != "could not list running programs with lsof: exit status 1" {
		t.Errorf("got %+v", got)
	}
	if fmt.Sprint(got["open_errors"]) != "map[rex:rex ls --json failed: no server]" {
		t.Errorf("got %+v", got)
	}

	if got := d.succeed(t, "list"); !strings.HasPrefix(got.Stderr, "worktrees: warning: Rex sessions unknown: rex ls --json failed: no server\n") {
		t.Errorf("got %+v", got)
	}
}

func TestJSONWithTheNameOfAProgramThatIsCut(t *testing.T) {
	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	t.Setenv("PATH", pathWith(t, "lsof", `printf '%s\n' p4242 R1 'cab\xe6\x97' fcwd 'n`+side.Path+"'\n"))

	if got := d.succeed(t, "list", "--json"); !strings.Contains(got.Stdout, "\"command\": \"ab\ufffd") {
		t.Errorf("got %+v", got)
	}

	d.stdin = "y\n"
	d.refuse(t, []string{"remove", "side", "--close"}, "refusing to remove repo/side", "4242")
}

func TestListWarnsAboutWhatIsMissing(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.register(t, "my gone", "/gone")
	other := jjtest.Init(t)
	d.dir = other.Path

	got := d.succeed(t, "list")
	want := "worktrees: warning: skipping registered repository /gone: it does not exist; unregister it with: worktrees repo remove 'my gone'\n" +
		"worktrees: " + other.Path + " is not registered, so its worktrees are not managed; register it with: worktrees repo add\n" +
		"No worktrees; create one with: worktrees new NAME\n"
	if got.Stderr != want || got.Stdout != "" {
		t.Errorf("got %+v; want %s", got, want)
	}

	// For the current repository only, there is nothing else to show.
	for _, args := range [][]string{{"list", "--current"}, {"list", "--current", "--names"}} {
		d.refuse(t, args, other.Path+" is not registered")
	}
	failure := d.run("list", "--current", "--json")
	want = `{"error":"inventory_failed","message":"` + other.Path + ` is not registered, so its worktrees are not managed; register it with: worktrees repo add"}` + "\n"
	if failure.Status != 1 || failure.Stdout != want {
		t.Errorf("got %+v; want %s", failure, want)
	}

	if got := d.succeed(t, "list", "--json").Stdout; got != "[]\n" {
		t.Errorf("got %q", got)
	}
}
