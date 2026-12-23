package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// includeFile lists, in gitignore syntax, the files to copy. Only the primary
// worktree's is read.
const includeFile = ".worktreeinclude"

// populatedFile is what happened to one selected file, whose path is relative to
// the root of either worktree.
type populatedFile struct {
	path    string
	outcome copyOutcome
}

// populate copies the selected files into the linked worktree containing the
// directory destination and returns what happened to each. With dryRun it writes
// nothing.
//
// A primary checkout, a repository whose primary worktree is bare, and a
// repository without an include file are left alone. It stops at the first file
// that cannot be copied, and returns the ones before it with the error.
func populate(destination string, dryRun bool) ([]populatedFile, error) {
	dstRoot, err := git.WorktreeRoot(destination)
	if err != nil {
		return nil, err
	}

	srcRoot, err := sourceWorktree(dstRoot)
	if err != nil || srcRoot == "" {
		return nil, err
	}

	paths, err := includedIgnoredFiles(srcRoot)
	if err != nil {
		return nil, err
	}

	var files []populatedFile
	for _, path := range paths {
		outcome, err := copyIncludedFile(srcRoot, dstRoot, path, dryRun)
		if err != nil {
			return files, err
		}

		files = append(files, populatedFile{path, outcome})
	}

	return files, nil
}

// sourceWorktree returns the root of the primary worktree to copy into the
// worktree checkout from, or "" when there is nothing to copy: checkout is the
// primary one itself, the primary one is bare, or it has no include file.
func sourceWorktree(checkout string) (string, error) {
	isPrimary, err := git.IsPrimaryCheckout(checkout)
	if err != nil || isPrimary {
		return "", err
	}

	path, isBare, err := git.PrimaryWorktree(checkout)
	if err != nil || isBare {
		return "", err
	}

	primary, err := git.WorktreeRoot(path)
	if err != nil {
		return "", err
	}

	include := filepath.Join(primary, includeFile)
	info, err := os.Stat(include)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a file: %s", include)
	}

	return primary, nil
}

// includedIgnoredFiles lists the untracked paths under source that match its
// include file and that its standard ignore rules also ignore, in Git's order.
// Nested repositories, which Git lists as directories, and jj metadata under
// `.jj/`, which jj ignores itself, are skipped.
func includedIgnoredFiles(source string) ([]string, error) {
	matching, err := git.Run(source,
		"ls-files", "-z", "--others", "--ignored",
		"--exclude-from="+filepath.Join(source, includeFile))
	if err != nil || len(matching) == 0 {
		return nil, err
	}

	ignored, err := git.RunWithInput(source, matching, "check-ignore", "-z", "--stdin")
	if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == 1 {
		return nil, nil // None of them is ignored.
	}
	if err != nil {
		return nil, err
	}

	var selected []string
	for path := range bytes.SplitSeq(ignored, []byte{0}) {
		isDir := bytes.HasSuffix(path, []byte("/"))
		isJJMetadata := bytes.HasPrefix(path, []byte(".jj/"))
		if len(path) > 0 && !isDir && !isJJMetadata {
			selected = append(selected, string(path))
		}
	}

	return selected, nil
}
