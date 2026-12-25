package command_test

import (
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/command"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// desk is where a user of jjx sits.
type desk struct {
	repo jjtest.Checkout
	// picks are what the user picks, one for each time that fzf starts. After the last
	// one, they pick nothing.
	picks []string
	// pickError is why fzf fails after the last one instead.
	pickError error
	// offers are the inputs that fzf got.
	offers []string
	// workspaceRoot is what jj util exec sets.
	workspaceRoot string
}

func newDesk(t *testing.T, picks ...string) *desk {
	t.Helper()

	return &desk{
		repo:  jjtest.Init(t),
		picks: picks,
	}
}

func (d *desk) env() command.Env {
	return command.Env{
		Dir:           func() (string, error) { return d.repo.Path, nil },
		WorkspaceRoot: d.workspaceRoot,
		Pick: func(_ io.Writer, input string, _ ...string) (string, error) {
			d.offers = append(d.offers, input)
			if len(d.picks) == 0 {
				return "", d.pickError
			}
			pick := d.picks[0]
			d.picks = d.picks[1:]

			return pick, nil
		},
		Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	}
}

func (d *desk) run(args ...string) clitest.Result {
	return clitest.Run(command.New(d.env()), args...)
}

// print runs a command that has to succeed, and checks what it prints.
func (d *desk) print(t *testing.T, want string, args ...string) {
	t.Helper()

	if got := d.run(args...); got.Status != 0 || got.Stdout != want {
		t.Errorf("%q: got %+v; want %q", args, got, want)
	}
}

// fail runs a command that has to fail with the status and an error with problem.
func (d *desk) fail(t *testing.T, status int, problem string, args ...string) {
	t.Helper()

	got := d.run(args...)
	if got.Status != status || got.Stdout != "" || !strings.Contains(got.Stderr, "jjx: "+problem) {
		t.Errorf("%q: got %+v; want %d, %q", args, got, status, problem)
	}
}

// addStack adds a change for each of names, each on the one before and with a bookmark of
// that name, and a new change on top.
func (d *desk) addStack(t *testing.T, names ...string) {
	t.Helper()

	d.repo.Run(t, "new", "main")
	for _, name := range names {
		d.repo.Run(t, "describe", "-m", name)
		d.repo.Run(t, "bookmark", "create", name)
		d.repo.Run(t, "new")
	}
}

func TestUnusableCommandLines(t *testing.T) {
	t.Parallel()

	d := &desk{}
	for _, test := range []struct{ args, problem string }{
		{"", ""},
		{"bookmark", ""},
		{"nope", "unknown command"},
		{"bookmark nope", "unknown command"},
		{"bookmark nearest", "accepts 1 arg(s), received 0"},
		{"bookmark current main", "unknown command"},
		{"bookmark land one two", "accepts at most 1 arg(s), received 2"},
		{"description format --body-width 0", "invalid argument"},
		{"description format --subject-width x", "invalid argument"},
		{"ensure one two", "accepts at most 1 arg(s), received 2"},
	} {
		got := d.run(strings.Fields(test.args)...)
		if got.Status != 2 || got.Stdout != "" || !strings.Contains(got.Stderr, test.problem) {
			t.Errorf("%q: got %+v; want %q", test.args, got, test.problem)
		}
	}
}

func TestCompletions(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "bookmark", "create", "gone", `"sp ace"`, "-r", "main")
	d.repo.Run(t, "git", "push", "--bookmark", "gone")
	d.repo.Run(t, "bookmark", "delete", "gone")
	d.repo.Run(t, "git", "remote", "add", "fork", "../fork.git")

	revisions := []string{"@\tCurrent revision", "@-\tParent revision", "main", `"sp ace"`}
	local := []string{"main", "sp ace"}
	all := []string{"gone", "main", "sp ace"}
	remotes := []string{"fork", "origin"}

	for _, test := range []struct {
		args string
		want []string
	}{
		{"bookmark nearest", revisions},
		{"bookmark nearest main", nil},
		{"bookmark land", revisions},
		{"bookmark land --onto", local},
		{"bookmark rebase", revisions},
		{"bookmark backup", all},
		{"bookmark backup --remote", remotes},
		{"bookmark push --remote", remotes},
		{"bookmark push --color", []string{"always", "never", "debug", "auto"}},
		{"bookmark push --dry-run --remote", remotes},
		{"description format -r", revisions},
		{"workspace add --revision", revisions},
		{"workspace add --name w -r", revisions},
		{"workspace add --sparse-patterns", []string{"copy", "full", "empty"}},
		{"workspace add", nil},
		{"ensure", nil},
	} {
		got, _ := clitest.Complete(t, command.New(d.env()), append(strings.Fields(test.args), "")...)
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q; want %q", test.args, got, test.want)
		}
	}

	d.repo = jjtest.At(t.TempDir())
	if got, _ := clitest.Complete(t, command.New(d.env()), "bookmark", "backup", ""); len(got) > 0 {
		t.Errorf("outside of a repository: got %q", got)
	}
}
