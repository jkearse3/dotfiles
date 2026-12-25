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
	Name string
	// Root is the path of its folder, which may be gone, or "" when jj has none.
	Root string
}

// Workspaces returns the workspaces of the repository that the folder dir is in. It takes
// no snapshot of any.
func Workspaces(dir string) ([]Workspace, error) {
	output, err := Run(dir, "workspace", "list", "--ignore-working-copy", "-T", `name ++ "\0" ++ if(root, root) ++ "\0"`)
	if err != nil {
		return nil, err
	}

	fields := strings.Split(output, "\x00")
	var workspaces []Workspace
	for i := 0; i+1 < len(fields); i += 2 {
		workspaces = append(workspaces, Workspace{fields[i], fields[i+1]})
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
