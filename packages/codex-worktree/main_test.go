package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	git "github.com/jkearse3/dotfiles/packages/go-git"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	clitest.RunAs("codex-worktree", main)
	defer gittest.Isolate()()
	m.Run()
}

// fixture is a repository with the skill x, a linked worktree, and a user's files.
// A test that uses it sets variables for the commands it runs, so it cannot run beside
// others.
type fixture struct {
	primary, linked, config, state string
}

func newFixture(t *testing.T) fixture {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	f := fixture{
		primary: filepath.Join(dir, "primary"),
		linked:  filepath.Join(dir, "linked"),
		config:  filepath.Join(dir, "codex/config.toml"),
		state:   filepath.Join(dir, "state/codex-worktree"),
	}
	t.Setenv("CODEX_HOME", filepath.Dir(f.config))
	t.Setenv("XDG_STATE_HOME", filepath.Dir(f.state))

	gittest.Init(t, f.primary)
	clitest.WriteFile(t, filepath.Join(f.primary, "x/SKILL.md"), "")
	gittest.Run(t, f.primary, "worktree", "add", "-q", "--detach", f.linked)

	return f
}

// entry returns the setting of the skill x in the checkout root, as sync writes it.
func entry(root string, enabled bool) string {
	return fmt.Sprintf("[[skills.config]]\npath = \"%s/x/SKILL.md\"\nenabled = %t\n", root, enabled)
}

// check runs a command line that has to succeed with want on stdout, and checks what
// the config then holds.
func (f fixture) check(t *testing.T, args, want, config string) {
	t.Helper()

	got := clitest.Run(newCommand(), strings.Fields(args)...)
	if got != (clitest.Result{Stdout: want}) {
		t.Errorf("%s: got %+v; want %q", args, got, want)
	}

	f.checkConfig(t, config)
}

func (f fixture) checkConfig(t *testing.T, want string) {
	t.Helper()

	if got, err := os.ReadFile(f.config); string(got) != want || err != nil {
		t.Errorf("the config is %v\n%s\nwant\n%s", err, got, want)
	}
}

// The life of a copied setting: made, followed when the first one changes, and removed
// with its worktree.
func TestCommands(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	const rest = "# mine\nmodel = \"m\"\n\n"
	ignored, enabled := rest+entry(f.primary, false), rest+entry(f.primary, true)
	skill := f.linked + "/x/SKILL.md"

	clitest.WriteFile(t, f.config, ignored)
	for _, command := range []string{"status", "sync"} {
		f.check(t, command, "Codex config: ignore skill "+skill+"\nPreview only\n", ignored)
	}
	f.check(t, "prune", "No changes\n", ignored)
	if _, err := os.Stat(f.state); err == nil {
		t.Error("a preview wrote state")
	}

	copied := ignored + "\n" + entry(f.linked, false)
	f.check(t, "sync --apply", "Codex config: ignore skill "+skill+"\n", copied)
	f.check(t, "sync --apply", "", copied)
	f.check(t, "status", "No changes\n", copied)

	changed := strings.Replace(copied, ignored, enabled, 1)
	clitest.WriteFile(t, f.config, changed)
	copied = enabled + "\n" + entry(f.linked, true)
	f.check(t, "sync --apply", "Codex config: enable skill "+skill+"\n", copied)

	gittest.Run(t, f.primary, "worktree", "remove", f.linked)
	f.check(t, "status", "prune "+skill+"\nPreview only\n", copied)
	f.check(t, "prune --apply", "prune "+skill+"\n", enabled)
	f.check(t, "prune --apply", "", enabled)
}

func TestSyncFromALinkedWorktree(t *testing.T) {
	f := newFixture(t)
	clitest.WriteFile(t, f.config, entry(f.primary, false))

	inside := filepath.Join(f.linked, "inside")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(inside)

	f.check(t, "sync --apply", "Codex config: ignore skill "+f.linked+"/x/SKILL.md\n",
		entry(f.primary, false)+"\n"+entry(f.linked, false))
}

// Git still lists these paths, which are no worktrees of the repository any more.
func TestSyncSkipsStaleWorktrees(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	clitest.WriteFile(t, f.config, entry(f.primary, false))

	if err := os.RemoveAll(f.linked); err != nil {
		t.Fatal(err)
	}
	f.check(t, "status", "No changes\n", entry(f.primary, false))

	gittest.Init(t, f.linked)
	f.check(t, "status", "No changes\n", entry(f.primary, false))

	inside := filepath.Join(f.primary, "inside")
	gittest.Run(t, f.primary, "worktree", "add", "-q", "--detach", inside)
	if err := os.Remove(filepath.Join(inside, ".git")); err != nil {
		t.Fatal(err)
	}
	f.check(t, "status", "No changes\n", entry(f.primary, false))
}

// Git lists the Git directory in place of the primary checkout when it is not in there.
func TestSyncNeedsThePrimaryCheckout(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	clitest.WriteFile(t, f.config, entry(f.primary, false))
	separate := filepath.Join(filepath.Dir(f.primary), "separate")
	gittest.Run(t, f.primary, "init", "-q", "--separate-git-dir", separate)

	want := clitest.Result{
		Status: 1,
		Stderr: "codex-worktree: primary checkout unavailable: " + separate + "\n",
	}
	if got := clitest.Run(newCommand(), "sync", "--apply"); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}

	f.check(t, "prune", "No changes\n", entry(f.primary, false))
}

func TestSyncIgnoresABareRepository(t *testing.T) {
	f := newFixture(t)
	bare := filepath.Join(filepath.Dir(f.primary), "bare")
	gittest.Run(t, f.primary, "clone", "-q", "--bare", ".", bare)
	linked := filepath.Join(filepath.Dir(f.primary), "of-bare")
	gittest.Run(t, bare, "worktree", "add", "-q", "--detach", linked)
	clitest.WriteFile(t, f.config, entry(linked, false))
	t.Chdir(linked)

	f.check(t, "status", "No changes\n", entry(linked, false))
}

func TestPrepareCommand(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	other := filepath.Join(filepath.Dir(f.linked), "other")
	gittest.Run(t, f.primary, "worktree", "add", "-q", "--detach", other)
	config := entry(f.primary, false)
	clitest.WriteFile(t, f.config, config)

	if got := clitest.Run(newCommand(), "prepare", f.primary); got != (clitest.Result{}) {
		t.Errorf("the primary checkout: got %+v", got)
	}
	f.checkConfig(t, config)

	want := clitest.Result{Stderr: "Codex config: ignore skill " + other + "/x/SKILL.md\n"}
	if got := clitest.Run(newCommand(), "prepare", other); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
	f.checkConfig(t, config+"\n"+entry(other, false))
}

func TestPrepareCommandTakesAnyDirectoryInside(t *testing.T) {
	f := newFixture(t)
	clitest.WriteFile(t, f.config, entry(f.primary, false))
	inside := filepath.Join(f.linked, "inside")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(f.linked)

	want := clitest.Result{Stderr: "Codex config: ignore skill " + f.linked + "/x/SKILL.md\n"}
	if got := clitest.Run(newCommand(), "prepare", "inside"); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
	f.checkConfig(t, entry(f.primary, false)+"\n"+entry(f.linked, false))
}

// Whoever creates a worktree goes on when its settings cannot be copied.
func TestNewWorktreeOnlyWarns(t *testing.T) {
	f := newFixture(t)
	clitest.WriteFile(t, f.config, "[[skills.config]]\n")
	t.Chdir(f.linked)

	invalid := f.config + ": expected a skill path and boolean enabled in skills.config"
	for command, want := range map[string]string{
		"prepare .":              invalid,
		"prepare missing":        "not a directory: missing",
		"post-checkout 000 12 1": invalid,
	} {
		want := clitest.Result{Stderr: "codex-worktree: " + want + "\nwarning: retry with codex-worktree sync\n"}
		if got := clitest.Run(newCommand(), strings.Fields(command)...); got != want {
			t.Errorf("%s: got %+v; want %+v", command, got, want)
		}
	}

	if got := clitest.Run(newCommand(), "prepare", f.primary); got != (clitest.Result{}) {
		t.Errorf("the primary checkout: got %+v", got)
	}

	// An ordinary checkout is over before anything can fail.
	t.Setenv("CODEX_HOME", "relative")
	for _, command := range []string{
		"post-checkout",
		"post-checkout 000 12",
		"post-checkout 12 12 1",
		"post-checkout 000 12 0",
	} {
		if got := clitest.Run(newCommand(), strings.Fields(command)...); got != (clitest.Result{}) {
			t.Errorf("%s: got %+v", command, got)
		}
	}
}

func TestNoConfig(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)

	for command, want := range map[string]clitest.Result{
		"status":              {Stdout: "No Codex config at " + f.config + "\n"},
		"sync --apply":        {Stdout: "No Codex config at " + f.config + "\n"},
		"prepare " + f.linked: {},
	} {
		if got := clitest.Run(newCommand(), strings.Fields(command)...); got != want {
			t.Errorf("%s: got %+v; want %+v", command, got, want)
		}
	}
	if _, err := os.Stat(f.state); err == nil {
		t.Error("it wrote state")
	}

	t.Setenv("CODEX_HOME", os.DevNull)
	if got := clitest.Run(newCommand(), "prepare", f.linked); got != (clitest.Result{}) {
		t.Errorf("a config that cannot be there: got %+v", got)
	}
}

// Every new worktree runs prepare, mostly in repositories without any settings.
func TestApplyWritesNoEmptyHistory(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.linked)
	clitest.WriteFile(t, f.config, "model = \"m\"\n")

	if got := clitest.Run(newCommand(), "prepare", "."); got != (clitest.Result{}) {
		t.Errorf("got %+v", got)
	}
	if records, err := filepath.Glob(f.state + "/*.json"); len(records) > 0 || err != nil {
		t.Errorf("got %q, %v", records, err)
	}
}

func TestApplyKeepsTheFilesPrivate(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	clitest.WriteFile(t, f.config, entry(f.primary, false))
	if err := os.Chmod(f.config, 0o640); err != nil {
		t.Fatal(err)
	}

	if got := clitest.Run(newCommand(), "sync", "--apply"); got.Status != 0 {
		t.Fatalf("got %+v", got)
	}

	records, err := filepath.Glob(f.state + "/*.json")
	if err != nil || len(records) != 1 {
		t.Fatalf("got %q, %v", records, err)
	}
	for path, want := range map[string]fs.FileMode{
		f.config:   0o640,
		f.state:    fs.ModeDir | 0o700,
		records[0]: 0o600,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode() != want {
			t.Errorf("%s: got %v, %v; want %v", path, info.Mode(), err, want)
		}
	}
}

func TestApplyRefusesALinkedConfig(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	target := filepath.Join(f.primary, "config.toml")
	clitest.WriteFile(t, target, entry(f.primary, false))
	if err := os.Mkdir(filepath.Dir(f.config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, f.config); err != nil {
		t.Fatal(err)
	}

	want := clitest.Result{
		Status: 1,
		Stdout: "Codex config: ignore skill " + f.linked + "/x/SKILL.md\n",
		Stderr: "codex-worktree: refusing to replace non-regular config: " + f.config + "\n",
	}
	if got := clitest.Run(newCommand(), "sync", "--apply"); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
	f.checkConfig(t, entry(f.primary, false))

	both := entry(f.primary, false) + entry(f.linked, false)
	clitest.WriteFile(t, target, both)
	f.check(t, "sync --apply", "", both)
}

// The delete character is the one that a TOML file cannot have as sync writes it.
func TestApplyStopsWhenItCannotWriteAPath(t *testing.T) {
	f := newFixture(t)
	gittest.Run(t, f.primary, "worktree", "add", "-q", "--detach", f.linked+"\x7f")
	config := entry(f.primary, false)
	clitest.WriteFile(t, f.config, config)
	t.Chdir(f.primary)

	got := clitest.Run(newCommand(), "sync", "--apply")
	if got.Status != 1 || !strings.HasPrefix(got.Stderr, "codex-worktree: "+f.config+": cannot write the changes: ") {
		t.Errorf("got %+v", got)
	}
	f.checkConfig(t, config)
	if records, err := filepath.Glob(f.state + "/*.json"); len(records) > 0 || err != nil {
		t.Errorf("got %q, %v", records, err)
	}
}

func TestRunsAtTheSameTimeLoseNothing(t *testing.T) {
	f := newFixture(t)
	clitest.WriteFile(t, f.config, entry(f.primary, false))
	t.Chdir(f.primary)

	var added []string
	for i := range 6 {
		added = append(added, fmt.Sprintf("%s%d", f.linked, i))
		gittest.Run(t, f.primary, "worktree", "add", "-q", "--detach", added[i])
	}

	var group sync.WaitGroup
	for _, root := range added {
		group.Go(func() {
			if got := clitest.Run(newCommand(), "prepare", root); got.Status != 0 || strings.Contains(got.Stderr, "warning") {
				t.Errorf("%s: got %+v", root, got)
			}
		})
	}
	group.Wait()

	config, err := readSettings(f.config)
	if err != nil {
		t.Fatal(err)
	}

	record, err := files{f.config, f.state}.history(f.primary)
	if err != nil {
		t.Fatal(err)
	}

	copied, err := readHistory(record)
	if err != nil {
		t.Fatal(err)
	}

	for _, root := range added {
		if len(config.rules[root+"/x/SKILL.md"]) != 1 || len(copied[root]) != 1 {
			t.Errorf("%s: got %v and %v", root, config.rules, copied)
		}
	}
}

func TestReplaceSettingsNoticesAChange(t *testing.T) {
	t.Parallel()

	config := filepath.Join(t.TempDir(), "config.toml")
	clitest.WriteFile(t, config, first)
	read, err := readSettings(config)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WriteFile(t, config, second)
	p := newPlan()
	p.added = addNew(0)
	if err := replaceSettings(config, read, p); err == nil || !strings.HasSuffix(err.Error(), "changed during sync, retry") {
		t.Errorf("got %v", err)
	}
	if got, err := os.ReadFile(config); string(got) != second || err != nil {
		t.Errorf("the config is %q, %v", got, err)
	}
}

func TestLockKeepsOthersOut(t *testing.T) {
	t.Parallel()

	state := filepath.Join(t.TempDir(), "new/state")
	unlock, err := lock(state)
	if err != nil {
		t.Fatal(err)
	}

	other, err := os.Open(filepath.Join(state, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()

	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Errorf("while it is locked: got %v", err)
	}

	unlock()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		t.Errorf("once it is unlocked: got %v", err)
	}
}

func TestLocationsMustBeAbsolute(t *testing.T) {
	for _, name := range []string{"CODEX_HOME", "XDG_STATE_HOME"} {
		t.Run(name, func(t *testing.T) {
			newFixture(t)
			t.Setenv(name, "relative")

			want := clitest.Result{
				Status: 1,
				Stderr: "codex-worktree: CODEX_HOME and XDG_STATE_HOME must be absolute\n",
			}
			if got := clitest.Run(newCommand(), "status"); got != want {
				t.Errorf("got %+v; want %+v", got, want)
			}
		})
	}
}

func TestLocationsDefaultToTheHomeDirectory(t *testing.T) {
	t.Setenv("HOME", "/home")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")

	got, err := findFiles()
	if want := (files{"/home/.codex/config.toml", "/home/.local/state/codex-worktree"}); got != want || err != nil {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]cobra.ShellCompDirective{
		"status":        cobra.ShellCompDirectiveNoFileComp,
		"sync":          cobra.ShellCompDirectiveNoFileComp,
		"post-checkout": cobra.ShellCompDirectiveNoFileComp,
		"prepare":       cobra.ShellCompDirectiveFilterDirs,
	} {
		if candidates, got := clitest.Complete(t, newCommand(), command, ""); len(candidates) > 0 || got != want {
			t.Errorf("completing %s: got %q, %d; want nothing, %d", command, candidates, got, want)
		}
	}

	for word, want := range map[string][]string{
		"": {
			"post-checkout\thandle Git's post-checkout hook",
			"prepare\tsync a new linked worktree as the post-checkout hook does",
			"prune\tremove unchanged copies for deleted worktrees",
			"status\tshow sync and prune previews",
			"sync\tmatch linked worktrees to the primary checkout",
		},
		"--": {"--help\thelp for codex-worktree"},
	} {
		if got, _ := clitest.Complete(t, newCommand(), word); !slices.Equal(got, want) {
			t.Errorf("completing %q: got %q; want %q", word, got, want)
		}
	}
}

// Only Git knows what it gives the hook, so this test runs the program from one.
func TestHook(t *testing.T) {
	f := newFixture(t)
	t.Chdir(f.primary)
	config := entry(f.primary, false)
	clitest.WriteFile(t, f.config, config)

	global := filepath.Join(t.TempDir(), "gitconfig")
	gittest.Run(t, f.primary, "config", "--file", global, "hook.codex.event", "post-checkout")
	gittest.Run(t, f.primary, "config", "--file", global, "hook.codex.command", clitest.Install(t)+" post-checkout")
	run := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = f.primary
		cmd.Env = append(git.Environ(), "GIT_CONFIG_GLOBAL="+global)

		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("git %q: %v", args, err)
		}

		return string(output)
	}

	if got := run("checkout", "-q", "-b", "other"); got != "" {
		t.Errorf("an ordinary checkout printed %q", got)
	}
	f.checkConfig(t, config)

	added := filepath.Join(filepath.Dir(f.linked), "added")
	want := "Codex config: ignore skill " + added + "/x/SKILL.md\n"
	if got := run("worktree", "add", "-q", "--detach", added); got != want {
		t.Errorf("a new worktree printed %q; want %q", got, want)
	}
	f.checkConfig(t, config+"\n"+entry(added, false))
}
