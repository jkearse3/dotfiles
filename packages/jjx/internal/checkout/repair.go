package checkout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// markerPath returns the path of the marker of a linked worktree, which holds the path of
// its Git directory, and lies in it. The marker shows that Ensure accepted the jj
// repository of the worktree, even after both moved.
func (c checkout) markerPath() string { return filepath.Join(c.gitDir, "jj-ensure-target") }

// isMarked tells whether c has its marker. It fails when that is for another path.
func (c checkout) isMarked() (bool, error) {
	recorded, err := readRegular(c.markerPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("could not inspect jjx ensure attachment identity: %w", err)
	case recorded != c.gitDir:
		return false, errors.New("the Git worktree has an incompatible jjx ensure attachment identity")
	default:
		return true, nil
	}
}

// mark gives c its marker, unless it has it.
func (c checkout) mark() error {
	isMarked, err := c.isMarked()
	if isMarked || err != nil {
		return err
	}
	if err := replace(c.markerPath(), c.gitDir); err != nil {
		return fmt.Errorf("could not record jjx ensure attachment identity: %w", err)
	}

	return nil
}

// targetPath returns the path of the file where jj has the path of its Git directory.
func (c checkout) targetPath() string {
	return filepath.Join(c.jjDir(), "repo", "store", "git_target")
}

// staleTarget returns the path of the Git directory that jj has for c, when c is a linked
// worktree and this can only be the one from before its repository moved. Otherwise it
// fails, as jj then uses another repository.
//
// The marker has the same path, which is gone. It ends like the current one, and is in a
// folder .git.
func (c checkout) staleTarget() (string, error) {
	content, err := readRegular(c.targetPath())
	if err != nil {
		return "", fmt.Errorf("cannot inspect incompatible jj Git target: %w", err)
	}

	stale := strings.TrimSuffix(content, "\n")
	if !filepath.IsAbs(stale) || strings.TrimSpace(stale) != stale {
		return "", errors.New("incompatible jj Git target is malformed")
	}
	// It is also gone when something else, such as a linked worktree, took the place of the
	// repository, so that a file is where its .git was.
	switch _, err := os.Stat(stale); {
	case err == nil:
		return "", errors.New("existing jj repository uses a different Git directory")
	case !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
		return "", fmt.Errorf("cannot inspect incompatible jj Git target: %w", err)
	case c.isPrimary:
		return "", errors.New("existing primary jj repository is incompatible")
	}

	recorded, err := readRegular(c.markerPath())
	if err != nil {
		return "", fmt.Errorf("cannot establish relocation identity; reinitialize the linked jj workspace manually: %w", err)
	}
	if recorded != stale {
		return "", errors.New("stale jj target does not match this workspace's recorded attachment identity")
	}

	end := filepath.Join("worktrees", filepath.Base(c.gitDir))
	oldCommonDir, isThisWorktree := strings.CutSuffix(stale, "/"+end)
	if !isThisWorktree {
		return "", errors.New("stale jj target does not identify this Git worktree")
	}
	if filepath.Base(oldCommonDir) != ".git" || c.gitDir != filepath.Join(c.commonDir, end) {
		return "", errors.New("stale jj target cannot be tied to the current repository")
	}

	return stale, nil
}

// repair has jj use the current Git directory of c, and then updates the marker. When
// that fails, it puts the old target back.
func (c checkout) repair() error {
	original, err := readRegular(c.targetPath())
	if err != nil {
		return err
	}
	if err := replace(c.targetPath(), c.gitDir); err != nil {
		return fmt.Errorf("could not repair jj Git target: %w", err)
	}

	err = c.recheck()
	if err == nil {
		err = replace(c.markerPath(), c.gitDir)
	}
	if err == nil {
		return nil
	}

	if rollbackErr := replace(c.targetPath(), original); rollbackErr != nil {
		return fmt.Errorf("repair validation failed: %w; rollback failed: %w", err, rollbackErr)
	}

	return fmt.Errorf("repair validation failed; restored stale target: %w", err)
}

// readRegular returns the content of the file at path, which must be no link.
func readRegular(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}

	content, err := os.ReadFile(path)

	return string(content), err
}

// replace gives the file at path the content, all at once and safe from a crash.
func replace(path, content string) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()

	_, err = f.WriteString(content)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}
