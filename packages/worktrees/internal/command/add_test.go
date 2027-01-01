package command_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

func TestAdd(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "commit", "-m", "work")

	path := strings.TrimSuffix(d.succeed(t, "add", "a1").Stdout, "\n")
	a1 := jjtest.At(path)
	if got, want := a1.CommitID(t, "@-"), d.repo.CommitID(t, "trunk()"); got != want {
		t.Errorf("it starts on %s; want %s", got, want)
	}
	if home := os.Getenv("HOME"); !strings.HasPrefix(path, home+"/.worktrees/") {
		t.Errorf("got %s; want it in %s", path, home)
	}

	// @ is that of the checkout where the user is.
	d.dir = path
	a1.Run(t, "commit", "-m", "more")
	path = strings.TrimSuffix(d.succeed(t, "add", "a2", "--base", "@-").Stdout, "\n")
	if got, want := jjtest.At(path).CommitID(t, "@-"), a1.CommitID(t, "@-"); got != want {
		t.Errorf("with a base, it starts on %s; want %s", got, want)
	}

	if got := d.workspaces(t); got != "a1 a2 default" {
		t.Errorf("got the workspaces %s", got)
	}
	d.rex.CheckLabels(t)
}

func TestAddOpensTheWorktree(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.rex.Sessions = []rextest.Session{{ID: "main", Label: "x", Dir: d.repo.Path}, {ID: "last", Label: "y", Dir: "/"}}

	shown := d.succeed(t, "add", "a1", "--open")
	if path := strings.TrimSuffix(shown.Stdout, "\n"); !isThere(filepath.Join(path, ".jj")) || strings.Contains(path, "\n") {
		t.Errorf("got %q", shown.Stdout)
	}
	background := d.script(t, "add", "b1", "--background")
	wantSessions := []operation.Session{{App: "rex", ID: background.Sessions[0].ID, IsCreated: true, IsFocused: new(false)}}
	wantEffects := operation.Effects{Created: true, CreatedSessions: []string{background.Sessions[0].ID}}
	if background.Command != "add" || !background.OK || !reflect.DeepEqual(background.Sessions, wantSessions) || !reflect.DeepEqual(background.Effects, wantEffects) {
		t.Errorf("got %+v", background)
	}

	d.rex.CheckLabels(t, "x", "repo/b1", "repo/a1", "y")
	if n := len(d.rex.Changes); n != 5 || d.rex.Changes[2] != rextest.Shown(rextest.LocalApp, d.rex.Sessions[2].ID) {
		t.Errorf("got %q", d.rex.Changes)
	}
}

func TestAddSuggestsHowToOpenWhatRexRefused(t *testing.T) {
	t.Parallel()

	for _, option := range []string{"--open", "--background"} {
		d := newDesk(t)
		if err := d.registry.Edit(func(r *registry.Registry) error { return r.Rename("repo", "my repo") }); err != nil {
			t.Fatal(err)
		}
		d.rex.Fail = map[string]string{"new": "no server"}

		message := d.refuse(t, []string{"add", "a1", option}, "rex new my repo/a1 --cwd failed: no server; created my repo/a1, retry with: ")
		d.rex.Fail = nil
		d.follow(t, message)
		d.rex.CheckLabels(t, "my repo/a1")
		if isShown := len(d.rex.Changes) == 2; isShown != (option == "--open") {
			t.Errorf("%s: got %q", option, d.rex.Changes)
		}
	}

	d := newDesk(t)
	d.rex.Fail = map[string]string{"new": "no server"}
	got := d.script(t, "add", "a1", "--open")
	if got.Error != operation.SessionError || !got.Partial || !reflect.DeepEqual(got.Effects, operation.Effects{Created: true}) {
		t.Errorf("got %+v", got)
	}
}

func TestAddRefuses(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.add(t, "side")
	fits := strings.Repeat("a", 128-len("repo/"))

	for name, want := range map[string]string{
		"a/b":      "the name must be one path component that does not start with -",
		"":         "the name must be one path component that does not start with -",
		"side":     "repo/side already exists; open it with: worktrees open repo/side",
		fits + "a": "is 129 bytes; Rex session labels hold at most 128, so give a name of at most 123 bytes",
	} {
		d.refuse(t, []string{"add", name}, want)
	}
	if got := d.workspaces(t); got != "default side" {
		t.Errorf("got the workspaces %s", got)
	}
	d.succeed(t, "add", fits)
	// A leading hyphen in a revision must reach the revset parser.
	d.refuse(t, []string{"add", "a1", "--base", "-x"}, "Failed to parse revset")

	d.dir = t.TempDir()
	d.refuse(t, []string{"add", "a1"}, "is not in a jj repository: ", "; run worktrees add inside the repository the worktree belongs to")
}

func TestAddRunsAllPreparationsBeforeOpening(t *testing.T) {
	d := newDesk(t)
	for _, program := range []string{"codex-worktree", "worktree-include", "direnv-worktree"} {
		t.Setenv("PATH", pathWith(t, program, `echo "`+program+` $*" >> "$LOG"
echo progress
case "$FAIL" in *`+program+`*) exit 3 ;; esac
`))
	}
	for name, fail := range map[string]string{
		"ready":  "",
		"first":  "codex-worktree",
		"middle": "worktree-include",
		"last":   "direnv-worktree",
		"both":   "codex-worktree worktree-include",
	} {
		t.Run(name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "log")
			t.Setenv("LOG", log)
			t.Setenv("FAIL", fail)
			path := filepath.Join(t.TempDir(), "two words")
			got := d.script(t, "add", name, "--path", path, "--open")
			want := "codex-worktree prepare " + path + "\nworktree-include " + path + "\ndirenv-worktree prepare " + path + "\n"
			if calls := read(t, log); calls != want {
				t.Errorf("got %q, want %q", calls, want)
			}
			if got.Path != path || got.Worktree != "repo/"+name || !isThere(filepath.Join(path, ".jj")) {
				t.Fatalf("checkout missing: %+v", got)
			}
			if fail == "" {
				if !got.OK || !got.Effects.Created || len(got.Sessions) != 1 {
					t.Errorf("got %+v", got)
				}
				return
			}
			if got.OK || !got.Partial || !got.WorkspacePresent || got.Effects.Created || len(got.Sessions) != 0 {
				t.Errorf("got %+v", got)
			}
			var retries []string
			for _, program := range strings.Fields(fail) {
				if program != "worktree-include" {
					program += " prepare"
				}
				retries = append(retries, program+" '"+path+"'")
			}
			if !strings.HasSuffix(got.Message, "rerun: "+strings.Join(retries, "; ")) {
				t.Errorf("retry: %s", got.Message)
			}
		})
	}
	d.rex.CheckLabels(t, "repo/ready")
}

func TestAddKeepsWarningsOffStdout(t *testing.T) {
	d := newDesk(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[[skills.config]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.repo.Run(t, "config", "set", "--repo", "snapshot.max-new-file-size", "1")
	if err := os.WriteFile(filepath.Join(d.repo.Path, "oversized"), []byte("too big"), 0o600); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "side")
	got := d.succeed(t, "add", "side", "--base", "@", "--path", path, "-o")
	if got.Stdout != path+"\n" || !strings.Contains(got.Stderr, "oversized") ||
		!strings.Contains(got.Stderr, "warning: retry with codex-worktree sync") {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckLabels(t, "repo/side")
}

func TestAddCopiesLocalFiles(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.repo.Run(t, "config", "set", "--repo", "git.colocate", "false")
	for file, content := range map[string]string{".worktreeinclude": ".env\n", ".gitignore": ".env\n", ".env": "local"} {
		if err := os.WriteFile(filepath.Join(d.repo.Path, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	path := strings.TrimSuffix(d.succeed(t, "add", "side").Stdout, "\n")
	if got := read(t, filepath.Join(path, ".env")); got != "local" {
		t.Errorf("copied %q", got)
	}
}

func TestAddRegistersTheRepository(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.registry = registry.File(filepath.Join(t.TempDir(), "repositories.json"))

	d.refuse(t, []string{"add", strings.Repeat("a", 200)}, "repo/aaa", "so give a name of at most 123 bytes")
	if got := d.registered(t); got != nil {
		t.Errorf("a refusal registered %q", got)
	}

	predicted := d.succeed(t, "path", "--default", "a1").Stdout
	first := d.succeed(t, "add", "a1")
	if actual := d.succeed(t, "path", "a1").Stdout; actual != predicted || first.Stdout != actual {
		t.Errorf("predicted %q, created %q, resolved %q", predicted, first.Stdout, actual)
	}
	if want := "Registered " + d.repo.Path + " as repo, so its worktrees are managed\n"; !strings.HasPrefix(first.Stderr, want) || strings.Contains(first.Stdout, "Registered") {
		t.Errorf("got %+v; want %s", first, want)
	}
	if got, want := d.registered(t), []string{"repo=" + d.repo.Path}; !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
	if second := d.succeed(t, "add", "a2"); strings.Contains(second.Stderr, "egistered") {
		t.Errorf("got %+v", second)
	}

	// Another repository has the name of its folder.
	other := jjtest.Init(t)
	d.dir = other.Path
	message := d.refuse(t, []string{"add", "b1"}, "repo already names the repository "+d.repo.Path, "; then run: worktrees add b1\n")
	d.follow(t, strings.ReplaceAll(message, "; then run: worktrees add b1", ""))
	got := d.script(t, "add", "b1")
	if name := filepath.Base(filepath.Dir(other.Path)) + "-repo"; !got.OK || got.Worktree != name+"/b1" || got.Effects.Registered != "" {
		t.Errorf("got %+v; want it in %s", got, name)
	}

	third := jjtest.Init(t)
	d.dir = third.Path
	d.registry = registry.File(filepath.Join(t.TempDir(), "repositories.json"))
	if got := d.script(t, "add", "c1"); got.Effects.Registered != "repo" || !got.Effects.Created {
		t.Errorf("got %+v", got)
	}
}

func TestAddAtPath(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	side.Run(t, "describe", "-m", "base in side")
	d.dir = side.Path
	want := filepath.Join(filepath.Dir(side.Path), "two words")
	got := d.script(t, "add", "auth", "--path", "../two words", "--base", "@", "-b")
	if !got.OK || got.Path != want || got.Worktree != "repo/auth" {
		t.Fatalf("got %+v, want %s", got, want)
	}
	if parent := jjtest.At(want).CommitID(t, "@-"); parent != side.CommitID(t, "@") {
		t.Errorf("wrong base %s", parent)
	}
	d.rex.CheckLabels(t, "repo/auth")
	if actual := d.succeed(t, "path", "auth").Stdout; actual != want+"\n" {
		t.Errorf("path printed %q", actual)
	}
	if predicted := d.succeed(t, "path", "--default", "auth").Stdout; predicted == want+"\n" {
		t.Error("prediction followed the explicit destination")
	}

	empty := t.TempDir()
	d.refuse(t, []string{"add", "auth", "--path", empty}, "already exists")
	if actual := d.succeed(t, "add", "other", "--path", empty).Stdout; actual != empty+"\n" {
		t.Errorf("absolute destination: got %q", actual)
	}
	occupied := t.TempDir()
	file := filepath.Join(occupied, "keep")
	if err := os.WriteFile(file, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.refuse(t, []string{"add", "blocked", "--path", occupied})
	if got := read(t, file); got != "original" || isThere(filepath.Join(occupied, ".jj")) {
		t.Errorf("occupied folder changed: %q", got)
	}
	d.refuse(t, []string{"add", "empty", "--path", ""}, "--path requires")
}

func TestAddRetryKeepsOptions(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.dir = jjtest.Init(t).Path
	got := d.script(t, "add", "auth", "--path", "../two words", "--base", "@", "-o")
	if got.OK || !strings.HasSuffix(got.Message, "then run: worktrees add auth '--path=../two words' --base=@ --open=true --json=true") {
		t.Errorf("lost options in %+v", got)
	}
}

func TestAddRefusesFolderKeptAfterRename(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	path := strings.TrimSuffix(d.succeed(t, "add", "login").Stdout, "\n")
	d.succeed(t, "rename", "login", "auth")
	d.refuse(t, []string{"add", "login"}, path+" holds workspace auth")
	if got := d.succeed(t, "path", "auth").Stdout; got != path+"\n" {
		t.Errorf("renamed workspace moved to %q", got)
	}
}
