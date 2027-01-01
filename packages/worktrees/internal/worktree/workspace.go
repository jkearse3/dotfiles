package worktree

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	jjcheckout "github.com/jkearse3/dotfiles/packages/go-jj-checkout"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
)

// Unreadable is a repository whose worktrees cannot be listed, and why.
type Unreadable struct {
	Repository Repository
	Err        error
}

// ListAll returns the worktrees of the repositories in the order of their labels, and
// the repositories where List fails.
func ListAll(repositories []Repository) ([]Worktree, []Unreadable) {
	var worktrees []Worktree
	var unreadable []Unreadable
	for _, repository := range repositories {
		listed, err := List(repository)
		if err != nil {
			unreadable = append(unreadable, Unreadable{repository, err})
		}

		worktrees = append(worktrees, listed...)
	}

	slices.SortFunc(worktrees, func(a, b Worktree) int { return cmp.Compare(a.Label(), b.Label()) })

	return worktrees, unreadable
}

// List returns the worktrees of repository. It leaves out a workspace whose folder is
// gone, or that jj has no folder for, and takes no snapshot of any.
func List(repository Repository) ([]Worktree, error) {
	if !isFolder(repository.Checkout) {
		return nil, errors.New("it does not exist")
	}
	if !isFolder(filepath.Join(repository.Checkout, ".jj")) {
		return nil, errors.New("it is not a jj repository")
	}

	workspaces, err := jj.Workspaces(repository.Checkout)
	if err != nil {
		return nil, err
	}

	var worktrees []Worktree
	for _, w := range workspaces {
		if contentsOf(w.Root) == addedWorkspace {
			worktrees = append(worktrees, Worktree{
				Repository: repository.Name,
				Name:       w.Name,
				Path:       w.Root,
			})
		}
	}

	return worktrees, nil
}

// contents is what the root of a workspace has.
type contents int

const (
	noWorkspace    contents = iota // The folder is gone, or something else is there.
	mainCheckout                   // The store of the repository.
	addedWorkspace                 // A file with the path to that store.
)

func contentsOf(root string) contents {
	if root == "" {
		return noWorkspace
	}

	info, err := os.Stat(filepath.Join(root, ".jj", "repo"))
	switch {
	case err != nil:
		return noWorkspace
	case info.IsDir():
		return mainCheckout
	default:
		return addedWorkspace
	}
}

// CheckNameIsFree fails when a workspace of repository has the name, even one whose
// folder is gone.
func CheckNameIsFree(repository Repository, name string) error {
	workspaces, err := jj.Workspaces(repository.Checkout)
	if err != nil {
		return err
	}

	i := slices.IndexFunc(workspaces, func(w jj.Workspace) bool { return w.Name == name })
	if i < 0 {
		return nil
	}

	switch root := workspaces[i].Root; contentsOf(root) {
	case mainCheckout:
		return fmt.Errorf("%s names this repository's main checkout; choose another name", name)
	case addedWorkspace:
		label := repository.Name + "/" + name
		return fmt.Errorf("%s already exists; open it with: %s", label, shell.Command("worktrees", "open", label))
	default:
		reason := "jj records no folder for it"
		if root != "" {
			reason = fmt.Sprintf("its folder, %s, no longer holds it", DisplayPath(root))
		}

		return fmt.Errorf("jj still records workspace %s, but %s; to create it again, first run: %s",
			name, reason, forgetCommand(repository.Checkout, name))
	}
}

// forgetCommand returns the shell command that removes the workspace name, whose folder
// is gone, from the repository of checkout. Git has a worktree for each workspace of a
// colocated repository, and would refuse another one in the same folder.
func forgetCommand(checkout, name string) string {
	command := shell.Command("jj", "-R", checkout, "workspace", "forget", name)
	if _, err := os.Stat(filepath.Join(checkout, ".git")); err == nil {
		command += " && " + shell.Command("git", "-C", checkout, "worktree", "prune")
	}

	return command
}

// CheckoutID returns what tells the folder of w from any other that takes its place.
func CheckoutID(w Worktree) (string, error) {
	info, err := os.Stat(w.Path)
	if err != nil {
		return "", err
	}

	stat := info.Sys().(*syscall.Stat_t)

	return fmt.Sprintf("%d/%d", stat.Dev, stat.Ino), nil
}

// Rename gives the workspace of w the name. Its folder stays the same.
func Rename(w Worktree, name string) error {
	_, err := jjIn(w, "workspace", "rename", name)
	return err
}

// CheckRemoval verifies the checkout itself against the registered repository.
// A stale workspace list can point at a different checkout in the same folder.
func CheckRemoval(w Worktree, repositories []Repository) error {
	c, err := jjcheckout.Inspect(w.Path)
	if err != nil {
		return err
	}
	if c.SharedBackend == "" || !SameFolder(c.Root, w.Path) {
		return fmt.Errorf("%s is not the root of an added jj workspace", w.Path)
	}
	repo, err := CurrentRepository(c.Root, repositories)
	if err != nil {
		return err
	}
	if repo.Name != w.Repository || SameFolder(repo.Checkout, c.Root) {
		return fmt.Errorf("%s is not an added workspace of %s", c.Root, w.Repository)
	}
	workspaces, err := jj.Workspaces(c.Root)
	if err != nil {
		return err
	}
	mismatch := fmt.Errorf("jj workspace %s does not uniquely identify %s", w.Name, c.Root)
	found := false
	for _, workspace := range workspaces {
		sameRoot := workspace.Root != "" && SameFolder(workspace.Root, c.Root)
		if workspace.Name == w.Name || sameRoot {
			if found || workspace.Name != w.Name || !sameRoot {
				return mismatch
			}
			found = true
		}
	}
	if !found {
		return mismatch
	}
	return nil
}

// Delete rechecks the target and runs jj outside the folder it will delete.
// jj snapshots the workspace and retains its revisions.
func Delete(w Worktree, repositories []Repository, progress io.Writer) error {
	if err := CheckRemoval(w, repositories); err != nil {
		return err
	}
	var diagnostics bytes.Buffer
	if err := jj.RunWithProgress("/", &diagnostics, "workspace", "remove", "-R", w.Path, "--", w.Name); err != nil {
		return err
	}

	// The directory is gone even if stderr fails. Report removal in the JSON result.
	_, _ = diagnostics.WriteTo(progress)
	return nil
}

// jjIn runs jj in the checkout of w and returns what it prints.
func jjIn(w Worktree, args ...string) (string, error) {
	output, err := jj.Run(w.Path, args...)
	if exit, ok := errors.AsType[*jj.ExitError](err); ok {
		return "", fmt.Errorf("%s: %s", w.Label(), exit.Message)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", w.Label(), err)
	}

	return output, nil
}
