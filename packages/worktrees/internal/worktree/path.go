package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// SameFolder tells whether two paths lead to the same folder, which may be gone.
func SameFolder(a, b string) bool {
	return realpath.Resolve(a) == realpath.Resolve(b)
}

// Contains tells whether path is folder or below it. Both are real paths.
func Contains(folder, path string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
}

// ExpandHome returns path with the home directory for a ~ at its start.
func ExpandHome(path string) (string, error) {
	first, _, _ := strings.Cut(path, "/")
	switch {
	case first == "~":
		home, err := os.UserHomeDir()
		return home + strings.TrimPrefix(path, "~"), err
	case strings.HasPrefix(first, "~"):
		return "", fmt.Errorf("%q is not a home directory; only ~ is, your own", first)
	default:
		return path, nil
	}
}

// DisplayPath returns path as the registry and messages have it, with ~ for the home
// directory.
func DisplayPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}

	// jj prints real paths, and the home directory may be a link.
	for _, home := range []string{home, realpath.Resolve(home)} {
		if Contains(home, path) {
			return "~" + strings.TrimPrefix(path, strings.TrimSuffix(home, "/"))
		}
	}

	return path
}

// From returns the path that path is in the folder dir. Unlike filepath.Join it keeps
// "..", which after a link does not lead back.
func From(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}

	return dir + "/" + path
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
