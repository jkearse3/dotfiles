package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	_ = os.Unsetenv("JJ_CONFIG") // It would bring the user's configuration back.
	m.Run()
}

func TestCommands(t *testing.T) {
	t.Parallel()

	r := newGit(t)

	for args, want := range map[string]string{
		"root":     r.main,
		"dir tool": filepath.Join(r.main, ".agent/tool"),
	} {
		command, rest, _ := strings.Cut(args, " ")
		line := append([]string{command, "--workspace", r.other}, strings.Fields(rest)...)
		if got := clitest.Run(newCommand(), line...); got != (clitest.Result{Stdout: want + "\n"}) {
			t.Errorf("%s: got %+v; want %q", args, got, want)
		}
	}
}

func TestNewNamesAnEntryAfterTheTimeAndSlug(t *testing.T) {
	t.Parallel()

	r := newGit(t)

	before := time.Now().Truncate(time.Second)
	result := clitest.Run(newCommand(), "new", "--workspace", r.other, "--dir", "notes", "--Fast Note!")
	after := time.Now()

	path := strings.TrimSuffix(result.Stdout, "\n")
	named, err := time.ParseInLocation("2006-01-02-150405-fast-note", filepath.Base(path), time.Local)
	if err != nil || named.Before(before) || named.After(after) {
		t.Errorf("got %+v, %v; want a time from %v to %v", result, err, before, after)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() || filepath.Dir(path) != filepath.Join(r.main, ".agent/notes") {
		t.Errorf("%s is %v, %v; want a folder in the store notes", path, info, err)
	}
}

func TestRefusesACommandLine(t *testing.T) {
	t.Parallel()

	r := newGit(t)

	for args, message := range map[string]string{
		"dir --workspace":                    "flag needs an argument: --workspace",
		"dir --workspace ROOT":               "accepts 1 arg(s), received 0",
		"dir --workspace ROOT ../escape":     `NAME must be lowercase letters, digits, and single hyphens, got "../escape"`,
		"dir --workspace relative tool":      "expected --workspace and an absolute path before the arguments",
		"dir tool --workspace ROOT":          "expected --workspace and an absolute path before the arguments",
		"root --workspace ROOT extra":        `unknown command "extra" for "agent-store root"`,
		"new --workspace ROOT notes":         "accepts 2 arg(s), received 1",
		"new --workspace ROOT notes !!!":     `SLUG needs a letter or digit, got "!!!"`,
		"new --workspace ROOT ../escape a":   `NAME must be lowercase letters, digits, and single hyphens, got "../escape"`,
		"new --workspace ROOT notes --dir a": "accepts 2 arg(s), received 3",
	} {
		got := clitest.Run(newCommand(), strings.Fields(strings.ReplaceAll(args, "ROOT", r.main))...)
		if got.Status != 2 || !strings.HasSuffix(got.Stderr, "\nagent-store: "+message+"\n") {
			t.Errorf("%s: got %+v; want exit 2 and %q", args, got, message)
		}
	}

	if _, err := os.Stat(filepath.Join(r.main, ".agent")); err == nil {
		t.Error("a refused command line created .agent")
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
		{"new --", []string{"--workspace\tabsolute path of a Git worktree or jj workspace"}, none},
		{"new --workspace / --d", []string{"--dir\treserve a folder instead of a file"}, none},
		{"dir --workspace ", nil, dirs},
		{"dir --workspace / ", nil, none},
		{"new --workspace / notes ", nil, none},
	} {
		candidates, directive := clitest.Complete(t, newCommand(), strings.Split(tt.args, " ")...)
		if !slices.Equal(candidates, tt.candidates) || directive != tt.directive {
			t.Errorf("completing %q: got %q, %d; want %q, %d",
				tt.args, candidates, directive, tt.candidates, tt.directive)
		}
	}
}
