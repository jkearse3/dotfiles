package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

var storeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func checkName(name string) error {
	if !storeName.MatchString(name) {
		return fmt.Errorf("NAME must be lowercase letters, digits, and single hyphens, got %q", name)
	}

	return nil
}

// prepareStore creates the store name in the main checkout of workspace's
// repository, unless it exists, and returns its path. It fails when the
// repository tracks anything in the store or would not ignore what it holds.
func prepareStore(workspace, name string) (string, error) {
	root, err := mainCheckout(workspace)
	if err != nil {
		return "", err
	}

	relative := ".agent/" + name
	if err := requireUntracked(root, relative); err != nil {
		return "", err
	}

	store := filepath.Join(root, relative)
	if err := ignoreEverything(store); err != nil {
		return "", err
	}

	return store, requireIgnored(root, relative)
}

// requireUntracked fails when the repository at root tracks anything under the
// relative path.
func requireUntracked(root, relative string) error {
	tracked, err := trackedFiles(root, relative)
	if err != nil {
		return err
	}

	if tracked != "" {
		return fmt.Errorf("%s must be entirely untracked", relative)
	}

	return nil
}

func trackedFiles(root, relative string) (string, error) {
	if isGitRepository(root) {
		files, err := git.Run(root, "ls-files", "--", relative)
		if err != nil {
			return "", fmt.Errorf("could not inspect Git tracking for %s: %w", relative, err)
		}

		return string(files), nil
	}

	// jj would resolve a plain path from the current directory, not from root.
	// What it never snapshotted, which this leaves alone, is not tracked.
	files, err := jj(root, "file", "list", fmt.Sprintf("root:%q", relative))
	if errors.Is(err, exec.ErrNotFound) {
		return "", nil // Neither Git nor jj knows root, so nothing tracks it.
	}
	if err != nil {
		return "", fmt.Errorf("could not inspect jj tracking for %s: %w", relative, err)
	}

	return files, nil
}

// isGitRepository reports whether Git finds a repository at root, even a bare
// one.
func isGitRepository(root string) bool {
	_, err := git.Run(root, "rev-parse", "--is-inside-work-tree")
	return err == nil
}

// ignoreEverything creates the folder store with an ignore file that covers all
// it holds, so that stored files stay local. It accepts an ignore file that is
// already there when its only pattern is `*`.
func ignoreEverything(store string) error {
	ignoreFile := filepath.Join(store, ".gitignore")

	patterns, err := readOrCreate(ignoreFile, "*\n")
	if err != nil {
		return fmt.Errorf("could not prepare the store: %w", err)
	}

	if !hasOnlyTheWildcard(patterns) {
		return fmt.Errorf("%s must ignore everything with '*'", ignoreFile)
	}

	return nil
}

// readOrCreate returns the content of the file at path. One that does not exist
// is created with content, and so are its missing folders.
func readOrCreate(path, content string) (string, error) {
	existing, err := os.ReadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return string(existing), err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return "", err
	}

	return content, os.WriteFile(path, []byte(content), 0o666)
}

func hasOnlyTheWildcard(ignoreFile string) bool {
	hasWildcard := false
	for line := range strings.SplitSeq(ignoreFile, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if line != "*" {
			return false
		}

		hasWildcard = true
	}

	return hasWildcard
}

// requireIgnored fails when Git does not ignore the store at the relative path.
// jj reads the same ignore file.
func requireIgnored(root, relative string) error {
	if !isGitRepository(root) {
		return nil
	}

	_, err := git.Run(root, "check-ignore", "-q", relative+"/.gitignore")
	if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == 1 {
		return fmt.Errorf("%s is not ignored", relative)
	}

	return err
}

var slugSeparators = regexp.MustCompile(`[^A-Za-z0-9]+`)

// normalizeSlug returns slug lowercased, with every run of characters other than
// ASCII letters and digits as one hyphen, and none at either end.
func normalizeSlug(slug string) string {
	return strings.Trim(strings.ToLower(slugSeparators.ReplaceAllString(slug, "-")), "-")
}

// reserveEntry creates an empty file in store, or a folder when isDir, and returns
// its path. It is named after now and slug. When the name is taken it tries the
// next suffix, and two callers never get the same entry.
func reserveEntry(store, slug string, now time.Time, isDir bool) (string, error) {
	create, extension := createFile, ".md"
	if isDir {
		create, extension = createDir, ""
	}

	base := filepath.Join(store, now.Format("2006-01-02-150405")+"-"+slug)
	path := base + extension
	for suffix := 2; ; suffix++ {
		err := create(path)
		if err == nil {
			return path, nil
		}

		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("could not reserve an entry: %w", err)
		}

		path = fmt.Sprintf("%s-%d%s", base, suffix, extension)
	}
}

func createFile(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}

	return file.Close()
}

func createDir(path string) error {
	return os.Mkdir(path, 0o777)
}
