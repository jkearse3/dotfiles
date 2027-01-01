// Package checkout gives a Git checkout a jj workspace, and checks the one it has.
//
// A linked worktree gets a jj repository of its own, whose Git directory is the private
// one of the worktree. jj does not support that, so the package trusts no path without
// checking it. ensure.md describes what it does, and when it refuses.
package checkout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// checkout is a worktree of a Git repository. Its paths are real ones.
type checkout struct {
	root string
	// gitDir is the Git directory of this worktree alone, and commonDir the one that all
	// worktrees share. They are the same in the primary checkout.
	gitDir, commonDir string
	isPrimary         bool
}

// find returns the checkout that the folder dir is in. Git has to list it as a worktree
// exactly once, and lead from there to the same Git directory.
func find(dir string) (checkout, error) {
	root, err := rootOf(dir)
	if err != nil {
		return checkout{}, err
	}
	gitDir, err := gitDirOf(root)
	if err != nil {
		return checkout{}, err
	}
	commonDir, err := existing(git.CommonDir(root))
	if err != nil {
		return checkout{}, err
	}

	worktrees, _, err := git.Worktrees(root)
	if err != nil {
		return checkout{}, err
	}

	var registered []string
	for _, worktree := range worktrees {
		if isSameFile(worktree, root) {
			registered = append(registered, worktree)
		}
	}
	if len(registered) != 1 {
		return checkout{}, errors.New("the Git checkout is not uniquely registered as a worktree")
	}

	c := checkout{
		root:      root,
		gitDir:    gitDir,
		commonDir: commonDir,
		isPrimary: isSameFile(gitDir, commonDir),
	}
	if !c.isPrimary {
		registeredGitDir, err := gitDirOf(registered[0])
		if err != nil {
			return checkout{}, err
		}
		if !isSameFile(registeredGitDir, gitDir) {
			return checkout{}, errors.New("registered worktree does not use the discovered private Git directory")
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

// checkJJ fails unless jj has the root of c as that of a workspace, whose Git directory
// is that of c.
func (c checkout) checkJJ() error {
	backend, err := c.jjGitDir()
	if err != nil {
		return err
	}
	if !isSameFile(backend, c.gitDir) {
		return errors.New("jj repository does not use this checkout's Git directory")
	}

	return nil
}

// checkShared fails unless jj has the root of c as that of a workspace, whose Git
// directory is one of the repository of c. It returns that directory.
func (c checkout) checkShared() (string, error) {
	backend, err := c.jjGitDir()
	if err != nil {
		return "", err
	}
	// Git is told where this is. Some that it finds by itself it refuses, such as a bare
	// repository when safe.bareRepository is explicit.
	commonDir, err := existing(git.Path(c.root, "--git-dir="+backend, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	if err != nil {
		return "", err
	}
	if !isSameFile(commonDir, c.commonDir) {
		return "", errors.New("shared jj workspace does not use this repository's Git directory")
	}

	return backend, nil
}

// jjGitDir returns the Git directory that jj uses at the root of c, which has to be that
// of the workspace.
func (c checkout) jjGitDir() (string, error) {
	root, err := c.jjPath("root")
	if err != nil {
		return "", err
	}
	if !isSameFile(root, c.root) {
		return "", errors.New("jj root does not match Git checkout")
	}

	return c.jjPath("git", "root")
}

func (c checkout) jjPath(args ...string) (string, error) {
	return existing(jj.Path(c.root, append(args, "--ignore-working-copy")...))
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

	return fmt.Errorf("jj workspace at %s has no .git; jjx supports only colocated jj workspaces; %s", workspace, hint)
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
