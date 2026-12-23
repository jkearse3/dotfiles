package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestEnableAndDisableCanBeRepeated(t *testing.T) {
	t.Parallel()

	primary, linked := newWorktrees(t)

	for range 2 {
		if got, err := enable(linked); err != nil || got != primary {
			t.Fatalf("enable: got %q, %v; want %q", got, err, primary)
		}
		if values := gittest.Run(t, primary, "config", "--local", "--get-all", enrollmentKey); values != "true\n" {
			t.Errorf("enable set %q", values)
		}
	}

	for range 2 {
		if err := disable(linked); err != nil {
			t.Fatalf("disable: %v", err)
		}
		if isEnrolled(primary) {
			t.Error("disable left the repository enrolled")
		}
	}

	if times := evaluate(t, primary); times != 3 {
		t.Errorf("the primary worktree was evaluated %d times; want 3, twice by enable", times)
	}
}

func TestEnableShowsWhatDirenvPrinted(t *testing.T) {
	t.Parallel()

	primary, _ := newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, "broken"), "")

	_, err := enable(primary)
	if err == nil || !strings.HasPrefix(err.Error(), "primary worktree .envrc is not authorized and evaluable: "+primary+"\n") ||
		!strings.Contains(err.Error(), "\noutput of primary\nerror of primary\n") {
		t.Errorf("got %v", err)
	}
	if isEnrolled(primary) {
		t.Error("the repository is enrolled")
	}
}

func TestReportsAConfigurationGitCannotWrite(t *testing.T) {
	t.Parallel()

	primary, _ := newEnrolled(t)
	clitest.WriteFile(t, filepath.Join(primary, ".git/config.lock"), "")

	if _, err := enable(primary); err == nil || !strings.Contains(err.Error(), "could not lock config file") {
		t.Errorf("enable: got %v", err)
	}
	if err := disable(primary); err == nil || !strings.Contains(err.Error(), "could not lock config file") {
		t.Errorf("disable: got %v", err)
	}
}

func TestIsEnrolled(t *testing.T) {
	config := filepath.Join(t.TempDir(), "gitconfig")
	repository := filepath.Join(t.TempDir(), "repository")
	gittest.Init(t, repository)
	gittest.Run(t, repository, "config", "--file", config, enrollmentKey, "true")
	t.Setenv("GIT_CONFIG_GLOBAL", config)

	if isEnrolled(repository) {
		t.Error("the user's own setting opted the repository in")
	}

	for value, want := range map[string]bool{"true": true, "yes": true, "false": false, "maybe": false} {
		gittest.Run(t, repository, "config", "--local", enrollmentKey, value)
		if got := isEnrolled(repository); got != want {
			t.Errorf("%s: got %t; want %t", value, got, want)
		}
	}
}
