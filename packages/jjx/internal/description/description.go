// Package description formats the description of a revision with commit-message.
package description

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

// Widths are how long the lines may be. commit-message has its own for those that are 0.
type Widths struct {
	Subject, Body int
}

// Change is what formatting does to the description of a commit. Both texts end with one
// newline.
type Change struct {
	Current, Formatted string

	dir, commit string
}

// Format formats the description of the only revision in target. The result has to pass
// commit-message validate. It changes nothing yet.
func Format(dir, target string, widths Widths) (Change, error) {
	commits, err := revset.Each(dir, target, "commit_id", "--ignore-working-copy")
	if err != nil {
		return Change{}, err
	}
	if len(commits) != 1 {
		return Change{}, fmt.Errorf("revset must match exactly one revision, got %d: %s", len(commits), target)
	}

	text, err := jj.Run(dir, "log", "--ignore-working-copy", "--no-graph", "-r", commits[0], "-T", "description")
	if err != nil {
		return Change{}, err
	}
	if strings.TrimSpace(text) == "" {
		return Change{}, fmt.Errorf("revision has no description: %s", target)
	}

	c := Change{
		Current: strings.TrimRight(text, "\r\n") + "\n",
		dir:     dir,
		commit:  commits[0],
	}
	body := widthOption("--body-width", widths.Body)
	if c.Formatted, err = commitMessage(c.Current, "format", body); err != nil {
		return Change{}, err
	}
	if _, err := commitMessage(c.Formatted, "validate", widthOption("--subject-width", widths.Subject), body); err != nil {
		return Change{}, err
	}

	return c, nil
}

// widthOption returns no arguments when width is 0.
func widthOption(name string, width int) []string {
	if width == 0 {
		return nil
	}

	return []string{name, strconv.Itoa(width)}
}

// commitMessage runs a subcommand of commit-message on text and returns its output.
func commitMessage(text, subcommand string, options ...[]string) (string, error) {
	cmd := exec.Command("commit-message", subcommand)
	for _, option := range options {
		cmd.Args = append(cmd.Args, option...)
	}
	cmd.Stdin = strings.NewReader(text)

	output, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		message := strings.TrimPrefix(strings.TrimSpace(string(exit.Stderr)), "commit-message: ")
		return "", fmt.Errorf("commit-message %s failed: %s", subcommand, message)
	}
	if err != nil {
		return "", fmt.Errorf("could not run commit-message: %w", err)
	}

	return string(output), nil
}

// Diff returns the change as a unified diff.
func (c Change) Diff() (string, error) {
	dir, err := os.MkdirTemp("", "jjx-description-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	for name, text := range map[string]string{"current": c.Current, "formatted": c.Formatted} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return "", err
		}
	}

	output, err := git.Run(dir, "diff", "--no-index", "--no-ext-diff", "--no-color", "--no-prefix", "current", "formatted")
	if exit, ok := errors.AsType[*git.ExitError](err); err != nil && (!ok || exit.Code != 1) {
		return "", err // With 1, git says that they differ.
	}

	_, diff, _ := strings.Cut(string(output), "\n--- ")

	return hunkContext.ReplaceAllString("--- "+diff, "$1"), nil
}

// hunkContext is a line that starts a hunk, after which Git repeats a line from above it.
var hunkContext = regexp.MustCompile(`(?m)^(@@ .* @@).*$`)

// Apply gives the commit the formatted description.
func (c Change) Apply() error {
	_, err := jj.RunWithInput(c.dir, c.Formatted, "describe", "-r", c.commit, "--stdin")
	return err
}
