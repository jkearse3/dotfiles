// Package registry keeps the jj repositories whose worktrees are managed. They are in
// a JSON file, by name, each with the path of its main checkout:
//
//	{
//	  "repositories": {
//	    "dotfiles": { "path": "~/dotfiles" }
//	  }
//	}
//
// The user may edit the file too, so a change keeps all other members, in their order.
package registry

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// File is the path of a registry, which may be a symbolic link. A registry that is
// missing has no repositories.
type File string

// Repositories returns the registered repositories in the order of the file, with ~
// expanded in their paths. It fails when the file is no such registry.
func (f File) Repositories() ([]worktree.Repository, error) {
	r, err := f.read()
	if err != nil {
		return nil, err
	}

	return r.repositories, nil
}

// Edit has change change the registry, and writes it unless change fails. Nobody else
// changes it meanwhile, as Edit has its lock, the file with .lock after its name.
func (f File) Edit(change func(*Registry) error) error {
	path := follow(string(f))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("could not lock the registry: %w", err)
	}

	lock, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("could not lock the registry: %w", err)
	}
	defer func() { _ = lock.Close() }() // This unlocks it.

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("could not lock the registry with %s: %w", lock.Name(), err)
	}

	r, err := f.read()
	if err != nil {
		return err
	}

	if err := change(r); err != nil || r.changed == nil {
		return err
	}

	if err := replace(path, r.changed); err != nil {
		return fmt.Errorf("could not write the registry: %w", err)
	}

	return nil
}

// follow returns path with its links resolved, also those to something that is not there
// yet, which realpath.Resolve keeps.
func follow(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return path // Such as links in a circle. Reading the file fails too.
	}

	dir, name := filepath.Split(strings.TrimRight(path, "/"))
	path = filepath.Join(follow(dir), name)
	link, err := os.Readlink(path)
	if err != nil {
		return path
	}

	return follow(worktree.From(filepath.Dir(path), link))
}

func (f File) read() (*Registry, error) {
	text, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return &Registry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the registry: %w", err)
	}

	r, err := parse(text)
	if err != nil {
		return nil, fmt.Errorf("the registry %s is invalid: %w", f, err)
	}

	return r, nil
}

// replace replaces the file at path, or creates it, so that nobody finds it half
// written.
func replace(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".repositories-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }() // It is gone once renamed.

	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}

// Registry is the content of a registry. Each repository has a name of its own that
// worktree.IsName allows, and a folder of its own, which may be gone.
type Registry struct {
	// document is the whole file, and entries what it has under repositoriesName.
	document, entries object
	repositories      []worktree.Repository
	// changed is the new text of the file, or nil without a change.
	changed []byte
}

const repositoriesName = "repositories"

func parse(text []byte) (*Registry, error) {
	document, err := parseObject(text)
	if err != nil {
		return nil, err
	}

	r := Registry{document: document}
	if i := document.index(repositoriesName); i >= 0 {
		r.entries, err = parseObject(document[i].value)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", repositoriesName, err)
		}
	}

	names := map[string]string{} // by the real path of the folder
	for _, m := range r.entries {
		if !worktree.IsName(m.name) {
			return nil, NameError(m.name)
		}

		var entry struct {
			Path *string `json:"path"`
		}
		if err := json.Unmarshal(m.value, &entry); err != nil || entry.Path == nil {
			return nil, fmt.Errorf(`repository %q must be an object with a string "path"`, m.name)
		}

		checkout, err := worktree.ExpandHome(*entry.Path)
		if err != nil {
			return nil, fmt.Errorf("repository %q: %w", m.name, err)
		}

		folder := realpath.Resolve(checkout)
		if other, ok := names[folder]; ok {
			return nil, fmt.Errorf("repositories %q and %q name the same folder, %s", other, m.name, folder)
		}
		names[folder] = m.name

		r.repositories = append(r.repositories, worktree.Repository{
			Name:     m.name,
			Checkout: checkout,
		})
	}

	return &r, nil
}

// NameError returns the error for a name that worktree.IsName does not allow.
func NameError(name string) error {
	return fmt.Errorf("repository name %q must be one path component that does not start with -", name)
}

// Repositories returns the registered repositories, with the changes made so far.
func (r *Registry) Repositories() []worktree.Repository {
	return slices.Clone(r.repositories)
}

// Set registers the repository with the main checkout at the path checkout: a new one
// after all others, and one with that name in the place of its former checkout.
func (r *Registry) Set(name, checkout string) error {
	var entry object
	if i := r.entries.index(name); i >= 0 {
		entry, _ = parseObject(r.entries[i].value) // parse has checked it.
	}

	entry, err := entry.with("path", worktree.DisplayPath(checkout))
	if err != nil {
		return err
	}

	entries, err := r.entries.with(name, entry)
	if err != nil {
		return err
	}

	return r.change(entries)
}

// Rename gives the repository name the name to.
func (r *Registry) Rename(name, to string) error {
	i := r.entries.index(name)
	if i < 0 {
		return fmt.Errorf("no repository is registered as %s", name)
	}
	if r.entries.index(to) >= 0 {
		return fmt.Errorf("a repository is already registered as %s", to)
	}

	entries := slices.Clone(r.entries)
	entries[i].name = to

	return r.change(entries)
}

// Remove unregisters the repository name.
func (r *Registry) Remove(name string) error {
	return r.change(slices.DeleteFunc(slices.Clone(r.entries), func(m member) bool { return m.name == name }))
}

// change replaces the entries, unless the registry would break a rule with these.
func (r *Registry) change(entries object) error {
	document, err := r.document.with(repositoriesName, entries)
	if err != nil {
		return err
	}

	text, err := json.Marshal(document, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}

	changed, err := parse(text)
	if err != nil {
		return err
	}

	changed.changed = append(text, '\n')
	*r = *changed

	return nil
}
