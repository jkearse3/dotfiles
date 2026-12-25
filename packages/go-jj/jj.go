// Package jj runs the jj on PATH and finds the workspaces of a repository.
package jj

import (
	"cmp"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// Run runs jj in dir and returns its standard output. When jj exits non-zero the error is
// an *ExitError. args start with the subcommand, before any option.
func Run(dir string, args ...string) (string, error) {
	cmd := exec.Command("jj", append([]string{"--color=never"}, args...)...)
	cmd.Dir = dir

	output, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", &ExitError{
			Command: commandOf(args),
			Message: cmp.Or(strings.TrimSpace(string(exit.Stderr)), exit.Error()),
		}
	}
	if err != nil {
		return "", fmt.Errorf("could not run jj: %w", err)
	}

	return string(output), nil
}

// commandOf returns the words of args before the first option, such as "git fetch".
func commandOf(args []string) string {
	i := slices.IndexFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "-") })
	if i < 0 {
		i = len(args)
	}

	return strings.Join(args[:i], " ")
}

// ExitError is a jj command that ran and exited non-zero.
type ExitError struct {
	// Command is the command without its options.
	Command string
	// Message is what jj printed to stderr, or how it ended when that is nothing.
	Message string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("jj %s failed: %s", e.Command, e.Message)
}
