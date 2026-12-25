// Package fzf has the user pick from a list in the fzf on PATH.
package fzf

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// The statuses that fzf exits with when the user picks nothing: no line matches what
// was typed, or Esc or Ctrl-C.
const (
	noMatch     = 1
	interrupted = 130
)

// Pick runs fzf with the options on input, and returns what it prints. That is "" when
// the user picks nothing. fzf draws on screen, the terminal that it also reads keys
// from. When fzf ran and failed, the error wraps an *exec.ExitError.
func Pick(screen io.Writer, input string, options ...string) (string, error) {
	fzf := exec.Command("fzf", options...)
	fzf.Stdin = strings.NewReader(input)
	fzf.Stderr = screen

	output, err := fzf.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if exit.ExitCode() == noMatch || exit.ExitCode() == interrupted {
			return "", nil
		}

		return "", fmt.Errorf("fzf failed: %w", err)
	}
	if err != nil {
		return "", fmt.Errorf("could not run fzf: %w", err)
	}

	return string(output), nil
}
