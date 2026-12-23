package main

import (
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
	clitest.RunAs("direnv-worktree", main)
	defer gittest.Isolate()()
	m.Run()
}

func TestCommands(t *testing.T) {
	primary, linked := newWorktrees(t)

	t.Chdir(linked)
	for _, tt := range []struct{ command, want string }{
		{"enable", "Enabled automatic direnv preparation for linked worktrees in " + primary + "\n"},
		{"post-checkout", ""},
		{"prepare", ""},
		{"disable", "Disabled automatic direnv preparation for this repository\n"},
	} {
		if got := clitest.Run(newCommand(), tt.command); got != (clitest.Result{Stdout: tt.want}) {
			t.Errorf("%s: got %+v; want %q", tt.command, got, tt.want)
		}
	}

	checkPrepared(t, linked)
}

func TestPrepareCommandTakesAWorktree(t *testing.T) {
	t.Parallel()

	_, linked := newEnrolled(t)

	if got := clitest.Run(newCommand(), "prepare", linked); got != (clitest.Result{}) {
		t.Errorf("got %+v", got)
	}
	checkPrepared(t, linked)

	missing := filepath.Join(linked, "missing")
	want := clitest.Result{
		Status: 1,
		Stderr: "direnv-worktree: not a directory: " + missing + "\n",
	}
	if got := clitest.Run(newCommand(), "prepare", missing); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	for command, want := range map[string]cobra.ShellCompDirective{
		"enable":        cobra.ShellCompDirectiveNoFileComp,
		"disable":       cobra.ShellCompDirectiveNoFileComp,
		"post-checkout": cobra.ShellCompDirectiveNoFileComp,
		"prepare":       cobra.ShellCompDirectiveFilterDirs,
	} {
		candidates, got := clitest.Complete(t, newCommand(), command, "")
		if len(candidates) > 0 || got != want {
			t.Errorf("completing %s: got %q, %d; want nothing, %d", command, candidates, got, want)
		}

		options, _ := clitest.Complete(t, newCommand(), command, "--")
		if want := []string{"--help\thelp for " + command}; !slices.Equal(options, want) {
			t.Errorf("completing %s --: got %q; want %q", command, options, want)
		}
	}

	for word, want := range map[string][]string{
		"": {
			"disable\tdisable automatic direnv preparation for linked worktrees",
			"enable\tenable automatic direnv preparation for linked worktrees",
			"post-checkout\thandle Git's post-checkout hook",
			"prepare\tprepare a new linked worktree as the post-checkout hook does",
		},
		"--": {"--help\thelp for direnv-worktree"},
	} {
		if got, _ := clitest.Complete(t, newCommand(), word); !slices.Equal(got, want) {
			t.Errorf("completing %q: got %q; want %q", word, got, want)
		}
	}
}

// hooked returns a function that returns a Git command which runs direnv-worktree
// as its post-checkout hook, beside the primary checkout of a repository.
func hooked(t *testing.T, primary string) func(args ...string) *exec.Cmd {
	t.Helper()

	config := filepath.Join(t.TempDir(), "gitconfig")
	gittest.Run(t, primary, "config", "--file", config, "hook.prepare.event", "post-checkout")
	gittest.Run(t, primary, "config", "--file", config, "hook.prepare.command",
		clitest.Install(t)+" post-checkout")

	return func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = filepath.Dir(primary)
		cmd.Env = append(git.Environ(), "GIT_CONFIG_GLOBAL="+config)

		return cmd
	}
}

// Only Git knows what it gives the hook, so these tests run the program from one.

func TestHookPreparesANewWorktree(t *testing.T) {
	t.Parallel()

	for name, option := range map[string]string{"branch": "-bfeature", "detached": "--detach", "new\nline": "--detach"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary, _ := newEnrolled(t)
			added := filepath.Join(filepath.Dir(primary), name)

			output, err := hooked(t, primary)("-C", "primary", "worktree", "add", "-q", option, added).CombinedOutput()
			if err != nil || len(output) > 0 {
				t.Errorf("git printed %q, %v", output, err)
			}
			checkPrepared(t, added)
		})
	}
}

func TestHookLeavesOtherCheckoutsAlone(t *testing.T) {
	t.Parallel()

	primary, linked := newEnrolled(t)
	command := hooked(t, primary)
	clone := filepath.Join(filepath.Dir(primary), "clone")

	for _, args := range []string{
		"-C linked checkout -q -b other",
		"clone -q -c " + enrollmentKey + "=true primary clone",
	} {
		if output, err := command(strings.Fields(args)...).CombinedOutput(); err != nil || len(output) > 0 {
			t.Errorf("git %s printed %q, %v", args, output, err)
		}
	}

	checkBlocked(t, linked)
	checkBlocked(t, clone)
}

func TestHookFailureKeepsTheWorktree(t *testing.T) {
	t.Parallel()

	primary, _ := newEnrolled(t)
	clitest.WriteFile(t, envrc(primary), "echo changed\n")
	mustDirenv(t, "allow", envrc(primary))

	output, err := hooked(t, primary)("-C", "primary", "worktree", "add", "-q", "--detach", "../new").CombinedOutput()
	if err == nil || !strings.Contains(string(output), "direnv-worktree: target .envrc differs") {
		t.Errorf("git printed %q, %v", output, err)
	}
	checkBlocked(t, filepath.Join(filepath.Dir(primary), "new"))
}
