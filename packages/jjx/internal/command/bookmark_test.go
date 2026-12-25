package command_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestQueries(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.addStack(t, "one", "two")
	d.repo.Run(t, "bookmark", "create", "also", "-r", "one")

	d.print(t, "two\n", "bookmark", "current")
	d.print(t, "main\n", "bookmark", "default")
	d.print(t, "two\nalso,one\nmain\n", "bookmark", "stacked")
	d.print(t, "also\none\n", "bookmark", "nearest", "one")
	d.print(t, "", "bookmark", "nearest", "@")
	d.fail(t, 1, "multiple bookmarks found:\nalso\none\n", "bookmark", "previous")
	d.fail(t, 1, "jj log failed: Error: Revision `nope` doesn't exist", "bookmark", "nearest", "nope")

	d.repo = jjtest.At(t.TempDir())
	d.fail(t, 1, "jj log failed: Error: There is no jj repo", "bookmark", "current")
}

func TestBackup(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "git", "remote", "rename", "origin", "fork")

	d.print(t, "backup-20260102T030405Z/main\n", "bookmark", "backup", "main", "--remote", "fork")
	d.fail(t, 1, "jj git fetch failed", "bookmark", "backup", "main")
}

func TestLand(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ args, want, left string }{
		{"one", "Moved main to ONE\nDeleted bookmarks: one\n", "base main two "},
		{"one --forget", "Moved main to ONE\nForgot bookmarks: one\n", "base main two "},
		{"one --dry-run", "Would move main to ONE\nWould delete bookmarks: one\n", "base main one two "},
		{"one --dry-run --forget", "Would move main to ONE\nWould forget bookmarks: one\n", "base main one two "},
		{"one --onto base", "Moved base to ONE\nDeleted bookmarks: main, one\n", "base two "},
		{"-o main two-- --dry-run", "", ""},
		{"", "Moved main to TWO\nDeleted bookmarks: one, two\n", "base main "},
	} {
		t.Run(test.args, func(t *testing.T) {
			t.Parallel()

			d := newDesk(t)
			d.addStack(t, "one", "two")
			d.repo.Run(t, "bookmark", "create", "base", "-r", "root()")
			d.repo.Run(t, "config", "set", "--repo", "revsets.bookmark-advance-to", "@-")
			id := func(name string) string {
				return d.repo.Run(t, "log", "--no-graph", "-r", name, "-T", "change_id.short()")
			}
			want := strings.NewReplacer("ONE", id("one"), "TWO", id("two")).Replace(test.want)

			args := append([]string{"bookmark", "land"}, strings.Fields(test.args)...)
			if want == "" {
				d.fail(t, 1, "main already points to", args...)
				return
			}
			d.print(t, want, args...)
			if left := d.repo.Run(t, "bookmark", "list", "-T", `name ++ " "`); left != test.left {
				t.Errorf("left %q; want %q", left, test.left)
			}
		})
	}
}
