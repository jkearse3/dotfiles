package git

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// WorktreeRoot returns the root of the worktree containing dir.
func WorktreeRoot(dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", dir)
	}

	root, err := Path(dir, "rev-parse", "--show-toplevel")
	if _, ok := errors.AsType[*ExitError](err); ok {
		return "", fmt.Errorf("%w: %s", errNoWorktree, dir)
	}

	return root, err
}

var errNoWorktree = errors.New("not inside a Git worktree")

// AddedWorktree returns the root of the worktree that `git worktree add` just
// created, from what Git gives its post-checkout hook: the directory dir to run in,
// the previous head, and the kind of checkout. It returns "" for an ordinary
// checkout. The first checkout of a clone looks the same as a new worktree, but is
// a primary checkout.
func AddedWorktree(dir, previousHead, checkoutKind string) (string, error) {
	isBranchCheckout := checkoutKind == "1"
	isFromNullCommit := previousHead != "" && strings.Trim(previousHead, "0") == ""
	if !isBranchCheckout || !isFromNullCommit {
		return "", nil
	}

	root, err := WorktreeRoot(dir)
	if errors.Is(err, errNoWorktree) {
		return "", nil // `git --git-dir=DIR --work-tree=. checkout` fills any directory.
	}

	return root, err
}

// IsPrimaryCheckout tells the repository's primary checkout from a linked
// worktree by whether its Git directory is the common one. Unlike the path
// `git worktree list` reports, this also holds for a checkout whose Git
// directory was moved with `--separate-git-dir`.
func IsPrimaryCheckout(checkout string) (bool, error) {
	gitDir, err := Path(checkout, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}

	commonDir, err := CommonDir(checkout)
	if err != nil {
		return false, err
	}

	gitInfo, err := os.Stat(gitDir)
	if err != nil {
		return false, err
	}

	commonInfo, err := os.Stat(commonDir)
	if err != nil {
		return false, err
	}

	return os.SameFile(gitInfo, commonInfo), nil
}

// CommonDir returns the absolute path of the Git directory that all worktrees of
// checkout's repository share.
func CommonDir(checkout string) (string, error) {
	return Path(checkout, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

// PrimaryWorktree returns the first worktree Git lists for checkout's
// repository, which is the primary checkout, and whether it is bare, so that
// the path is only a Git directory. The path may no longer exist.
func PrimaryWorktree(checkout string) (path string, isBare bool, err error) {
	paths, isBare, err := Worktrees(checkout)
	if err != nil {
		return "", false, fmt.Errorf("could not identify the primary Git worktree: %w", err)
	}

	return paths[0], isBare, nil
}

// Worktrees returns the path of every worktree Git lists for checkout's repository,
// the primary checkout first, and whether that one is bare. A path may no longer
// exist, or hold something else by now.
func Worktrees(checkout string) (paths []string, isBare bool, err error) {
	output, err := Run(checkout, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, false, err
	}

	for entry := range strings.SplitSeq(strings.TrimSuffix(string(output), "\x00\x00"), "\x00\x00") {
		fields := strings.Split(entry, "\x00")
		path, isWorktree := strings.CutPrefix(fields[0], "worktree ")
		if !isWorktree {
			return nil, false, fmt.Errorf("git worktree list printed %q", fields[0])
		}

		paths = append(paths, path)
		isBare = isBare || slices.Contains(fields, "bare")
	}

	return paths, isBare, nil
}
