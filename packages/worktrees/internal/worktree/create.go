package worktree

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
)

// Create adds and prepares a colocated workspace. Resolve base and destination
// from dir, using the default folder for an empty destination. If creation leaves
// a checkout behind, return it even on failure so the caller can report it.
func Create(repository Repository, name, base, destination, dir string, progress io.Writer) (Worktree, error) {
	if err := CheckName(name); err != nil {
		return Worktree{}, err
	}
	if err := CheckNameIsFree(repository, name); err != nil {
		return Worktree{}, err
	}

	path, err := creationPath(dir, name, destination)
	if err != nil {
		return Worktree{}, err
	}

	addErr := jj.RunWithProgress(dir, progress, "workspace", "add", "--colocate", "--name", name, "--revision="+base, "--", path)
	// Read jj's actual root, including when jj failed partway through.
	listed, err := List(repository)
	for _, w := range listed {
		if w.Name != name || !SameFolder(w.Path, path) {
			continue
		}
		if addErr != nil {
			return w, addErr
		}

		return w, prepare(dir, w, progress)
	}
	if addErr != nil {
		return Worktree{}, addErr
	}
	// jj reported success. A failed inventory must not suggest retrying add.
	created := Worktree{
		Repository: repository.Name,
		Name:       name,
		Path:       realpath.Resolve(path),
	}
	if err != nil {
		return created, fmt.Errorf("created workspace %s at %s but could not verify it: %w", name, path, err)
	}

	return created, fmt.Errorf("jj workspace add succeeded but could not confirm workspace %s at %s", name, path)
}

// creationPath checks for occupied folders, including ones kept by renamed workspaces.
// Only the default layout needs us to create parent directories.
func creationPath(dir, name, destination string) (string, error) {
	var path string
	if destination == "" {
		var err error
		path, err = jj.DefaultWorkspacePath(dir, name)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return "", err
		}
	} else {
		path = From(dir, destination)
	}

	entries, err := os.ReadDir(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(entries) == 0 {
		return path, nil
	}
	if err != nil {
		return "", err
	}

	workspaces, err := jj.Workspaces(dir)
	if err != nil {
		return "", err
	}
	for _, w := range workspaces {
		if w.Root != "" && SameFolder(w.Root, path) {
			return "", fmt.Errorf("%s holds workspace %s; choose another name or path", path, w.Name)
		}
	}

	return "", fmt.Errorf("%s is not empty; choose another name or path", path)
}

// prepare verifies colocation before running all three steps in order. The
// local files copied by worktree-include may be needed by the new .envrc.
func prepare(dir string, w Worktree, progress io.Writer) error {
	root := w.Path
	top, err := git.WorktreeRoot(root)
	if err != nil || !SameFolder(top, root) {
		remove := shell.Command("jj", "workspace", "remove", w.Name)
		if err != nil {
			return fmt.Errorf("created workspace at %s but could not verify its Git worktree: %w; inspect it before removing it with: %s", root, err, remove)
		}

		return fmt.Errorf("created workspace at %s but it has no Git worktree of its own; remove it with: %s", root, remove)
	}

	var failed []string
	var causes []error
	for _, args := range [][]string{
		{"codex-worktree", "prepare", root},
		{"worktree-include", root},
		{"direnv-worktree", "prepare", root},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Stdout = progress
		cmd.Stderr = progress
		if err := cmd.Run(); err != nil {
			causes = append(causes, fmt.Errorf("%s failed: %w", args[0], err))
			failed = append(failed, shell.Command(args...))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("created workspace at %s, but preparation failed: %w\nafter fixing the cause, rerun: %s", root, errors.Join(causes...), strings.Join(failed, "; "))
	}

	return nil
}
