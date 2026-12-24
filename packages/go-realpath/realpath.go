// Package realpath finds the paths of files without symbolic links, which are those
// that Git, jj, and lsof print.
package realpath

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Resolve returns path with its links resolved. What is gone keeps its name, and so
// does a link to it.
func Resolve(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}

	// filepath.Dir would drop "..", which after a link does not lead back.
	dir, name := filepath.Split(strings.TrimRight(path, "/"))
	if dir == "" {
		return path
	}

	return filepath.Join(Resolve(dir), name)
}

// Getwd returns the real path of the current directory. It fails when the directory
// is gone.
func Getwd() (string, error) {
	// os.Getwd returns the shell's path, which may have links and other capitals.
	path, err := syscall.Getwd()
	if err != nil {
		return "", err
	}

	// On macOS that is also the path of a directory that is gone, and another one may
	// be there now.
	here, err := os.Stat(".")
	if err != nil {
		return "", err
	}

	there, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	if !os.SameFile(here, there) {
		return "", fmt.Errorf("the current directory is no longer at %s", path)
	}

	return path, nil
}
