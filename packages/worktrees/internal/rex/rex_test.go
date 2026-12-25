package rex_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestSurfaces(t *testing.T) {
	t.Parallel()

	server := rextest.New(
		rextest.Session{ID: "1", Label: "repo/a"},
		rextest.Session{ID: "2", Label: "notes"},
		rextest.Session{ID: "3", Label: "repo/a"},
		rextest.Session{ID: "4", Label: "repo/ab"},
		rextest.Session{Label: "without an ID"},
	)
	app := rex.App("", server.Run)

	got, err := app.Surfaces([]worktree.Worktree{{Repository: "repo", Name: "a"}, {Repository: "repo", Name: "b"}})
	want := map[string][]surface.Surface{"repo/a": {{ID: "1", Label: "repo/a"}, {ID: "3", Label: "repo/a"}}}
	if !reflect.DeepEqual(got, want) || err != nil {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}

	server.Sessions[0].ID = ""
	if got, err := app.Surfaces([]worktree.Worktree{{Repository: "repo", Name: "a"}}); err == nil || err.Error() != "Rex listed a session repo/a without an ID" {
		t.Errorf("a session without an ID: got %+v, %v", got, err)
	}
}

func TestAnswersOfAnotherRex(t *testing.T) {
	t.Parallel()

	for output, want := range map[string]string{
		`{"other": []}`:                       "rex ls returned no session list",
		`{"sessions": [{"session_id": "1"}]}`: "rex ls returned a session without a label",
		`{"sessions": [{"label": 1}]}`:        "rex ls printed invalid JSON: ",
		`{"sessions": "x"}`:                   "rex ls printed invalid JSON: ",
		"no JSON":                             "rex ls printed invalid JSON: ",
	} {
		app := rex.App("", func(...string) (string, error) { return output, nil })
		got, err := app.Surfaces(nil)
		if _, ok := errors.AsType[*surface.Error](err); !ok || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: got %+v, %v; want %s", output, got, err, want)
		}
	}
}

func TestDescribeAndHoldsCaller(t *testing.T) {
	t.Parallel()

	const view = `{"windows": [
		{"label": "editor", "layers": [{"blocks": [{"block_id": "b1"}]}, {"blocks": [{"block_id": "b2"}]}]},
		{"label": "tests", "layers": [{"blocks": [{"block_id": "b3"}]}]}]}`
	run := func(args ...string) (string, error) {
		if got, want := strings.Join(args, " "), `api call session.view {"session_id":"s"}`; got != want {
			t.Errorf("got rex %s; want %s", got, want)
		}

		return view, nil
	}
	s := surface.Surface{ID: "s", Label: "repo/a"}

	if got, err := rex.App("", run).Describe(s); got != "Rex session repo/a: 2 tabs (editor, tests), 3 panes" || err != nil {
		t.Errorf("got %s, %v", got, err)
	}
	for block, want := range map[string]bool{"b3": true, "b4": false, "": false} {
		if got, err := rex.App(block, run).HoldsCaller(s); got != want || err != nil {
			t.Errorf("in block %q: got %t, %v; want %t", block, got, err, want)
		}
	}
}

func TestFocus(t *testing.T) {
	t.Parallel()

	const older, newer = "2026-01-01", "2026-02-02"
	local := rextest.App{ID: "local", ConnectedAt: older, Transport: "unix"}
	other := rextest.App{ID: "other", ConnectedAt: newer, Transport: "unix"}
	remote := rextest.App{ID: "remote", ConnectedAt: newer, Transport: "tailscale"}
	lost := rextest.App{ID: "lost", ConnectedAt: newer, Transport: "unix", State: "lost"}

	for name, tt := range map[string]struct {
		apps  []rextest.App
		block string
		want  string
		err   string
	}{
		"no app here":                     {[]rextest.App{remote}, "", "", ""},
		"one app here":                    {[]rextest.App{remote, lost, local}, "", "local", ""},
		"the newest one, outside of Rex":  {[]rextest.App{other, local}, "", "other", ""},
		"the one with the caller":         {[]rextest.App{other, local}, "caller/1", "local", ""},
		"the only one, not of the caller": {[]rextest.App{other}, "caller/1", "other", ""},
		"none of these has the caller":    {[]rextest.App{other, local}, "elsewhere/1", "", "cannot identify the Rex app that owns the calling pane"},
	} {
		server := rextest.New(
			rextest.Session{ID: "caller", Owner: "local"},
			rextest.Session{ID: "elsewhere", Owner: "remote"},
		)
		server.Apps = tt.apps

		shown, err := rex.App(tt.block, server.Run).Focus(surface.Surface{ID: "s"})
		if shown != (tt.want != "") || (err == nil) != (tt.err == "") || err != nil && err.Error() != tt.err {
			t.Errorf("%s: got %t, %v; want %q, %s", name, shown, err, tt.want, tt.err)
		}
		if tt.want != "" {
			server.CheckChanges(t, rextest.Shown(tt.want, "s"))
		} else {
			server.CheckChanges(t)
		}
	}
}

func TestPlace(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	w := worktree.Worktree{Repository: "repo", Name: "a", Path: repo.Add(t, "a")}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo.Path, link); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		dirs []string // the working directories of the sessions 0, 1, and so on
		want string
	}{
		"below the one of the main checkout": {[]string{"/", repo.Path, "/"}, "session move new --after 1"},
		"through a link":                     {[]string{link, "/"}, "session move new --after 0"},
		"not if there are two":               {[]string{repo.Path, repo.Path}, ""},
		"not if there is none":               {[]string{"/", filepath.Join(repo.Path, "deeper")}, ""},
	} {
		server := rextest.New(rextest.Session{ID: "old", Label: "repo/a", Dir: repo.Path})
		for i, dir := range tt.dirs {
			server.Sessions = append(server.Sessions, rextest.Session{ID: string(rune('0' + i)), Label: "repo", Dir: dir})
		}
		server.Sessions = append(server.Sessions, rextest.Session{ID: "new", Label: "repo/a", Dir: repo.Path})

		err := rex.App("", server.Run).Place(surface.Surface{ID: "new", Label: "repo/a"}, w)
		if got := strings.Join(server.Changes, "\n"); got != tt.want || err != nil {
			t.Errorf("%s: got %s, %v; want %s", name, got, err, tt.want)
		}
	}
}

func TestReturnToCheckout(t *testing.T) {
	t.Parallel()

	const checkout = "/gone/repo"
	caller := surface.Surface{ID: "caller", Label: "repo/a"}
	for name, tt := range map[string]struct {
		block, owner string
		dirs         []string
		want         bool
	}{
		"from the focused pane":       {"caller/2", rextest.LocalApp, []string{checkout}, true},
		"not from another pane":       {"caller/1", rextest.LocalApp, []string{checkout}, false},
		"not from another machine":    {"caller/2", "client:remote", []string{checkout}, false},
		"not if there are two":        {"caller/2", rextest.LocalApp, []string{checkout, checkout}, false},
		"not to what is not checkout": {"caller/2", rextest.LocalApp, []string{"/"}, false},
	} {
		server := rextest.New(rextest.Session{ID: caller.ID, Label: caller.Label, Owner: tt.owner})
		for i, dir := range tt.dirs {
			server.Sessions = append(server.Sessions, rextest.Session{ID: string(rune('0' + i)), Label: "main", Dir: dir})
		}

		if err := rex.App(tt.block, server.Run).ReturnToCheckout(caller, checkout); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if tt.want {
			server.CheckChanges(t, rextest.Shown(rextest.LocalApp, "0"))
		} else {
			server.CheckChanges(t)
		}
	}
}

// A pane can have something else than a terminal, which has no working directory.
func TestAPaneWithoutATerminalIsNoCheckout(t *testing.T) {
	t.Parallel()

	app := rex.App("", func(args ...string) (string, error) {
		switch args[0] {
		case "ls":
			return `{"sessions": [{"session_id": "s", "label": "x"}]}`, nil
		case "api":
			return `{"active_window_id": "w", "windows": [{"window_id": "w", "focused_block_id": "b",
				"layers": [{"blocks": [{"block_id": "b", "creator_name": "com.superlogical.browser"}]}]}]}`, nil
		default:
			t.Errorf("got rex %q", args)
			return "", nil
		}
	})

	repo := jjtest.Init(t)
	if err := app.Place(surface.Surface{ID: "new"}, worktree.Worktree{Path: repo.Path}); err != nil {
		t.Error(err)
	}
}

func TestRenameCommand(t *testing.T) {
	t.Parallel()

	got := rex.App("", nil).RenameCommand(surface.Surface{ID: "session:1"}, "my repo/a")
	if want := "rex session rename session:1 'my repo/a'"; got != want {
		t.Errorf("got %s; want %s", got, want)
	}
}

func TestRun(t *testing.T) {
	bin := t.TempDir()
	clitest.WriteFile(t, filepath.Join(bin, "rex"), `#!/bin/sh
case "$1" in
fail) echo 'error: no server' >&2; exit 1 ;;
quiet) exit 3 ;;
*) printf '%s|' "$@" ;;
esac
`)
	if err := os.Chmod(filepath.Join(bin, "rex"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	if got, err := rex.Run("new", "a b", ""); got != "new|a b||" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	for command, want := range map[string]string{
		"fail a b c": "rex fail a b failed: error: no server",
		"quiet":      "rex quiet failed: exit status 3",
	} {
		if _, err := rex.Run(strings.Fields(command)...); err == nil || err.Error() != want {
			t.Errorf("%s: got %v; want %s", command, err, want)
		}
	}

	t.Setenv("PATH", "")
	if _, err := rex.Run("ls"); err == nil || !strings.HasPrefix(err.Error(), "could not run rex: ") {
		t.Errorf("without rex: got %v", err)
	}
}
