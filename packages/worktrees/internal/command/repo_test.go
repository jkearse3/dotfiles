package command_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

// emptyRegistry gives the user a registry without a repository.
func (d *desk) emptyRegistry(t *testing.T) {
	t.Helper()

	d.registry = registry.File(filepath.Join(t.TempDir(), "repositories.json"))
}

func TestRepoAdd(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.emptyRegistry(t)
	side := d.add(t, "side")
	inside := filepath.Join(side.Path, "deep")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	// From anywhere in the repository, it is the main checkout that counts.
	for _, tt := range []struct {
		dir, args, want string
	}{
		{inside, "", "Registered " + d.repo.Path + " as repo, so its worktrees are managed\n"},
		{side.Path, "", d.repo.Path + " is already registered as repo\n"},
		{"/", d.repo.Path + " --name repo", d.repo.Path + " is already registered as repo\n"},
		{filepath.Dir(side.Path), "side/deep", d.repo.Path + " is already registered as repo\n"},
	} {
		d.dir = tt.dir
		if got := d.succeed(t, append([]string{"repo", "add"}, strings.Fields(tt.args)...)...); got.Stdout != tt.want {
			t.Errorf("%s in %s: got %+v; want %s", tt.args, tt.dir, got, tt.want)
		}
	}
	if got, want := d.registered(t), []string{"repo=" + d.repo.Path}; !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
	d.succeed(t, "open", "repo/side", "--app", "rex")

	message := d.refuse(t, []string{"repo", "add", d.repo.Path, "--name", "my repo"},
		d.repo.Path+" is already registered as repo; rename it with: worktrees repo rename repo 'my repo'\n")
	d.follow(t, message)
	d.rex.CheckLabels(t, "my repo/side")
}

func TestRepoAddRefuses(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	outside := t.TempDir()
	d.dir = outside
	long := jjtest.Init(t)
	long.Add(t, strings.Repeat("a", 125))

	for args, want := range map[string]string{
		"":                          outside + " is not in a jj repository; run worktrees repo add inside the repository, or give its path",
		"missing":                   "no folder missing; give a folder in the repository to register",
		"~nobody/x":                 `"~nobody" is not a home directory; only ~ is, your own`,
		long.Path + " --name=":      `repository name "" must be one path component that does not start with -`,
		long.Path + " --name a/b":   `repository name "a/b" must be one path component that does not start with -`,
		long.Path + " --name=repo":  "repo already names the repository " + d.repo.Path + "; register this one under another name with: worktrees repo add --name " + filepath.Base(filepath.Dir(long.Path)) + "-repo " + long.Path,
		long.Path + " --name=other": " is 131 bytes; Rex session labels hold at most 128; register the repository under a shorter name with: worktrees repo add --name NAME " + long.Path,
	} {
		d.refuse(t, append([]string{"repo", "add"}, strings.Fields(args)...), "worktrees: ", want)
	}

	// The folder may have a name that no repository can have.
	odd := filepath.Join(t.TempDir(), "-odd")
	if err := os.Rename(jjtest.Init(t).Path, odd); err != nil {
		t.Fatal(err)
	}
	message := d.refuse(t, []string{"repo", "add", odd},
		`repository name "-odd" must be one path component that does not start with -; register it under another name with: worktrees repo add --name NAME `+odd)
	if got := d.registered(t); len(got) != 1 {
		t.Errorf("got %q", got)
	}
	d.follow(t, message)
	if got, want := d.registered(t), "NAME="+odd; len(got) != 2 || got[1] != want {
		t.Errorf("got %q; want %s", got, want)
	}
}

func TestRepoAddMovesANameWhoseFolderIsGone(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.register(t, "last", "/gone")
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(d.repo.Path, moved); err != nil {
		t.Fatal(err)
	}

	got := d.succeed(t, "repo", "add", moved, "--name", "repo")
	if want := "Moved repo from " + d.repo.Path + " to " + moved + "\n"; got.Stdout != want {
		t.Errorf("got %+v; want %s", got, want)
	}
	if got, want := d.registered(t), []string{"repo=" + moved, "last=/gone"}; !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestRepoRemove(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/a"})
	a, b := d.add(t, "a"), d.add(t, "b")

	got := d.succeed(t, "repo", "remove")
	want := "Unregistered " + d.repo.Path + "\n" +
		"Its 2 worktrees are no longer managed; they stay on disk with their work:\n" +
		"  repo/a  " + a.Path + "  (open in 1 Rex session, which stays open)\n" +
		"  repo/b  " + b.Path + "\n" +
		"To manage them again, run: worktrees repo add --name repo " + d.repo.Path + "\n"
	if got.Stdout != want || len(d.registered(t)) != 0 || !isThere(a.Path) {
		t.Errorf("got %+v; want %s", got, want)
	}
	d.rex.CheckChanges(t)

	d.follow(t, got.Stdout)
	d.succeed(t, "remove", "b")
	got = d.succeed(t, "repo", "remove", "repo")
	if !strings.Contains(got.Stdout, "Its worktree is no longer managed; it stays on disk with its work:\n") || !strings.Contains(got.Stdout, "\nTo manage it again, run: ") {
		t.Errorf("got %+v", got)
	}
}

func TestRepoRemoveFindsTheRepository(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	outside := t.TempDir()

	for _, tt := range []struct{ dir, reference string }{
		{outside, "repo"},
		{outside, d.repo.Path},
		{outside, side.Path},
		{filepath.Dir(d.repo.Path), "./repo"},
		{side.Path, ""},
	} {
		d.dir = tt.dir
		d.succeed(t, append([]string{"repo", "remove"}, strings.Fields(tt.reference)...)...)
		if got := d.registered(t); len(got) != 0 {
			t.Errorf("%s in %s: got %q", tt.reference, tt.dir, got)
		}
		d.register(t, "repo", d.repo.Path)
	}

	for _, reference := range []string{"/gone/last", "/gone/last/"} {
		d.register(t, "last", "/gone/last")
		if got := d.succeed(t, "repo", "remove", reference); got.Stdout != "Unregistered /gone/last\n" {
			t.Errorf("%s: got %+v", reference, got)
		}
	}

	other := jjtest.Init(t)
	for _, tt := range []struct{ dir, reference, want string }{
		{outside, "none", "no repository is registered as none; see the registered repositories with: worktrees repo list"},
		{outside, "/gone/none", "/gone/none is not registered; see the registered repositories with: worktrees repo list"},
		{outside, other.Path, other.Path + " is not registered; see"},
		{other.Path, "", other.Path + " is not registered; see"},
		{outside, "", "not in a jj repository; give the name of a registered repository, as worktrees repo list prints it"},
	} {
		d.dir = tt.dir
		d.refuse(t, append([]string{"repo", "remove"}, strings.Fields(tt.reference)...), "worktrees: "+tt.want)
	}
}

func TestRepoList(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.register(t, "é", "/gone/é")

	if got, want := d.succeed(t, "repo", "list").Stdout, "repo  "+d.repo.Path+"\né     /gone/é\n"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
	if got := d.succeed(t, "repo", "list", "--names").Stdout; got != "repo\né\n" {
		t.Errorf("got %q", got)
	}

	d.emptyRegistry(t)
	if got := d.succeed(t, "repo", "list"); got.Stdout != "" || got.Stderr != "No repositories registered; register one with: worktrees repo add\n" {
		t.Errorf("got %+v", got)
	}
}

func TestRepoRename(t *testing.T) {
	t.Parallel()

	d := newDesk(t,
		rextest.Session{ID: "s1", Label: "repo/a"}, rextest.Session{ID: "s2", Label: "new/b"},
		rextest.Session{ID: "s3", Label: "repo"}, rextest.Session{ID: "s4", Label: "repo/unknown"})
	d.add(t, "a")
	d.add(t, "b")
	d.register(t, "last", "/gone")

	if got := d.succeed(t, "repo", "rename", "repo", "new"); got.Stdout != "Renamed repository repo to new, with 2 Rex sessions\n" {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t, "session rename s1 new/a")
	if got, want := d.registered(t), []string{"new=" + d.repo.Path, "last=/gone"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}

	// One whose folder is gone has no worktrees, and Rex is not asked.
	d.rex.Fail = map[string]string{"": "no server"}
	if got := d.succeed(t, "repo", "rename", "last", "z"); got.Stdout != "Renamed repository last to z; no session was renamed\n" {
		t.Errorf("got %+v", got)
	}
	if got := d.succeed(t, "repo", "rename", "z", "z"); got.Stdout != "Repository z already has that name; nothing to rename\n" {
		t.Errorf("got %+v", got)
	}
}

func TestRepoRenameRefusesBeforeAnyChange(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/" + strings.Repeat("a", 100)})
	d.add(t, strings.Repeat("a", 100))
	broken := t.TempDir()
	if err := os.Mkdir(filepath.Join(broken, ".jj"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.register(t, "broken", broken)
	before := d.registered(t)

	for args, want := range map[string]string{
		"none new":                          "no repository is registered as none; see the registered repositories with: worktrees repo list",
		"repo a/b":                          `repository name "a/b" must be one path component that does not start with -`,
		"repo broken":                       "broken already names the repository " + broken + "; choose another name",
		"repo " + strings.Repeat("r", 28):   " is 129 bytes; Rex session labels hold at most 128, so give the repository a name of at most 27 bytes",
		"broken " + strings.Repeat("r", 27): "could not list the worktrees of broken at " + broken + ": jj workspace list failed: ",
	} {
		d.refuse(t, append([]string{"repo", "rename"}, strings.Fields(args)...), want)
	}

	d.rex.Fail = map[string]string{"ls": "no server"}
	d.refuse(t, []string{"repo", "rename", "repo", "new"}, "rex ls --json failed: no server")

	if got := d.registered(t); !reflect.DeepEqual(got, before) {
		t.Errorf("got %q; want %q", got, before)
	}
	d.rex.CheckChanges(t)

	d.rex.Fail = map[string]string{"session rename": "it is busy"}
	d.refuse(t, []string{"repo", "rename", "repo", "new"},
		"1 Rex session kept a label under repo/, which no worktree has now; rename it by hand:\n- Rex session s1: ")
	if got := d.registered(t); got[0] != "new="+d.repo.Path {
		t.Errorf("got %q", got)
	}
}

func TestRepoRenameWithoutRoomForAName(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	name := strings.Repeat("a", 128)
	d.add(t, name)

	message := d.refuse(t, []string{"repo", "rename", "repo", "new"},
		", and /"+name+" alone leaves no room for a repository name; rename the worktree first with: worktrees rename repo/"+name+" NEW\n")
	d.follow(t, strings.Replace(message, " NEW\n", " short\n", 1))
	d.succeed(t, "repo", "rename", "repo", "new")
	d.succeed(t, "open", "new/short", "--app", "rex")
}
