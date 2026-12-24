package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// job is what a command does with the skill settings of a repository.
type job struct {
	// sync makes linked worktrees match the primary checkout, and prune removes what sync
	// copied for worktrees that are gone.
	sync, prune bool
	// only is the root of the one worktree to sync, or "" to sync all.
	only string
	// apply writes the changes, which otherwise are only returned.
	apply bool
}

// files are the absolute paths of what a job reads and writes.
type files struct {
	// config is Codex's config.toml.
	config string
	// state is the directory with a history for each repository and config.
	state string
}

// run does j for the repository of the directory dir, and returns a line for each
// change and for each it decided against. When it fails, it changed nothing, or only
// Codex's settings and not their history.
func (j job) run(dir string, f files) (messages []string, err error) {
	if j.apply {
		unlock, err := lock(f.state)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}

	worktrees, isBare, err := git.Worktrees(dir)
	if err != nil {
		return nil, err
	}
	if isBare || j.only != "" && !slices.Contains(worktrees[1:], j.only) {
		return nil, nil
	}

	current, err := readSettings(f.config)
	if err != nil {
		return nil, err
	}

	record, err := f.history(worktrees[0])
	if err != nil {
		return nil, err
	}

	copied, err := readHistory(record)
	if err != nil {
		return nil, err
	}
	before := copied.encode()

	p, err := j.plan(dir, worktrees, current.rules, copied)
	if err != nil || !j.apply {
		return p.messages, err
	}

	if len(p.removed) > 0 || len(p.added) > 0 {
		if err := replaceSettings(f.config, current, p); err != nil {
			return p.messages, err
		}
	}

	if after := copied.encode(); !bytes.Equal(before, after) {
		return p.messages, writeAtomically(record, after, 0o600)
	}

	return p.messages, nil
}

// plan returns what j changes in the repository of dir, and updates copied to match.
func (j job) plan(dir string, worktrees []string, rules map[string][]rule, copied history) (plan, error) {
	p := newPlan()
	if j.sync {
		targets, err := j.targets(dir, worktrees)
		if err != nil {
			return p, err
		}

		p.sync(worktrees, targets, rules, copied)
	}

	if j.prune {
		if err := p.prune(worktrees, rules, copied); err != nil {
			return p, err
		}
	}

	return p, nil
}

// targets returns those of worktrees, all of the repository of dir, that j syncs. At a
// path Git lists there may be nothing by now, or a checkout of another repository.
func (j job) targets(dir string, worktrees []string) ([]string, error) {
	commonDir, err := git.CommonDir(dir)
	if err != nil {
		return nil, err
	}

	if !isCheckout(worktrees[0], commonDir) {
		return nil, fmt.Errorf("primary checkout unavailable: %s", worktrees[0])
	}

	return slices.DeleteFunc(slices.Clone(worktrees[1:]), func(worktree string) bool {
		return j.only != "" && worktree != j.only || !isCheckout(worktree, commonDir)
	}), nil
}

// isCheckout reports whether root is the root of a worktree whose repository has the
// Git directory commonDir.
func isCheckout(root, commonDir string) bool {
	top, err := git.WorktreeRoot(root)
	if err != nil || top != root {
		return false
	}

	dir, err := git.CommonDir(root)
	if err != nil {
		return false
	}

	info, err := os.Stat(dir)
	if err != nil {
		return false
	}

	common, err := os.Stat(commonDir)

	return err == nil && os.SameFile(info, common)
}

// replaceSettings writes current with the changes of p to the file config, unless the
// file was changed since it was read.
func replaceSettings(config string, current settings, p plan) error {
	info, err := os.Lstat(config)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace non-regular config: %s", config)
	}

	text, err := current.edit(p)
	if err != nil {
		return fmt.Errorf("%s: %w", config, err)
	}

	latest, err := os.ReadFile(config)
	if err != nil {
		return err
	}
	if string(latest) != current.text {
		return fmt.Errorf("%s changed during sync, retry", config)
	}

	return writeAtomically(config, []byte(text), info.Mode().Perm())
}

// lock waits until no other run changes files, creating the directory state for it,
// and returns the function that lets the next one start.
func lock(state string) (unlock func(), err error) {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, err
	}

	file, err := os.OpenFile(filepath.Join(state, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(fmt.Errorf("cannot lock %s: %w", file.Name(), err), file.Close())
	}

	return func() {
		// Closing would not free the lock while a git that is being started has the file
		// open too.
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}

// writeAtomically replaces the file at path, or creates it, so that a reader finds
// either all of content or what was there before.
func writeAtomically(path string, content []byte, mode os.FileMode) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()

	_, err = file.Write(content)
	if err := errors.Join(err, file.Chmod(mode), file.Close()); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}
