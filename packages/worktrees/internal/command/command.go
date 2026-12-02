// Package command runs the external programs worktrees drives, such as jj,
// jjx, rex, herdr-app, hc, lsof, and fzf, and reports what they printed.
package command

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
)

// Spec says how to run one program.
type Spec struct {
	// Name is the program, looked up on PATH unless it holds a slash.
	Name string
	Args []string
	// Dir is the working directory; empty means this process's.
	Dir string
	// Stdin is written to the program's standard input; nil leaves it
	// connected to this process's.
	Stdin io.Reader
	// PassStderr sends the program's stderr to this process's stderr instead
	// of capturing it, so its progress and messages reach the user.
	PassStderr bool
}

// Result is what a program that ran printed, and how it exited.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Run runs SPEC to completion and returns what it printed and its exit
// status. A program that exits non-zero is a Result, not an error; the error
// is only for a program that could not be started, such as one missing from
// PATH or a Dir that does not exist.
func Run(spec Spec) (Result, error) {
	cmd := exec.Command(spec.Name, spec.Args...)
	cmd.Dir = spec.Dir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	if spec.PassStderr {
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stderr = &stderr
	}
	if spec.Stdin != nil {
		cmd.Stdin = spec.Stdin
	} else {
		cmd.Stdin = os.Stdin
	}

	err := cmd.Run()
	result := Result{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
		result.ExitCode = exitError.ExitCode()
		return result, nil
	}
	if err != nil {
		return result, err
	}
	return result, nil
}
