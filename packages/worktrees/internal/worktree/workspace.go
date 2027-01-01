package worktree

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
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

// Create creates the worktree name of repository, with a new change on the revision
// base. An empty destination selects the default folder. jjx, whose messages go to progress, runs in the folder dir of the repository,
// where a base such as @ has its meaning, and prepares the checkout.
//
// jjx can fail after it added the workspace. Create then returns the worktree together
// with the error.
func Create(repository Repository, name, base, destination, dir string, progress io.Writer) (Worktree, error) {
	if err := CheckName(name); err != nil {
		return Worktree{}, err
	}

	if err := CheckNameIsFree(repository, name); err != nil {
		return Worktree{}, err
	}

	// A base may start with a hyphen.
	args := []string{"workspace", "add", "--name", name, "--revision=" + base}
	if destination != "" {
		args = append(args, "--", destination)
	}
	root, err := jjx(dir, progress, args...)
	if err == nil && root == "" {
		err = errors.New("jjx workspace add did not report the worktree's folder")
	}
	if err != nil {
		listed, _ := List(repository) // The first error says what went wrong.
		i := slices.IndexFunc(listed, func(w Worktree) bool { return w.Name == name })
		if i < 0 {
			return Worktree{}, err
		}

		return listed[i], err
	}

	return Worktree{
		Repository: repository.Name,
		Name:       name,
		Path:       strings.TrimSuffix(root, "\n"),
	}, nil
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

// Delete deletes the checkout of w with all that is in it, or with dryRun only checks
// that jjx would. Its revisions stay in the repository, and jjx takes a snapshot of it
// first. The messages of jjx go to progress.
func Delete(w Worktree, dryRun bool, progress io.Writer) error {
	args := []string{"workspace", "remove"}
	if dryRun {
		args = append(args, "--dry-run")
	}

	_, err := jjx(filepath.Dir(w.Path), progress, append(args, "--", w.Path)...)

	return err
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

// jjx runs jjx in the folder dir, with its messages going to progress, and returns what
// it prints.
func jjx(dir string, progress io.Writer, args ...string) (string, error) {
	cmd := exec.Command("jjx", args...)
	cmd.Dir = dir
	cmd.Stderr = progress

	output, err := cmd.Output()
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", fmt.Errorf("jjx %s failed; see its output above", strings.Join(args[:2], " "))
	}
	if err != nil {
		return "", fmt.Errorf("could not run jjx: %w", err)
	}

	return string(output), nil
}
