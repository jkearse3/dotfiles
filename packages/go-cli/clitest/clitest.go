// Package clitest tests the command lines of a CLI, and the whole program where
// something else, such as Git, starts it.
package clitest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
)

// Result is what a command line printed and exited with.
type Result struct {
	Status         int
	Stdout, Stderr string
}

// Run runs root with args in this process, as its program would.
func Run(root *cobra.Command, args ...string) Result {
	var stdout, stderr strings.Builder
	status := cli.Run(root, args, &stdout, &stderr)

	return Result{status, stdout.String(), stderr.String()}
}

// Complete returns what root offers for the last of args, each candidate with a tab
// and its description if it has one, and what else the shell may offer.
func Complete(t *testing.T, root *cobra.Command, args ...string) ([]string, cobra.ShellCompDirective) {
	t.Helper()

	result := Run(root, append([]string{cobra.ShellCompRequestCmd}, args...)...)
	end := max(strings.LastIndexByte(result.Stdout, ':'), 0)
	directive, err := strconv.Atoi(strings.Trim(result.Stdout[end:], ":\n"))
	if err != nil {
		t.Fatalf("completing %q: got %+v", args, result)
	}

	// The shells skip empty lines too, such as the one of the hidden help command.
	candidates := strings.FieldsFunc(result.Stdout[:end], func(r rune) bool { return r == '\n' })

	return candidates, cobra.ShellCompDirective(directive)
}

// timeout is how long a program may run, far longer than any test needs.
const timeout = 30 * time.Second

// program is the name RunAs was called with.
var program string

// RunAs lets the test binary stand in for the program called name, so that `go
// test` needs no build of it. TestMain calls it first: started through a link that
// Install made, the test binary runs main and exits, and otherwise RunAs returns.
//
// A program that hangs ends itself, because it may outlive the test and whatever
// started it.
func RunAs(name string, main func()) {
	program = name
	if filepath.Base(os.Args[0]) != name {
		return
	}

	time.AfterFunc(timeout, func() { panic(name + " did not finish in " + timeout.String()) })
	main()
	os.Exit(0)
}

// Install puts the program that RunAs stands in for in a new directory and returns
// its path.
func Install(t *testing.T) string {
	t.Helper()

	if program == "" {
		t.Fatal("TestMain has to call clitest.RunAs, or the program would run these tests")
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), program)
	if err := os.Symlink(binary, path); err != nil {
		t.Fatal(err)
	}

	return path
}

// WriteFile writes the file at path, and creates the directories above it.
func WriteFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
