// Package worktree holds worktrees: a registered repository's reusable jj
// workspaces, and their state as jj reports it.
//
// A worktree is any jj workspace of a repository other than its main
// checkout, wherever its folder is. Its label is REPO/NAME: REPO is the name
// its repository is registered under (see package registry), and NAME is the
// jj workspace name. Both follow the NAME rule: one path component that does
// not start with -.
//
// Folders keep jjx's path-based layout: new creates a worktree with jjx
// workspace add --name NAME, which puts it at ~/.worktrees/<path>/NAME, where
// jjx derives <path> from the main checkout's path and jjx workspace path
// reports it, so this package never repeats that rule. Before labels used
// registry names, that <path> was REPO; repo migrate still reads it to find
// sessions and spaces under those path-based labels. The folder is named
// once, at creation: rename changes only the jj workspace name, so a renamed
// worktree's folder keeps its old name. Nothing is stored about a worktree
// beyond the checkout itself: its state is read from jj each time.
package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"worktrees/internal/command"
	"worktrees/internal/messages"
)

// Trunk is the revision a new worktree starts from, and a reset worktree
// moves onto, unless the caller names another.
const Trunk = "trunk()"

// Worktree is a worktree's label, REPO/NAME, and its checkout's root
// directory.
type Worktree struct {
	Label string
	Path  string
}

// Name returns NAME, the jj workspace name.
func (w Worktree) Name() string {
	return w.Label[strings.LastIndex(w.Label, "/")+1:]
}

// RepositoryName returns REPO, the name the worktree's repository is
// registered under.
func (w Worktree) RepositoryName() string {
	return w.Label[:max(strings.LastIndex(w.Label, "/"), 0)]
}

// Root returns the directory new worktrees are created under, ~/.worktrees.
func Root() string {
	return filepath.Join(Home(), ".worktrees")
}

// Repository is a registered jj repository: its name, REPO in its worktrees'
// labels, and its main checkout's path as the registry gives it with ~
// expanded. The folder may no longer exist.
type Repository struct {
	Name     string
	Checkout string
}

// RegisteredRepositoryAt returns the repository in REGISTERED whose main
// checkout is the folder CHECKOUT, and whether there is one.
func RegisteredRepositoryAt(checkout string, registered []Repository) (Repository, bool) {
	for _, repository := range registered {
		if IsSameFolder(repository.Checkout, checkout) {
			return repository, true
		}
	}
	return Repository{}, false
}

// FollowsNameRule reports whether NAME can name a worktree or a registered
// repository: one path component that does not start with -.
func FollowsNameRule(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "-") && !strings.Contains(name, "/")
}

// NameRuleError is the message for a repository NAME breaking the NAME rule.
func NameRuleError(name string) string {
	return fmt.Sprintf("repository name %q must be one path component that does not start with -", name)
}

// RepositoryNotFoundError is jj or jjx finding no jj repository a directory
// is in, so a bare worktree NAME has no REPO.
type RepositoryNotFoundError struct {
	message string
}

func (e *RepositoryNotFoundError) Error() string { return e.message }

// MainCheckout returns the resolved root of the main checkout of the jj
// repository CWD is in. A workspace jj workspace add created holds a
// .jj/repo file giving the path, relative to its .jj folder, of the main
// checkout's .jj/repo directory; the main checkout holds that directory
// itself. It returns a *RepositoryNotFoundError, with jj's message, when CWD
// is outside a jj repository.
func MainCheckout(cwd string) (string, error) {
	result, err := run(command.Spec{
		Name: "jj",
		Args: []string{"--ignore-working-copy", "workspace", "root"},
		Dir:  cwd,
	})
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		message := strings.TrimPrefix(strings.TrimSpace(result.Stderr), "Error: ")
		return "", &RepositoryNotFoundError{message: fmt.Sprintf("%s is not in a jj repository: %s", cwd, message)}
	}

	root := strings.TrimSuffix(result.Stdout, "\n")
	store := filepath.Join(root, ".jj", "repo")
	if info, err := os.Stat(store); err == nil && info.Mode().IsRegular() {
		content, err := os.ReadFile(store)
		if err != nil {
			return "", fmt.Errorf("could not read %s: %w", store, err)
		}
		store = Within(filepath.Join(root, ".jj"), strings.TrimSuffix(string(content), "\n"))
	}
	return filepath.Dir(filepath.Dir(RealPath(store))), nil
}

// PathBasedRepositoryLabel returns the path-based REPO of the jj repository
// CWD is in, which labelled worktrees before registry names. It is the folder
// jjx workspace path reports, relative to ~/.worktrees, such as projects/x
// for ~/projects/x; jjx puts the repository's worktrees there. It returns a
// *RepositoryNotFoundError, with jjx's message, when CWD is outside a jj
// repository, and an error when jjx cannot run or puts the repository's
// workspaces outside ~/.worktrees.
func PathBasedRepositoryLabel(cwd string) (string, error) {
	result, err := run(command.Spec{
		Name: "jjx",
		Args: []string{"workspace", "path"},
		Dir:  cwd,
	})
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		message := strings.TrimPrefix(strings.TrimSpace(result.Stderr), "error: ")
		return "", &RepositoryNotFoundError{message: "could not find this repository's worktrees: " + message}
	}

	folder := filepath.Clean(strings.TrimSuffix(result.Stdout, "\n"))
	if !IsInside(folder, Root()) || folder == Root() {
		return "", fmt.Errorf("jjx puts this repository's workspaces in %s, outside %s", folder, Root())
	}
	relative, err := filepath.Rel(Root(), folder)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(relative), nil
}

// UnreadableRepository is a registered repository whose worktrees could not
// be found, and why.
type UnreadableRepository struct {
	Repository Repository
	Reason     string
}

// Inventory is the worktrees of the repositories asked about, sorted by
// label, and the repositories that could not be read.
type Inventory struct {
	Worktrees  []Worktree
	Unreadable []UnreadableRepository
}

// DiscoverWorktrees returns the worktrees of REPOSITORIES. A repository that
// cannot be read, such as a checkout that no longer exists, is reported in
// Unreadable and the others are still read. Where two repositories report
// one label, the first wins.
func DiscoverWorktrees(repositories []Repository) Inventory {
	var inventory Inventory
	seen := map[string]bool{}
	for _, repository := range repositories {
		found, err := RepositoryWorktrees(repository)
		if err != nil {
			inventory.Unreadable = append(inventory.Unreadable, UnreadableRepository{
				Repository: repository,
				Reason:     err.Error(),
			})
			continue
		}
		for _, worktree := range found {
			if !seen[worktree.Label] {
				seen[worktree.Label] = true
				inventory.Worktrees = append(inventory.Worktrees, worktree)
			}
		}
	}
	slices.SortStableFunc(inventory.Worktrees, func(a, b Worktree) int {
		return strings.Compare(a.Label, b.Label)
	})
	return inventory
}

// RepositoryWorktrees returns REPOSITORY's worktrees, labelled with its name,
// in jj's order. A worktree is a workspace whose folder still holds a
// workspace jj workspace add created; one jj records no folder for, or whose
// folder is gone, is left out, since it cannot be opened. No working copy is
// snapshotted. It fails when the checkout is missing or holds no jj
// workspace, or when jj fails.
func RepositoryWorktrees(repository Repository) ([]Worktree, error) {
	if !isDir(repository.Checkout) {
		return nil, errors.New("it does not exist")
	}
	if !isDir(filepath.Join(repository.Checkout, ".jj")) {
		return nil, errors.New("it is not a jj repository")
	}

	found, err := workspaces(repository.Checkout)
	if err != nil {
		return nil, err
	}
	var worktrees []Worktree
	for _, workspace := range found {
		switch folder := workspace.folder.(type) {
		case addedWorkspaceFolder:
			worktrees = append(worktrees, Worktree{
				Label: repository.Name + "/" + workspace.name,
				Path:  folder.root,
			})
		case mainCheckoutFolder, noFolderRecorded, abandonedFolder:
		}
	}
	return worktrees, nil
}

// workspace is one jj workspace of a repository and what its recorded root
// holds.
type workspace struct {
	name   string
	folder workspaceFolder
}

// workspaceFolder is what a jj workspace's recorded root holds now.
//
//sumtype:decl
type workspaceFolder interface{ isWorkspaceFolder() }

// mainCheckoutFolder is the repository's main checkout, which holds the
// repository's store in .jj/repo.
type mainCheckoutFolder struct{ root string }

// addedWorkspaceFolder is a folder holding a workspace jj workspace add
// created, whose .jj/repo is a file pointing at the store.
type addedWorkspaceFolder struct{ root string }

// noFolderRecorded is a workspace jj records no root for.
type noFolderRecorded struct{}

// abandonedFolder is a recorded root that no longer holds the workspace, such
// as a folder deleted outside jj.
type abandonedFolder struct{ root string }

func (mainCheckoutFolder) isWorkspaceFolder()   {}
func (addedWorkspaceFolder) isWorkspaceFolder() {}
func (noFolderRecorded) isWorkspaceFolder()     {}
func (abandonedFolder) isWorkspaceFolder()      {}

// classifyFolder returns what ROOT, a workspace's recorded root, holds now.
func classifyFolder(root string) workspaceFolder {
	if root == "" {
		return noFolderRecorded{}
	}
	info, err := os.Stat(filepath.Join(root, ".jj", "repo"))
	switch {
	case err != nil:
		return abandonedFolder{root: root}
	case info.IsDir():
		return mainCheckoutFolder{root: root}
	case info.Mode().IsRegular():
		return addedWorkspaceFolder{root: root}
	default:
		return abandonedFolder{root: root}
	}
}

// workspaces returns each workspace of the repository CWD is in, with what
// its recorded root holds.
func workspaces(cwd string) ([]workspace, error) {
	result, err := run(command.Spec{
		Name: "jj",
		Args: []string{"--ignore-working-copy", "workspace", "list", "-T", `name ++ "\0" ++ if(root, root) ++ "\0"`},
		Dir:  cwd,
	})
	if err != nil {
		return nil, err
	}
	if result.ExitCode != 0 {
		return nil, fmt.Errorf("jj workspace list failed: %s", strings.TrimSpace(result.Stderr))
	}

	fields := strings.Split(result.Stdout, "\x00")
	var found []workspace
	for index := 0; index+1 < len(fields); index += 2 {
		found = append(found, workspace{
			name:   fields[index],
			folder: classifyFolder(fields[index+1]),
		})
	}
	return found, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// UnregisteredRepositoryError says the repository CHECKOUT is the main
// checkout of is not registered, so its worktrees are not managed.
func UnregisteredRepositoryError(checkout string) error {
	return fmt.Errorf("%s is not registered, so its worktrees are not managed; register it with: worktrees repo add", DisplayPath(checkout))
}

// Resolve returns the worktree in INVENTORY that REFERENCE names. REFERENCE
// is REPO/NAME, or a bare NAME in the repository CWD is in. REGISTERED holds
// the registered repositories INVENTORY was read from. It fails for a bare
// NAME outside a jj repository or in a repository not in REGISTERED, and
// when REFERENCE names no worktree in INVENTORY.
func Resolve(reference, cwd string, inventory Inventory, registered []Repository) (Worktree, error) {
	parts := strings.Split(reference, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return Worktree{}, fmt.Errorf("invalid worktree %q: give NAME or REPO/NAME", reference)
		}
	}

	label := reference
	if len(parts) == 1 {
		checkout, err := MainCheckout(cwd)
		if notFound, ok := errors.AsType[*RepositoryNotFoundError](err); ok {
			return Worktree{}, fmt.Errorf("%s; outside a repository, give REPO/NAME", notFound)
		}
		if err != nil {
			return Worktree{}, err
		}
		repository, ok := RegisteredRepositoryAt(checkout, registered)
		if !ok {
			return Worktree{}, UnregisteredRepositoryError(checkout)
		}
		label = repository.Name + "/" + reference
	}
	for _, worktree := range inventory.Worktrees {
		if worktree.Label == label {
			return worktree, nil
		}
	}
	return Worktree{}, fmt.Errorf("no worktree %s; create it with: worktrees new NAME", label)
}

// CheckName fails unless NAME can name a new worktree: one path component
// that does not start with -.
func CheckName(name string) error {
	if !FollowsNameRule(name) {
		return errors.New("the name must be one path component that does not start with -")
	}
	return nil
}

// Create creates worktree NAME of REPOSITORY, which CWD is in, as a new change
// on BASE. jjx makes the checkout in its path-based folder,
// ~/.worktrees/<path>/NAME, and prepares it as it prepares a new Git
// worktree; the worktree returned has the root jjx reports. jjx's progress
// goes to stderr. It fails for an invalid NAME, a workspace NAME the
// repository already has, wherever its folder is, or a jjx failure such as a
// BASE that is not one revision.
func Create(name, base, cwd string, repository Repository) (Worktree, error) {
	if err := CheckName(name); err != nil {
		return Worktree{}, err
	}
	if err := CheckNameUnused(name, cwd, repository); err != nil {
		return Worktree{}, err
	}

	// The = form keeps a BASE that starts with - from parsing as an option. jjx
	// runs in CWD so a BASE such as @ means the caller's workspace's revision.
	result, err := run(command.Spec{
		Name:       "jjx",
		Args:       []string{"workspace", "add", "--name", name, "--revision=" + base},
		Dir:        cwd,
		PassStderr: true,
	})
	if err != nil {
		return Worktree{}, err
	}
	if result.ExitCode != 0 {
		return Worktree{}, errors.New("jjx workspace add failed; see its output above")
	}
	root := strings.TrimSuffix(result.Stdout, "\n")
	if root == "" {
		return Worktree{}, errors.New("jjx workspace add did not report the worktree's folder")
	}
	return Worktree{
		Label: repository.Name + "/" + name,
		Path:  root,
	}, nil
}

// CheckNameUnused fails when a workspace of REPOSITORY, the one CWD is in,
// already has NAME. The workspace may be anywhere: the main checkout, a
// worktree, or a workspace jj still records whose folder is gone, for which
// the error gives the commands that clear it.
func CheckNameUnused(name, cwd string, repository Repository) error {
	found, err := workspaces(cwd)
	if err != nil {
		return err
	}
	label := repository.Name + "/" + name
	for _, workspace := range found {
		if workspace.name != name {
			continue
		}
		var missing string
		switch folder := workspace.folder.(type) {
		case mainCheckoutFolder:
			return fmt.Errorf("%s names this repository's main checkout; choose another name", name)
		case addedWorkspaceFolder:
			return fmt.Errorf("%s already exists; open it with: worktrees open %s", label, label)
		case noFolderRecorded:
			missing = "jj records no folder for it"
		case abandonedFolder:
			missing = fmt.Sprintf("its folder, %s, no longer holds it", DisplayPath(folder.root))
		}
		return fmt.Errorf(
			"jj still records workspace %s, but %s; to create it again, first run: %s",
			name, missing, forgetWorkspaceCommand(name, repository.Checkout),
		)
	}
	return nil
}

// forgetWorkspaceCommand returns the shell command that drops workspace NAME,
// whose folder is gone, from the repository whose main checkout is CHECKOUT.
// In a colocated repository jj backs each workspace with a Git worktree,
// which forgetting the workspace leaves registered, so Git would refuse a new
// worktree at the same folder; the command prunes it too. Pruning drops only
// Git worktrees whose folders are gone.
func forgetWorkspaceCommand(name, checkout string) string {
	quoted := messages.ShellQuote(checkout)
	forget := fmt.Sprintf("jj -R %s workspace forget %s", quoted, messages.ShellQuote(name))
	if _, err := os.Lstat(filepath.Join(checkout, ".git")); err == nil {
		forget += fmt.Sprintf(" && git -C %s worktree prune", quoted)
	}
	return forget
}

// RenameWorkspace renames WORKTREE's jj workspace NAME and returns the
// worktree under its new label. jj changes only the name it records: the
// folder, its working copy, and the Git worktree backing it stay. It fails
// with jj's message when jj refuses, such as for a name another workspace
// has.
func RenameWorkspace(worktree Worktree, name string) (Worktree, error) {
	if _, err := jj(worktree, "workspace", "rename", name); err != nil {
		return Worktree{}, err
	}
	return Worktree{
		Label: worktree.RepositoryName() + "/" + name,
		Path:  worktree.Path,
	}, nil
}

// StartOnTrunk moves WORKTREE's working copy to a new empty change on
// trunk(). jj abandons the old working copy when it was empty and
// undescribed; other revisions stay in the repository.
func StartOnTrunk(worktree Worktree) error {
	_, err := jj(worktree, "new", Trunk)
	return err
}

// DeleteCheckout deletes WORKTREE's checkout with jjx workspace remove, which
// first snapshots its working copy. The worktree's revisions stay in the
// repository; ignored files in the checkout are deleted with it. jjx refuses
// anything that is not a workspace jj workspace add created. With DRYRUN, jjx
// only checks that. jjx's and jj's messages go to stderr.
func DeleteCheckout(worktree Worktree, dryRun bool) error {
	args := []string{"workspace", "remove"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	args = append(args, "--", worktree.Path)
	// jjx's stdout repeats what the caller reports, so it is captured and dropped.
	result, err := run(command.Spec{
		Name:       "jjx",
		Args:       args,
		Dir:        filepath.Dir(worktree.Path),
		PassStderr: true,
	})
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return errors.New("jjx workspace remove failed; see its output above")
	}
	return nil
}

// jj runs jj without color in WORKTREE and returns its stdout, failing with
// the worktree's label and jj's message when jj fails.
func jj(worktree Worktree, args ...string) (string, error) {
	result, err := run(command.Spec{
		Name: "jj",
		Args: append([]string{"--color=never"}, args...),
		Dir:  worktree.Path,
	})
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		message := strings.TrimSpace(result.Stderr)
		if message == "" {
			message = fmt.Sprintf("jj exited with %d", result.ExitCode)
		}
		return "", fmt.Errorf("%s: %s", worktree.Label, message)
	}
	return result.Stdout, nil
}

// run runs SPEC, failing with the program's name when it cannot start.
func run(spec command.Spec) (command.Result, error) {
	result, err := command.Run(spec)
	if err != nil {
		return result, fmt.Errorf("could not run %s: %w", spec.Name, err)
	}
	return result, nil
}
