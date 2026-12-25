// Package worktree finds, creates, and changes the worktrees of registered
// repositories, and reads their state from jj.
//
// A worktree is any jj workspace of a repository but its main checkout, wherever its
// folder is. Nothing else is kept about one. jjx chooses the folder of a new one, below
// ~/.worktrees, and the folder keeps its name when the workspace gets another.
package worktree

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// Repository is a registered jj repository.
type Repository struct {
	// Name is the name it is registered under.
	Name string
	// Checkout is the path of its main checkout, as the registry has it but for a ~. Its
	// folder may be gone.
	Checkout string
}

// Worktree is a worktree of a registered repository.
type Worktree struct {
	// Repository is the name its repository is registered under.
	Repository string
	// Name is that of its jj workspace. jj allows a slash in it.
	Name string
	// Path is the root of its checkout.
	Path string
}

// Label returns how the user and the terminal apps name the worktree. Its first slash
// ends the name of the repository, which has none.
func (w Worktree) Label() string {
	return w.Repository + "/" + w.Name
}

// RepositoryAt returns the one of repositories with the main checkout at path.
func RepositoryAt(path string, repositories []Repository) (Repository, bool) {
	i := slices.IndexFunc(repositories, func(r Repository) bool { return SameFolder(r.Checkout, path) })
	if i < 0 {
		return Repository{}, false
	}

	return repositories[i], true
}

// IsName tells whether a new worktree or repository can have the name: it is one
// component of a path, and no option.
func IsName(name string) bool {
	return !isNoFolder(name) && !strings.HasPrefix(name, "-") && !strings.Contains(name, "/")
}

func isNoFolder(name string) bool {
	return name == "" || name == "." || name == ".."
}

// CheckName fails for a name that no new worktree can have.
func CheckName(name string) error {
	if !IsName(name) {
		return errors.New("the name must be one path component that does not start with -")
	}

	return nil
}

// ErrNotFound is the error of Find for a label that no worktree has.
var ErrNotFound = errors.New("no worktree")

// Find returns the one of worktrees that reference names, by its label or, in the
// folder dir of its repository, by its name alone. repositories are the registered ones.
func Find(reference, dir string, worktrees []Worktree, repositories []Repository) (Worktree, error) {
	parts := strings.Split(reference, "/")
	if slices.ContainsFunc(parts, isNoFolder) {
		return Worktree{}, fmt.Errorf("invalid worktree %q: give NAME or REPO/NAME", reference)
	}

	label := reference
	if len(parts) == 1 {
		repository, err := CurrentRepository(dir, repositories)
		if errors.Is(err, jj.ErrNoRepository) {
			return Worktree{}, fmt.Errorf("%w; outside a repository, give REPO/NAME", err)
		}
		if err != nil {
			return Worktree{}, err
		}

		label = repository.Name + "/" + reference
	}

	i := slices.IndexFunc(worktrees, func(w Worktree) bool { return w.Label() == label })
	if i < 0 {
		return Worktree{}, fmt.Errorf("%w %s; create it with: worktrees new NAME", ErrNotFound, label)
	}

	return worktrees[i], nil
}

// CurrentRepository returns the one of repositories that dir is in.
func CurrentRepository(dir string, repositories []Repository) (Repository, error) {
	checkout, err := jj.MainCheckout(dir)
	if err != nil {
		return Repository{}, err
	}

	repository, ok := RepositoryAt(checkout, repositories)
	if !ok {
		return Repository{}, &UnregisteredError{checkout}
	}

	return repository, nil
}

// UnregisteredError is the error for a repository that is not registered.
type UnregisteredError struct {
	// Checkout is the path of its main checkout.
	Checkout string
}

func (e *UnregisteredError) Error() string {
	return fmt.Sprintf("%s is not registered, so its worktrees are not managed; register it with: worktrees repo add",
		DisplayPath(e.Checkout))
}
