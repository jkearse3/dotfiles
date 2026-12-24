package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// direnv runs direnv, away from the repository that a Git hook exports to the
// environments it evaluates. When it exits non-zero, the error is all that direnv
// printed, in the order it was printed.
func direnv(args ...string) error {
	cmd := exec.Command("direnv", args...)
	cmd.Env = git.Environ()
	cmd.Stdin = os.Stdin

	output, err := cmd.CombinedOutput()
	if _, ok := errors.AsType[*exec.ExitError](err); ok && len(output) > 0 {
		return errors.New(strings.TrimSuffix(string(output), "\n"))
	}

	return err
}

// requireNotDenied fails when the user denied direnv worktree's .envrc, which
// `direnv exec` skips without an error.
func requireNotDenied(worktree string) error {
	cmd := exec.Command("direnv", "status", "--json")
	cmd.Dir = worktree

	output, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Errorf("direnv status failed: %s", bytes.TrimSpace(exit.Stderr))
	}
	if err != nil {
		return err
	}

	var status struct {
		State struct {
			FoundRC struct {
				Allowed int
			}
		}
	}
	if err := json.Unmarshal(output, &status); err != nil {
		return fmt.Errorf("could not read the output of direnv status: %w", err)
	}

	const denied = 2 // direnv has 0 for an allowed .envrc and 1 for a blocked one.
	if status.State.FoundRC.Allowed == denied {
		return errors.New("it was denied with `direnv deny`")
	}

	return nil
}
