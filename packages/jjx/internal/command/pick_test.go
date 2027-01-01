package command_test

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestAFailureOfFzfIsNoEmptyPick(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "bookmark", "create", "one", "-r", "main")
	d.pickError = errors.New("no terminal")
	for _, args := range [][]string{
		{"bookmark", "rebase"},
		{"bookmark", "rebase", "main"},
	} {
		d.fail(t, 1, "no terminal\n", args...)
	}

	d.picks = []string{"main\n"}
	d.fail(t, 1, "no terminal\n", "bookmark", "rebase") // It fails for the second pick.

	d.pickError = exec.Command("sh", "-c", "exit 2").Run()
	d.fail(t, 2, "exit status 2\n", "bookmark", "rebase", "main")
}

func (d *desk) checkOffers(t *testing.T, want ...string) {
	t.Helper()

	if !slices.Equal(d.offers, want) {
		t.Errorf("fzf got %q; want %q", d.offers, want)
	}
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
