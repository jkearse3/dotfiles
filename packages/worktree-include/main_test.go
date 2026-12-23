package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	git "github.com/jkearse3/dotfiles/packages/go-git"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	clitest.RunAs("worktree-include", main)
	defer gittest.Isolate()()
	m.Run()
}

func TestCommandPrintsWhatHappened(t *testing.T) {
	primary, linked := newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, includeFile), ".env*\n")
	clitest.WriteFile(t, filepath.Join(primary, ".env"), "SECRET=1\n")
	clitest.WriteFile(t, filepath.Join(primary, ".env.edited"), "SOURCE=1\n")
	clitest.WriteFile(t, filepath.Join(linked, ".env.edited"), "EDITED=1\n")
	const kept = "worktree-include: kept existing .env.edited (differs from source)\n"

	want := clitest.Result{
		Stdout: "would copy .env\n",
		Stderr: kept,
	}
	if got := clitest.Run(newCommand(), "--dry-run", linked); got != want {
		t.Errorf("a dry run: got %+v; want %+v", got, want)
	}

	t.Chdir(linked)
	want = clitest.Result{
		Stdout: "copied .env\n",
		Stderr: kept,
	}
	if got := clitest.Run(newCommand()); got != want {
		t.Errorf("the current directory: got %+v; want %+v", got, want)
	}
}

func TestCommandRefusesArguments(t *testing.T) {
	t.Parallel()

	for args, message := range map[string]string{
		"one two":                         "expected one DESTINATION, got 2 arguments",
		"--post-checkout old new":         "--post-checkout needs PREVIOUS_HEAD, NEW_HEAD, and CHECKOUT_KIND",
		"--post-checkout old new 1 extra": "--post-checkout cannot be combined with other arguments",
		"--post-checkout --dry-run o n 1": "--post-checkout cannot be combined with other arguments",
	} {
		got := clitest.Run(newCommand(), strings.Fields(args)...)
		if got.Status != 2 || !strings.HasSuffix(got.Stderr, "\nworktree-include: "+message+"\n") {
			t.Errorf("%s: got %+v; want exit 2 and %q", args, got, message)
		}
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	const none, dirs = cobra.ShellCompDirectiveNoFileComp, cobra.ShellCompDirectiveFilterDirs

	for _, tt := range []struct {
		args       string
		candidates []string
		directive  cobra.ShellCompDirective
	}{
		{"", nil, dirs},
		{"--post-checkout ", nil, none},
		{"--", []string{
			"--dry-run\treport what would be copied without writing anything",
			"--help\thelp for worktree-include",
			"--post-checkout\trun as Git's post-checkout hook",
		}, none},
	} {
		candidates, directive := clitest.Complete(t, newCommand(), strings.Split(tt.args, " ")...)
		if !slices.Equal(candidates, tt.candidates) || directive != tt.directive {
			t.Errorf("completing %q: got %q, %d; want %q, %d",
				tt.args, candidates, directive, tt.candidates, tt.directive)
		}
	}
}

// newHookedWorktree returns the primary checkout of a repository whose include
// file selects .env, and a function that returns a Git command which runs
// worktree-include as its post-checkout hook.
func newHookedWorktree(t *testing.T) (primary string, command func(args ...string) *exec.Cmd) {
	t.Helper()

	primary, _ = newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, includeFile), ".env\n")
	clitest.WriteFile(t, filepath.Join(primary, ".env"), "SECRET=1\n")

	config := filepath.Join(t.TempDir(), "gitconfig")
	gittest.Run(t, primary, "config", "--file", config, "hook.include.event", "post-checkout")
	gittest.Run(t, primary, "config", "--file", config, "hook.include.command",
		clitest.Install(t)+" --post-checkout")

	return primary, func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = filepath.Dir(primary)
		cmd.Env = append(git.Environ(), "GIT_CONFIG_GLOBAL="+config)

		return cmd
	}
}

// Only Git knows what it gives the hook, so these tests run the program from one.

func TestHookPopulatesANewWorktree(t *testing.T) {
	t.Parallel()

	for name, option := range map[string]string{"branch": "-bfeature", "detached": "--detach"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary, command := newHookedWorktree(t)

			output, err := command("-C", "primary", "worktree", "add", "-q", option, "../new").CombinedOutput()
			if err != nil || string(output) != "copied .env\n" {
				t.Errorf("git printed %q, %v", output, err)
			}
			if files := untracked(t, filepath.Join(filepath.Dir(primary), "new")); files[".env"] != "SECRET=1\n" {
				t.Errorf("the worktree holds %q", files)
			}
		})
	}
}

func TestHookLeavesOtherCheckoutsAlone(t *testing.T) {
	t.Parallel()

	primary, command := newHookedWorktree(t)
	if err := os.Mkdir(filepath.Join(filepath.Dir(primary), "files"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, args := range []string{
		"-C linked checkout -q -b other",
		"clone -q primary clone",
		"clone -q --separate-git-dir separate.git primary separate",
		"init -q --bare -b unborn bare.git",
		"-C bare.git fetch -q ../primary main:main",
		"--git-dir bare.git --work-tree files checkout -q main",
	} {
		if output, err := command(strings.Fields(args)...).CombinedOutput(); err != nil || len(output) > 0 {
			t.Errorf("git %s printed %q, %v", args, output, err)
		}
	}
}

func TestHookFailureFailsGit(t *testing.T) {
	t.Parallel()

	primary, command := newHookedWorktree(t)
	lock(t, filepath.Join(primary, ".env"), 0)

	output, err := command("-C", "primary", "worktree", "add", "-q", "--detach", "../new").CombinedOutput()
	if err == nil || !strings.Contains(string(output), "worktree-include: could not copy ") {
		t.Errorf("git printed %q, %v", output, err)
	}
}
