package fzf_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	fzf "github.com/jkearse3/dotfiles/packages/go-fzf"
)

// With --filter, fzf needs no terminal.
func TestPick(t *testing.T) {
	t.Parallel()

	for option, want := range map[string]string{
		"--filter=b": "bar\nbaz\n",
		"--filter=x": "",
	} {
		if got, err := fzf.Pick(t.Output(), "foo\nbar\nbaz\n", "--no-sort", option); got != want || err != nil {
			t.Errorf("%s: got %q, %v; want %q", option, got, err, want)
		}
	}
}

func TestPickIsInterrupted(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "fzf"), []byte("#!/bin/sh\necho foo\nexit 130\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	if got, err := fzf.Pick(t.Output(), "foo\n"); got != "" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPickFails(t *testing.T) {
	t.Parallel()

	var screen strings.Builder
	got, err := fzf.Pick(&screen, "foo\n", "--no-such-option")
	if exit, ok := errors.AsType[*exec.ExitError](err); got != "" || !ok || exit.ExitCode() != 2 || err.Error() != "fzf failed: exit status 2" {
		t.Errorf("got %q, %v", got, err)
	}
	if !strings.Contains(screen.String(), "no-such-option") {
		t.Errorf("the screen shows %q", screen.String())
	}
}

func TestPickWithoutFzf(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := fzf.Pick(t.Output(), "foo\n")
	if _, hasRun := errors.AsType[*exec.ExitError](err); hasRun || err == nil || !strings.HasPrefix(err.Error(), "could not run fzf: ") {
		t.Errorf("got %v", err)
	}
}
