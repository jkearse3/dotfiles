package main

import (
	"errors"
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
