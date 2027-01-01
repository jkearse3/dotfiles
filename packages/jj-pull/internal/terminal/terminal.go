// Package terminal runs programs that the user watches and answers.
package terminal

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// Streams are the standard streams that a program runs with.
type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

// Run runs the program args[0] with the other args in the folder dir. When it exits
// non-zero the error is an *ExitError.
func (s Streams) Run(dir string, args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdin = s.In
	cmd.Stdout = s.Out
	cmd.Stderr = s.Err

	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return &ExitError{commandOf(args), exit}
	}
	if err != nil {
		return fmt.Errorf("could not run %s: %w", args[0], err)
	}

	return nil
}

// commandOf returns the words of args before the first option, such as "jj git push".
func commandOf(args []string) string {
	i := slices.IndexFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "-") })
	if i < 0 {
		i = len(args)
	}

	return strings.Join(args[:i], " ")
}

// ExitError is a program that ran and exited non-zero, or was killed.
type ExitError struct {
	// Command is the command without its options.
	Command string
	exit    *exec.ExitError
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%s failed: %v", e.Command, e.exit)
}

// Status returns the status it exited with, or -1 when it was killed.
func (e *ExitError) Status() int { return e.exit.ExitCode() }
