package command_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestAFailureOfFzfIsNoEmptyPick(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "bookmark", "create", "one", "-r", "main")
	d.pickError = errors.New("no terminal")
	for _, args := range [][]string{
		{"bookmark", "push"},
		{"bookmark", "rebase"},
		{"bookmark", "rebase", "main"},
		{"bookmark", "select"},
		{"change", "select"},
		{"worktree", "select"},
	} {
		d.fail(t, 1, "no terminal\n", args...)
	}

	d.picks = []string{"main\n"}
	d.fail(t, 1, "no terminal\n", "bookmark", "rebase") // It fails for the second pick.

	d.pickError = exec.Command("sh", "-c", "exit 2").Run()
	for _, args := range [][]string{{"change", "select"}, {"worktree", "select"}} {
		d.fail(t, 2, "exit status 2\n", args...)
	}
}

func (d *desk) checkOffers(t *testing.T, want ...string) {
	t.Helper()

	if !slices.Equal(d.offers, want) {
		t.Errorf("fzf got %q; want %q", d.offers, want)
	}
}

func TestPush(t *testing.T) {
	t.Parallel()

	d := newDesk(t, "b|c\ngone\n")
	d.repo.Run(t, "bookmark", "create", "gone", "-r", "main")
	d.repo.Run(t, "git", "push", "--bookmark", "gone")
	d.repo.Run(t, "bookmark", "delete", "gone")
	d.repo.Run(t, "bookmark", "create", `"b|c"`, "b", "-r", "main")

	got := d.run("bookmark", "push", "--dry-run", "--remote", "origin")
	if got.Status != 0 || !strings.Contains(got.Stderr, "Dry-run requested, not pushing.") {
		t.Errorf("a dry run: got %+v", got)
	}

	d.picks = []string{"b|c\ngone\n"}
	if got := d.run("bookmark", "push"); got.Status != 0 {
		t.Errorf("got %+v", got)
	}
	d.checkOffers(t, "b\nb|c\ngone\nmain\n", "b\nb|c\ngone\nmain\n")
	d.repo.Run(t, "git", "fetch")
	remote := d.repo.Run(t, "bookmark", "list", "--all-remotes", "-T", `if(remote == "origin", json(name) ++ " ")`)
	if remote != `"b|c" "main" ` {
		t.Errorf("the remote has %q", remote)
	}
}

func TestPushRefusesToSelect(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	for _, arg := range []string{
		"-b", "-bname", "-b=name", "--bookmark", "--bookmark=name", "-t", "--tag", "--all", "--tracked", "--deleted",
		"-r", "-r@", "--revision=@", "-c", "-c@", "--change", "--named=a=b",
	} {
		d.fail(t, 2, "push selector option is not supported: "+arg+"\n", "bookmark", "push", "--dry-run", arg)
	}
	d.checkOffers(t)
}

func TestPushPassesTheStatusOfJJ(t *testing.T) {
	t.Parallel()

	d := newDesk(t, "main\n", "main\n")
	d.fail(t, 1, "jj git push failed: exit status 1\n", "bookmark", "push", "--remote", "elsewhere")
	d.fail(t, 2, "jj git push failed: exit status 2\n", "bookmark", "push", "--no-such-option")
}

func TestHelpOfAForwardingCommand(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	for _, args := range [][]string{
		{"bookmark", "push", "--help"},
		{"bookmark", "push", "--remote", "origin", "-h"},
		{"workspace", "add", "--name", "w", "--help"},
	} {
		got := d.run(args...)
		if got.Status != 0 || !strings.Contains(got.Stdout, "Usage:\n  jjx "+args[0]+" "+args[1]) {
			t.Errorf("%q: got %+v", args, got)
		}
	}
	d.checkOffers(t)

	// It is an argument here.
	d.print(t, "", "bookmark", "push", "--", "--help")
	d.checkOffers(t, "main\n")
}

func TestRebase(t *testing.T) {
	t.Parallel()

	d := newDesk(t, "b|c\n", "one\nsp ace\n")
	for _, name := range []string{`"b|c"`, "one", `"sp ace"`, "other"} {
		d.repo.Run(t, "new", "root()+", "-m", strings.Trim(name, `"`))
		d.repo.Run(t, "bookmark", "create", name)
	}

	if got := d.run("bookmark", "rebase"); got.Status != 0 {
		t.Fatalf("got %+v", got)
	}
	d.checkOffers(t, "b|c\nmain\none\nother\nsp ace\n", "main\none\nother\nsp ace\n")
	children := func(set string) string {
		return d.repo.Run(t, "log", "--no-graph", "-r", "children("+set+")", "-T", `description.first_line() ++ "\n"`)
	}
	if got := children(`"b|c"`); got != "sp ace\none\n" {
		t.Errorf("on b|c are now %q", got)
	}

	// The destination can be any revision, and is no bookmark then.
	d.picks = []string{"one\n"}
	if got := d.run("bookmark", "rebase", "other | none()"); got.Status != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := children("other"); got != "b|c\n" { // The branch of one starts there.
		t.Errorf("on other are now %q", got)
	}

	d.picks = []string{"one\n"}
	d.fail(t, 1, "jj rebase failed: exit status 1\n", "bookmark", "rebase", "nope")
}

func TestSelectBookmarks(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.addStack(t, "one")
	d.repo.Run(t, "bookmark", "create", `"täb	"`, "-r", "main")
	commit := func(name string) string { return d.repo.CommitID(t, name)[:8] }
	change := func(name string) string {
		return d.repo.Run(t, "log", "--no-graph", "-r", name, "-T", "change_id.short(8)")
	}
	lines := []string{
		"0\tmain  " + change("main") + "  " + commit("main") + "  initial\n",
		"1\tone   " + change("one") + "  " + commit("one") + "  one\n",
		"2\ttäb	  " + change("main") + "  " + commit("main") + "  initial\n",
	}

	d.picks = []string{lines[2] + lines[0]}
	d.print(t, "täb	\nmain\n", "bookmark", "select")
	d.checkOffers(t, strings.Join(lines, ""))

	d.print(t, "", "bookmark", "select") // Nothing is picked.
	for _, pick := range []string{"3\tx\n", "-1\tx\n", "main\n"} {
		d.picks = []string{pick}
		d.fail(t, 1, "fzf printed ", "bookmark", "select")
	}
}

func TestSelectChange(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.addStack(t, "one")
	id := d.repo.Run(t, "log", "--no-graph", "-r", "one", "-T", "change_id.shortest()")

	d.picks = []string{id + "\tone one\n"}
	d.print(t, id+"\n", "change", "select")
	if len(d.offers) != 1 || !strings.Contains(d.offers[0], "one") || !strings.Contains(d.offers[0], "\x1b[") {
		t.Errorf("fzf got %q", d.offers)
	}
	d.print(t, "", "change", "select")
}

func TestSelectWorktree(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	path := filepath.Join(t.TempDir(), "line\nbreak")
	gittest.Run(t, d.repo.Path, "worktree", "add", "-q", "--detach", path)

	d.picks = []string{path + "\n"}
	d.print(t, path+"\n", "worktree", "select")
	d.checkOffers(t, d.repo.Path+"\x00"+path+"\x00")

	d.print(t, "", "worktree", "select")
	d.repo = jjtest.At(t.TempDir())
	d.fail(t, 1, "git worktree failed in ", "worktree", "select")
}
