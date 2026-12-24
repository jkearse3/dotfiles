package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

var (
	errNoRepository = errors.New("not inside a Git worktree or jj workspace")
	errNoDefault    = errors.New("multiple jj workspaces exist without a default; choose a canonical workspace")
)

// mainCheckout returns the main checkout of the repository that the folder
// workspace belongs to. Git answers for a folder in one of its worktrees, which a
// colocated jj workspace is too, and jj for the root of any other workspace. It
// fails with errNoRepository when neither knows the folder, and with errNoDefault
// when jj has several workspaces to choose from.
func mainCheckout(workspace string) (string, error) {
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("workspace is not a directory: %s", workspace)
	}

	isInWorktree, err := git.Path(workspace, "rev-parse", "--is-inside-work-tree")
	if err == nil && isInWorktree == "true" {
		path, _, err := git.PrimaryWorktree(workspace)
		return path, err
	}

	return defaultWorkspace(workspace)
}

// defaultWorkspace returns the root of the jj workspace named default in the
// repository of workspace, or of its only workspace.
func defaultWorkspace(workspace string) (string, error) {
	current, err := jj(workspace, "workspace", "root")
	if err != nil {
		return "", errNoRepository
	}

	if root, err := jj(workspace, "workspace", "root", "--name", "default"); err == nil {
		return root, nil
	}

	names, err := jj(workspace, "workspace", "list", "-T", `name ++ "\n"`)
	if err != nil {
		return "", fmt.Errorf("could not list jj workspaces: %w", err)
	}

	isOnly := names != "" && !strings.Contains(names, "\n")
	if !isOnly {
		return "", errNoDefault
	}

	return current, nil
}

// jj runs jj in the repository of workspace and returns its standard output
// without the final newline. It never snapshots, because the working copy may
// belong to someone else's work in another workspace.
func jj(workspace string, args ...string) (string, error) {
	cmd := exec.Command("jj", append([]string{"--ignore-working-copy", "-R", workspace}, args...)...)

	output, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", fmt.Errorf("jj %s failed: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
	}

	return strings.TrimSuffix(string(output), "\n"), err
}
