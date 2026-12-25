// Package git runs the git on PATH and tells a repository's worktrees apart.
//
// Every command finds its repository from the directory it runs in, even in a Git
// hook, which Git gives the repository of its own command.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Run runs git in dir and returns its standard output. When git exits non-zero, which
// some commands do to answer, the error is an *ExitError. An option of git itself, before
// the subcommand, has to be one argument, such as --git-dir=DIR.
func Run(dir string, args ...string) ([]byte, error) {
	return RunWithInput(dir, nil, args...)
}

// RunWithInput is Run with input as git's standard input.
func RunWithInput(dir string, input []byte, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = Environ()
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return stdout.Bytes(), &ExitError{
			Subcommand: subcommandOf(args),
			Dir:        dir,
			Code:       exit.ExitCode(),
			Stderr:     strings.TrimSpace(stderr.String()),
		}
	}

	return stdout.Bytes(), err
}

// Path is Run for a command that prints one path, which may itself end in a
// newline.
func Path(dir string, args ...string) (string, error) {
	output, err := Run(dir, args...)
	return strings.TrimSuffix(string(output), "\n"), err
}

// subcommandOf returns the first of args that is no option of git itself.
func subcommandOf(args []string) string {
	i := slices.IndexFunc(args, func(arg string) bool { return !strings.HasPrefix(arg, "-") })
	if i < 0 {
		return args[0]
	}

	return args[i]
}

// ExitError is a git command that ran and exited non-zero.
type ExitError struct {
	Subcommand string
	Dir        string
	Code       int
	Stderr     string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("git %s failed in %s: %s", e.Subcommand, e.Dir, e.Stderr)
}

// Environ is os.Environ without the variables that choose a repository, for
// another program that runs Git.
func Environ() []string {
	return slices.DeleteFunc(os.Environ(), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains(repositoryVariables, name)
	})
}

// repositoryVariables is what `git rev-parse --local-env-vars` prints, without
// GIT_CONFIG_COUNT and GIT_CONFIG_PARAMETERS. Those hold settings of the user, such as
// an author, which Git also keeps for its commands in other repositories.
var repositoryVariables = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR",
	"GIT_CONFIG",
	"GIT_DIR",
	"GIT_GRAFT_FILE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_OBJECT_DIRECTORY",
	"GIT_PREFIX",
	"GIT_REPLACE_REF_BASE",
	"GIT_SHALLOW_FILE",
	"GIT_WORK_TREE",
}
