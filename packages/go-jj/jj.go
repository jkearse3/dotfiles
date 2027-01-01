// Package jj runs the jj on PATH and finds the workspaces of a repository.
package jj

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// Run runs jj in dir and returns its standard output. When jj exits non-zero the error is
// an *ExitError. args start with the subcommand, before any option.
func Run(dir string, args ...string) (string, error) {
	return RunWithInput(dir, "", args...)
}

// RunWithInput is Run with input as jj's standard input.
func RunWithInput(dir, input string, args ...string) (string, error) {
	cmd := exec.Command("jj", append([]string{"--color=never"}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)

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

// RunWithProgress runs a jj command whose output is all diagnostic. On success
// it copies both streams to progress. On failure the error carries the diagnostics.
func RunWithProgress(dir string, progress io.Writer, args ...string) error {
	cmd := exec.Command("jj", append([]string{"--color=never"}, args...)...)
	cmd.Dir = dir

	output, err := cmd.CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return &ExitError{
			Command: commandOf(args),
			Message: cmp.Or(strings.TrimSpace(string(output)), exit.Error()),
		}
	}
	if err != nil {
		return fmt.Errorf("could not run jj: %w", err)
	}

	_, err = progress.Write(output)
	return err
}

// Path is Run for a command that prints one path, which may itself end in a newline.
func Path(dir string, args ...string) (string, error) {
	output, err := Run(dir, args...)
	return strings.TrimSuffix(output, "\n"), err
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

// Decode returns the values in output, which a template printed as JSON, each on a line of
// its own. In JSON jj leaves names as they are, where it otherwise quotes some.
func Decode[T any](output string) ([]T, error) {
	var values []T
	for line := range strings.Lines(output) {
		var value T
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			return nil, fmt.Errorf("jj printed %q: %w", line, err)
		}

		values = append(values, value)
	}

	return values, nil
}
