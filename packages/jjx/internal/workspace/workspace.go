// Package workspace removes added jj workspaces.
package workspace

import (
	"fmt"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
)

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
