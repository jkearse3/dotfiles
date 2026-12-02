package worktree

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// Home returns the home directory, $HOME when set.
func Home() string {
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return home
}

// ExpandUser returns PATH with a leading ~ or ~USER replaced by that home
// directory. A ~USER naming no user is left as it is.
func ExpandUser(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	name, rest, _ := strings.Cut(path[1:], "/")
	home := Home()
	if name != "" {
		account, err := user.Lookup(name)
		if err != nil {
			return path
		}
		home = account.HomeDir
	}
	if rest == "" && !strings.Contains(path, "/") {
		return home
	}
	return filepath.Join(home, rest)
}

// Within returns PATH joined onto BASE, or PATH itself when it is absolute,
// with ~ expanded first.
func Within(base, path string) string {
	expanded := ExpandUser(path)
	if filepath.IsAbs(expanded) {
		return filepath.Clean(expanded)
	}
	return filepath.Join(base, expanded)
}

// RealPath returns PATH made absolute with every symlink in it resolved. The
// part of PATH that does not exist is kept as written, so a missing folder
// still has a real path, and a symlink to a missing file resolves to that
// file. A symlink in a loop is kept as written.
func RealPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = filepath.Clean(path)
	}
	return joinResolved("/", absolute, map[string]string{})
}

// joinResolved returns REST joined onto BASE, an absolute path without
// symlinks, resolving each symlink REST passes through as RealPath does. An
// absolute REST starts again at /. SEEN maps each symlink already met to
// what it resolves to, "" while that is still being resolved, which marks a
// loop.
func joinResolved(base, rest string, seen map[string]string) string {
	path := base
	if filepath.IsAbs(rest) {
		path = "/"
	}
	for name := range strings.SplitSeq(rest, "/") {
		switch name {
		case "", ".":
			continue
		case "..":
			path = filepath.Dir(path)
			continue
		}

		next := filepath.Join(path, name)
		// Readlink fails for a missing path and for anything but a symlink.
		target, err := os.Readlink(next)
		resolved, isSeen := seen[next]
		switch {
		case err != nil, isSeen && resolved == "":
			path = next
		case isSeen:
			path = resolved
		default:
			seen[next] = ""
			path = joinResolved(path, target, seen)
			seen[next] = path
		}
	}
	return path
}

// IsSameFolder reports whether FIRST and SECOND name the same folder once
// symlinks resolve. Either may be missing.
func IsSameFolder(first, second string) bool {
	return RealPath(first) == RealPath(second)
}

// IsInside reports whether PATH is FOLDER or inside it, comparing the paths
// as written.
func IsInside(path, folder string) bool {
	path = filepath.Clean(path)
	folder = filepath.Clean(folder)
	if path == folder {
		return true
	}
	if folder == "/" {
		return strings.HasPrefix(path, "/")
	}
	return strings.HasPrefix(path, folder+"/")
}

// DisplayPath returns PATH with the home directory spelled ~, as the registry
// and messages show it.
func DisplayPath(path string) string {
	path = filepath.Clean(path)
	// Paths jj reports spell the home directory with its symlinks resolved.
	for _, home := range []string{filepath.Clean(Home()), RealPath(Home())} {
		if path == home {
			return "~"
		}
		if IsInside(path, home) {
			relative, err := filepath.Rel(home, path)
			if err == nil {
				return "~/" + relative
			}
		}
	}
	return path
}

// Cwd returns this process's working directory with symlinks resolved, as
// the operating system reports it rather than as $PWD spells it.
func Cwd() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		return resolved, nil
	}
	return cwd, nil
}
