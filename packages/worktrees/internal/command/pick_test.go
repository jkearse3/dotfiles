package command_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// pathToPick returns PATH with an fzf that takes the first line with text. It keeps its
// options and choices in the folder dir.
func pathToPick(t *testing.T, text string) (path, dir string) {
	t.Helper()

	dir = t.TempDir()

	return pathWith(t, "fzf", `printf '%s\n' "$@" > '`+dir+`/options'
cat > '`+dir+`/choices'
grep -m 1 -e '`+text+`' '`+dir+`/choices'
`), dir
}

func read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func TestPick(t *testing.T) {
	d := newDesk(t)
	d.add(t, "a")
	b := d.add(t, "b")
	d.open("s1", "repo/b")
	path, dir := pathToPick(t, "repo/b")
	t.Setenv("PATH", path)

	if got := d.succeed(t, "open", "--app", "rex"); got.Stdout != b.Path+"\n" {
		t.Errorf("got %+v; want %s", got, b.Path)
	}
	if got, want := read(t, dir+"/options"), "--delimiter=\t\n--with-nth=2..\n--header=WORKTREE  STATE  OPEN  TASK\n--prompt=Open worktree> \n"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
	if got, want := read(t, dir+"/choices"), "repo/a\trepo/a    free   -\nrepo/b\trepo/b    free   Rex\n"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}

	// open always asks, and has the current one first.
	d.dir = filepath.Join(b.Path, "deep")
	if err := os.Mkdir(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	d.succeed(t, "open", "--app", "rex")
	if got := read(t, dir+"/choices"); !strings.HasPrefix(got, "repo/b\t") {
		t.Errorf("got %q", got)
	}
}

func TestPickForOtherCommandsOutsideOfAWorktree(t *testing.T) {
	d := newDesk(t)
	side := d.add(t, "side")
	d.open("s1", "repo/side")
	nested := filepath.Join(side.Path, "nested")
	path, dir := pathToPick(t, "side")
	t.Setenv("PATH", path)

	for args, want := range map[string]string{
		"rename side": "Rename", "reset --dry-run": "Reset", "close --dry-run": "Close", "remove --dry-run --close": "Remove",
	} {
		d.dir = d.repo.Path
		d.succeed(t, strings.Fields(args)...)
		if got := read(t, dir+"/options"); !strings.HasSuffix(got, "\n--prompt="+want+" worktree> \n") {
			t.Errorf("%s: got %q", args, got)
		}

		if err := os.Remove(dir + "/options"); err != nil {
			t.Fatal(err)
		}
		d.dir = side.Path
		d.succeed(t, strings.Fields(args)...)
		if isThere(dir + "/options") {
			t.Errorf("%s: it asked in the worktree", args)
		}
	}

	// A repository in a worktree is another place.
	gittest.Init(t, nested)
	d.dir = nested
	d.refuse(t, []string{"remove", "--dry-run"}, "it is open in 1 Rex session")
	if !isThere(dir + "/options") {
		t.Error("it did not ask in a nested repository")
	}
}

func TestPickNone(t *testing.T) {
	d := newDesk(t)
	side := d.add(t, "side")
	d.open("s1", "repo/side")
	path, _ := pathToPick(t, "no such worktree") // grep exits 1 as fzf does.
	t.Setenv("PATH", path)

	for _, args := range []string{"open --app rex", "path", "rename new", "reset", "close", "remove --close"} {
		if got := d.succeed(t, strings.Fields(args)...); got.Stdout != "" || got.Stderr != "" {
			t.Errorf("%s: got %+v", args, got)
		}
	}
	d.rex.CheckChanges(t)

	t.Setenv("PATH", pathWith(t, "fzf", "exit 130\n"))
	d.succeed(t, "remove")
	t.Setenv("PATH", pathWith(t, "fzf", "exit 2\n"))
	d.refuse(t, []string{"remove"}, "worktrees: fzf failed: exit status 2\n")
	if !isThere(side.Path) {
		t.Error("the folder is gone")
	}
}

func TestPickWithoutFzfOrWorktrees(t *testing.T) {
	d := newDesk(t)
	d.refuse(t, []string{"open"}, "worktrees: no worktrees; create one with: worktrees new NAME\n")

	d.add(t, "side")
	bin := t.TempDir()
	for _, name := range []string{"jj", "git"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)

	got := d.run("remove")
	const want = "worktrees: no WORKTREE given, and could not run fzf: exec: \"fzf\": executable file not found in $PATH; give a WORKTREE instead\n"
	if got.Status != 2 || !strings.HasPrefix(got.Stderr, "Usage:\n  worktrees remove [WORKTREE] [flags]\n") || !strings.HasSuffix(got.Stderr, want) {
		t.Errorf("got %+v; want %s", got, want)
	}
}
