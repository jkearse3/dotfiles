// Package workspace adds prepared jj workspaces to a repository, and removes them.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
)

// preparations are the commands that prepare a new workspace, in their order. Each also
// gets its root.
var preparations = [][]string{
	{"codex-worktree", "prepare"},
	{"worktree-include"},
	{"direnv-worktree", "prepare"},
}

// Add runs jj workspace add with args in the folder dir, and then prepares the new
// workspace, whose root it returns. The programs run with the streams, and warn gets why
// one of those that prepare it cannot run.
//
// With a name but no destination in args, the workspace goes where DefaultPath says. It
// has to get a Git worktree. Add never removes a workspace that jj added.
func Add(dir string, args []string, streams terminal.Streams, warn func(error)) (string, error) {
	given, err := parse(args)
	if err != nil {
		return "", err
	}

	if given.hasName && !given.hasDestination {
		destination, err := newDestination(dir, given.name)
		if err != nil {
			return "", err
		}

		args = append(slices.Clone(args), destination)
	}

	before, err := jj.Workspaces(dir)
	if err != nil {
		return "", err
	}
	if err := streams.Run(dir, append([]string{"jj", "workspace", "add", "--colocate"}, args...)...); err != nil {
		return "", err
	}
	after, err := jj.Workspaces(dir)
	if err != nil {
		return "", err
	}

	added := slices.DeleteFunc(after, func(w jj.Workspace) bool {
		return slices.ContainsFunc(before, func(old jj.Workspace) bool { return old.Name == w.Name })
	})
	if len(added) != 1 {
		return "", errors.New("jj workspace add succeeded, but the new workspace could not be identified; prepare it manually")
	}

	name := added[0].Name
	root, err := jj.Path(dir, "workspace", "root", "--ignore-working-copy", "--name", name)
	if err != nil {
		return "", err
	}
	if !isWorktree(root) {
		return "", fmt.Errorf("created workspace %s at %s, but it has no Git worktree of its own; "+
			"jjx supports only colocated workspaces; remove it with: %s",
			name, root, shell.Command("jj", "workspace", "remove", name))
	}

	return root, prepare(dir, root, streams, warn)
}

// isWorktree tells whether root is that of a Git worktree.
func isWorktree(root string) bool {
	top, err := git.WorktreeRoot(root)
	return err == nil && realpath.Resolve(top) == realpath.Resolve(root)
}

// prepare runs all preparations of the workspace at root, even when one fails.
func prepare(dir, root string, streams terminal.Streams, warn func(error)) error {
	var failed []string
	for _, preparation := range preparations {
		command := append(slices.Clone(preparation), root)
		err := streams.Run(dir, command...)
		if err == nil {
			continue
		}

		failed = append(failed, shell.Command(command...))
		if _, hasRun := errors.AsType[*terminal.ExitError](err); !hasRun {
			warn(err) // It said nothing itself.
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("created workspace at %s, but preparation failed; after fixing the cause, rerun: %s",
			root, strings.Join(failed, "; "))
	}

	return nil
}

// newDestination returns the default path of the new workspace name, and creates the
// folders above it.
func newDestination(dir, name string) (string, error) {
	path, err := DefaultPath(dir, name)
	if errors.Is(err, errNoFolderName) {
		return "", fmt.Errorf("%w; give a destination", err)
	}
	if err != nil {
		return "", err
	}

	if err := checkIsFree(dir, path); err != nil {
		return "", err
	}

	return path, os.MkdirAll(filepath.Dir(path), 0o777)
}

// checkIsFree fails when path is a folder with something in it. Usually that is a
// workspace that was renamed, which keeps its folder.
func checkIsFree(dir, path string) error {
	entries, err := os.ReadDir(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil // jj reports a file.
	}
	if len(entries) == 0 || err != nil {
		return err
	}

	name, err := nameOf(dir, path)
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("%s is not empty and holds no workspace of this repository; choose another name or remove the folder", path)
	}

	return fmt.Errorf("%s holds workspace %s; choose another name", path, name)
}

// nameOf returns the name of the workspace at root in the repository that the folder dir
// is in, or "" when there is none.
func nameOf(dir, root string) (string, error) {
	workspaces, err := jj.Workspaces(dir)
	if err != nil {
		return "", err
	}

	for _, w := range workspaces {
		if w.Root != "" && realpath.Resolve(w.Root) == realpath.Resolve(root) {
			return w.Name, nil
		}
	}

	return "", nil
}

// DefaultPath returns where Add puts the workspace name, whether or not it exists.
func DefaultPath(dir, name string) (string, error) {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", fmt.Errorf("workspace name %q %w", name, errNoFolderName)
	}

	folder, err := DefaultFolder(dir)
	if err != nil {
		return "", err
	}

	return filepath.Join(folder, name), nil
}

var errNoFolderName = errors.New("cannot name a folder under ~/.worktrees")

// DefaultFolder returns the folder of the default paths for the repository that the
// folder dir is in: ~/.worktrees, and in it the path of the main checkout from the home
// directory, or below _ its absolute path when it is not in there.
func DefaultFolder(dir string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	checkout, err := jj.MainCheckout(dir)
	if err != nil {
		return "", err
	}

	repository, err := filepath.Rel(realpath.Resolve(home), checkout)
	if err != nil || !filepath.IsLocal(repository) {
		repository = filepath.Join("_", checkout)
	}

	return filepath.Join(home, ".worktrees", repository), nil
}

// Remove removes the workspace at root with all that is in it, after jj took a snapshot
// of it, and returns its name. With dryRun it only returns that. jj runs with the streams.
func Remove(root string, dryRun bool, streams terminal.Streams) (string, error) {
	name, err := nameOf(root, root)
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", fmt.Errorf("jj lists no workspace rooted at %s", root)
	}
	if dryRun {
		return name, nil
	}

	// jj deletes the folder that it finds the repository through, so it runs elsewhere.
	return name, streams.Run("/", "jj", "workspace", "remove", "-R", root, "--", name)
}
