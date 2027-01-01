package jj

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// Workspace is a workspace of a repository.
type Workspace struct {
	// Name is as jj takes it in an argument, without the quotes that it prints some with.
	Name string
	// Root is the path of its folder, which may be gone, or "" when jj has none.
	Root string
}

// Workspaces returns the workspaces of the repository that the folder dir is in. It takes
// no snapshot of any.
func Workspaces(dir string) ([]Workspace, error) {
	output, err := Run(dir, "workspace", "list", "--ignore-working-copy",
		"-T", `"[" ++ json(name) ++ "," ++ if(root, json(root), '""') ++ "]\n"`)
	if err != nil {
		return nil, err
	}
	rows, err := Decode[[2]string](output)
	if err != nil {
		return nil, err
	}

	workspaces := make([]Workspace, len(rows))
	for i, row := range rows {
		workspaces[i] = Workspace{row[0], row[1]}
	}

	return workspaces, nil
}

// ErrNoRepository is the error of MainCheckout for a folder outside of any repository.
var ErrNoRepository = errors.New("not in a jj repository")

// MainCheckout returns the real path of the main checkout of the repository that the
// folder dir is in: the folder of the workspace that has the repository's store.
func MainCheckout(dir string) (string, error) {
	root, err := Run(dir, "workspace", "root", "--ignore-working-copy")
	if exit, ok := errors.AsType[*ExitError](err); ok {
		return "", fmt.Errorf("%s is %w: %s", dir, ErrNoRepository, strings.TrimPrefix(exit.Message, "Error: "))
	}
	if err != nil {
		return "", err
	}

	folder := filepath.Join(strings.TrimSuffix(root, "\n"), ".jj")
	store := filepath.Join(folder, "repo")
	info, err := os.Stat(store)
	if err != nil {
		return "", err
	}

	// The other workspaces have a file with the path to the store.
	if !info.IsDir() {
		content, err := os.ReadFile(store)
		if err != nil {
			return "", err
		}

		store = strings.TrimSuffix(string(content), "\n")
		if !filepath.IsAbs(store) {
			store = folder + "/" + store // filepath.Join would drop "..", which after a link does not lead back.
		}
	}

	return filepath.Dir(filepath.Dir(realpath.Resolve(store))), nil
}

// DefaultWorkspacePath returns the conventional path for a workspace named name, whether or not it exists.
func DefaultWorkspacePath(dir, name string) (string, error) {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", fmt.Errorf("workspace name %q %w", name, ErrNoFolderName)
	}

	folder, err := DefaultWorkspaceFolder(dir)
	if err != nil {
		return "", err
	}

	return filepath.Join(folder, name), nil
}

// ErrNoFolderName means a workspace name needs an explicit destination.
var ErrNoFolderName = errors.New("cannot name a folder under ~/.worktrees")

// DefaultWorkspaceFolder returns the folder of the default paths for the repository that the
// folder dir is in: ~/.worktrees, and in it the path of the main checkout from the home
// directory, or below _ its absolute path when it is not in there.
func DefaultWorkspaceFolder(dir string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	checkout, err := MainCheckout(dir)
	if err != nil {
		return "", err
	}

	repository, err := filepath.Rel(realpath.Resolve(home), checkout)
	if err != nil || !filepath.IsLocal(repository) {
		repository = filepath.Join("_", checkout)
	}

	return filepath.Join(home, ".worktrees", repository), nil
}
