// Package jjcheckout checks how a Git checkout and a colocated jj workspace fit together.
package jjcheckout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// Checkout is a worktree of a Git repository. Its paths are real ones.
type Checkout struct {
	Root string
	// GitDir is the Git directory of this worktree alone, and CommonDir the one that all
	// worktrees share. They are the same in the primary checkout.
	GitDir, CommonDir string
	IsPrimary         bool
	HasJJ             bool
	// SharedBackend is the Git directory backing a shared jj workspace, or empty otherwise.
	SharedBackend string
}

// Inspect checks Git registration, colocation and LFS compatibility. For shared
// workspaces it also verifies the jj root and the backend repository.
func Inspect(dir string) (Checkout, error) {
	if info, err := os.Stat(dir); err != nil {
		return Checkout{}, err
	} else if !info.IsDir() {
		return Checkout{}, fmt.Errorf("not a directory: %s", dir)
	}

	if err := checkColocated(dir); err != nil {
		return Checkout{}, err
	}
	c, err := find(dir)
	if err != nil {
		return Checkout{}, err
	}
	if err := c.checkNoLFS(); err != nil {
		return Checkout{}, err
	}

	info, err := os.Lstat(filepath.Join(c.Root, ".jj"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return Checkout{}, fmt.Errorf("could not inspect pre-existing .jj: %w", err)
	}
	if !info.IsDir() {
		return Checkout{}, errors.New("pre-existing .jj is not a compatible directory")
	}

	c.HasJJ = true
	shared, err := isShared(c.Root)
	if err != nil {
		return Checkout{}, err
	}
	if shared {
		c.SharedBackend, err = c.checkShared()

		return c, err
	}

	return c, nil
}

// find returns the checkout that the folder dir is in. Git has to list it as a worktree
// exactly once, and lead from there to the same Git directory.
func find(dir string) (Checkout, error) {
	root, err := rootOf(dir)
	if err != nil {
		return Checkout{}, err
	}
	gitDir, err := gitDirOf(root)
	if err != nil {
		return Checkout{}, err
	}
	commonDir, err := existing(git.CommonDir(root))
	if err != nil {
		return Checkout{}, err
	}

	worktrees, _, err := git.Worktrees(root)
	if err != nil {
		return Checkout{}, err
	}

	var registered []string
	for _, worktree := range worktrees {
		if isSameFile(worktree, root) {
			registered = append(registered, worktree)
		}
	}
	if len(registered) != 1 {
		return Checkout{}, errors.New("the Git checkout is not uniquely registered as a worktree")
	}

	c := Checkout{
		Root:      root,
		GitDir:    gitDir,
		CommonDir: commonDir,
		IsPrimary: isSameFile(gitDir, commonDir),
	}
	if !c.IsPrimary {
		registeredGitDir, err := gitDirOf(registered[0])
		if err != nil {
			return Checkout{}, err
		}
		if !isSameFile(registeredGitDir, gitDir) {
			return Checkout{}, errors.New("registered worktree does not use the discovered private Git directory")
		}
	}

	return c, nil
}

// rootOf returns the root of the checkout that the folder dir is in.
func rootOf(dir string) (string, error) {
	return existing(git.Path(dir, "rev-parse", "--show-toplevel"))
}

// gitDirOf returns the Git directory of the checkout at root alone.
func gitDirOf(root string) (string, error) {
	return existing(git.Path(root, "rev-parse", "--absolute-git-dir"))
}

// CheckJJ fails unless jj has the root of c as that of a workspace, whose Git directory
// is that of c.
func (c Checkout) CheckJJ() error {
	backend, err := c.jjGitDir()
	if err != nil {
		return err
	}
	if !isSameFile(backend, c.GitDir) {
		return errors.New("jj repository does not use this checkout's Git directory")
	}

	return nil
}

// checkShared fails unless jj has the root of c as that of a workspace, whose Git
// directory is one of the repository of c. It returns that directory.
func (c Checkout) checkShared() (string, error) {
	backend, err := c.jjGitDir()
	if err != nil {
		return "", err
	}
	// Git is told where this is. Some that it finds by itself it refuses, such as a bare
	// repository when safe.bareRepository is explicit.
	commonDir, err := existing(git.Path(c.Root, "--git-dir="+backend, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	if err != nil {
		return "", err
	}
	if !isSameFile(commonDir, c.CommonDir) {
		return "", errors.New("shared jj workspace does not use this repository's Git directory")
	}

	return backend, nil
}

// jjGitDir returns the Git directory that jj uses at the root of c, which has to be that
// of the workspace.
func (c Checkout) jjGitDir() (string, error) {
	root, err := c.jjPath("root")
	if err != nil {
		return "", err
	}
	if !isSameFile(root, c.Root) {
		return "", errors.New("jj root does not match Git checkout")
	}

	return c.jjPath("git", "root")
}

func (c Checkout) jjPath(args ...string) (string, error) {
	return existing(jj.Path(c.Root, append(args, "--ignore-working-copy")...))
}

// existing returns the real path of what a command printed as path, unless it failed.
func existing(path string, err error) (string, error) {
	if err != nil {
		return "", err
	}

	return filepath.EvalSymlinks(path)
}

// isSameFile tells whether both paths lead to the same file. A missing one is no file.
func isSameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)

	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// isShared tells whether the workspace at root has the repository of another one, as jj
// workspace add leaves it: with a file that has the path to it.
func isShared(root string) (bool, error) {
	info, err := os.Lstat(filepath.Join(root, ".jj", "repo"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("could not inspect jj repository pointer: %w", err)
	}

	return info.Mode().IsRegular(), nil
}

// checkColocated fails when dir is in a jj workspace without .git, where Git would find an
// enclosing checkout or none. That is no failure when dir is in a checkout of its own
// below the workspace.
func checkColocated(dir string) error {
	workspace := workspaceRoot(dir)
	if workspace == "" {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(workspace, ".git")); err == nil {
		return nil
	}

	if root, err := rootOf(dir); err == nil && isBelow(root, workspace) {
		return nil
	}

	hint := "convert it with 'jj git colocation enable'"
	shared, err := isShared(workspace)
	if err != nil {
		return err
	}
	if shared {
		hint = "remove it with 'jj workspace remove <name>' (see 'jj workspace list') " +
			"and recreate it with 'worktrees add <name>'"
	}

	return fmt.Errorf("jj workspace at %s has no .git; only colocated jj workspaces are supported; %s", workspace, hint)
}

// workspaceRoot returns the nearest folder with a folder .jj, from dir up, or "".
func workspaceRoot(dir string) string {
	path, err := filepath.Abs(dir)
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return "" // Git reports what is wrong with dir.
	}

	for ; ; path = filepath.Dir(path) {
		if info, err := os.Stat(filepath.Join(path, ".jj")); err == nil && info.IsDir() {
			return path
		}
		if path == filepath.Dir(path) {
			return ""
		}
	}
}

// isBelow tells whether path is below folder. Both are real paths.
func isBelow(path, folder string) bool {
	relative, err := filepath.Rel(folder, path)
	return err == nil && relative != "." && filepath.IsLocal(relative)
}

// Recheck fails unless jj uses c, and Git still finds the same one.
func (c Checkout) Recheck() error {
	if err := c.CheckJJ(); err != nil {
		return err
	}
	found, err := find(c.Root)
	if err != nil {
		return err
	}
	if !isSameFile(found.GitDir, c.GitDir) {
		return errors.New("the Git directory of the checkout changed meanwhile")
	}

	return nil
}
