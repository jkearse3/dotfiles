package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// copyOutcome is what happened, or with a dry run would happen, to one selected
// file, in the words printed for it.
type copyOutcome string

const (
	copied       copyOutcome = "copied"
	wouldCopy    copyOutcome = "would copy"
	unchanged    copyOutcome = "unchanged"
	keptExisting copyOutcome = "kept existing"
)

// copyIncludedFile copies path, relative to both roots, keeping symlinks as
// symlinks and never replacing an existing destination.
func copyIncludedFile(srcRoot, dstRoot, path string, dryRun bool) (copyOutcome, error) {
	src := filepath.Join(srcRoot, path)
	dst := filepath.Join(dstRoot, path)
	dir := filepath.Dir(dst)

	if _, err := os.Lstat(dst); err == nil {
		same, err := isSameContent(src, dst)
		if err != nil {
			return "", fmt.Errorf("could not copy %s to %s: %w", src, dst, err)
		}
		if same {
			return unchanged, nil
		}

		return keptExisting, nil
	}

	if err := requireCreatableDir(dstRoot, dir); err != nil {
		return "", err
	}

	if dryRun {
		return wouldCopy, nil
	}

	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", fmt.Errorf("could not create %s: %w", dir, err)
	}

	if err := copyAtomically(src, dst); err != nil {
		return "", fmt.Errorf("could not copy %s to %s: %w", src, dst, err)
	}

	return copied, nil
}

// requireCreatableDir refuses dir when its nearest existing path is not a
// directory, such as a regular file or a dangling symlink, or when it resolves
// outside root, such as through a symlinked parent, so a copy can never fail
// midway or escape the destination worktree.
func requireCreatableDir(root, dir string) error {
	existing := dir
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}

		existing = filepath.Dir(existing)
	}

	info, err := os.Stat(existing)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("cannot create %s: %s is not a directory", dir, existing)
	}

	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}

	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return err
	}

	relative, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil || !filepath.IsLocal(relative) {
		return fmt.Errorf("refusing to write outside the destination worktree: %s", dir)
	}

	return nil
}

// copyAtomically copies src to a staged sibling of dst and renames it into place,
// so a failed copy never leaves a partial file behind.
func copyAtomically(src, dst string) (err error) {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	file, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}

	staged := file.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(staged)
		}
	}()

	if err := file.Close(); err != nil {
		return err
	}

	stage := stageFile
	if info.Mode()&fs.ModeSymlink != 0 {
		stage = stageSymlink
	}

	if err := stage(src, staged); err != nil {
		return err
	}

	return os.Rename(staged, dst)
}

// stageSymlink replaces the file staged with a symlink to src's target.
func stageSymlink(src, staged string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}

	if err := os.Remove(staged); err != nil {
		return err
	}

	return os.Symlink(target, staged)
}

// stageFile fills the empty file staged with src's bytes, mode, and modification
// time. The mode comes last, so a secret is never readable by others while it is
// written.
func stageFile(src, staged string) error {
	from, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }()

	info, err := from.Stat()
	if err != nil {
		return err
	}

	to, err := os.OpenFile(staged, os.O_WRONLY, 0)
	if err != nil {
		return err
	}

	_, err = io.Copy(to, from)
	if err := errors.Join(err, to.Close()); err != nil {
		return err
	}

	if err := os.Chtimes(staged, time.Time{}, info.ModTime()); err != nil {
		return err
	}

	return os.Chmod(staged, info.Mode())
}

// isSameContent reports whether two existing paths are symlinks with the same
// target or regular files with the same bytes.
func isSameContent(a, b string) (bool, error) {
	aInfo, err := os.Lstat(a)
	if err != nil {
		return false, err
	}

	bInfo, err := os.Lstat(b)
	if err != nil {
		return false, err
	}

	if aInfo.Mode().Type() != bInfo.Mode().Type() {
		return false, nil
	}

	if aInfo.Mode()&fs.ModeSymlink != 0 {
		return isSameTarget(a, b)
	}

	if !aInfo.Mode().IsRegular() || aInfo.Size() != bInfo.Size() {
		return false, nil
	}

	return isSameBytes(a, b)
}

func isSameTarget(a, b string) (bool, error) {
	aTarget, err := os.Readlink(a)
	if err != nil {
		return false, err
	}

	bTarget, err := os.Readlink(b)

	return aTarget == bTarget, err
}

func isSameBytes(a, b string) (bool, error) {
	aFile, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer func() { _ = aFile.Close() }()

	bFile, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer func() { _ = bFile.Close() }()

	var aChunk, bChunk [64 << 10]byte
	for {
		aCount, aErr := io.ReadFull(aFile, aChunk[:])
		if aErr != nil && !isEnd(aErr) {
			return false, aErr
		}

		bCount, bErr := io.ReadFull(bFile, bChunk[:])
		if bErr != nil && !isEnd(bErr) {
			return false, bErr
		}

		if !bytes.Equal(aChunk[:aCount], bChunk[:bCount]) {
			return false, nil
		}

		if isEnd(aErr) {
			return true, nil
		}
	}
}

// isEnd reports whether io.ReadFull stopped because the file ended.
func isEnd(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
