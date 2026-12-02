// Package registry holds the registry: the jj repositories whose worktrees
// worktrees manages, by name.
//
// The registry is the JSON file $XDG_CONFIG_HOME/worktrees/repositories.json,
// ~/.config standing in for an unset or relative $XDG_CONFIG_HOME:
//
//	{
//	  "repositories": {
//	    "dotfiles": { "path": "~/dotfiles" }
//	  }
//	}
//
// Each key of "repositories" is a repository's name, REPO in its worktrees'
// labels, and follows the worktree NAME rule: one path component that does
// not start with -. Each entry is an object whose "path" is the repository's
// main checkout, with a leading ~ for the home directory. A missing file, or
// one without "repositories", registers nothing. Loading fails, naming the
// file and the problem, for invalid JSON (NaN and Infinity included), a key
// repeated in any object, a malformed entry, a name breaking the rule, or two
// entries naming the same folder once ~ is expanded and symlinks resolve. An
// entry whose folder no longer exists still loads.
//
// worktrees repo add, rename, and remove edit it, holding an exclusive lock
// on a sidecar file beside it, keeping entry order, unknown top-level keys,
// and unknown entry fields, and replacing it at once through any symlink.
// It is written as UTF-8 indented by two spaces; members an edit does not
// set keep their keys and values as written, escapes and number literals
// included, apart from the space between them. It can be edited by hand.
//
// Before names, the registry was the plain file
// $XDG_CONFIG_HOME/worktrees/repositories, one main checkout per line. It is
// read only to convert it with worktrees repo migrate; while it is the only
// registry, every other command refuses, and once repositories.json exists it
// is never read. It is never modified, so an older worktrees can still read
// it.
package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"worktrees/internal/worktree"
)

func configFolder() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(worktree.Home(), ".config")
	}
	return filepath.Join(base, "worktrees")
}

// Path returns the registry file's path, whether or not it exists.
func Path() string {
	return filepath.Join(configFolder(), "repositories.json")
}

// OldPath returns the old plain registry file's path, whether or not it
// exists.
func OldPath() string {
	return filepath.Join(configFolder(), "repositories")
}

// OldRegistryError says only the old plain registry exists, so commands
// other than repo migrate refuse until it is converted.
func OldRegistryError() error {
	return fmt.Errorf(
		"the registry %s is in the old format; preview the change with: worktrees repo migrate --dry-run; then run: worktrees repo migrate",
		OldPath(),
	)
}

// Repositories returns every registered repository, in file order, with ~
// expanded in their paths, so one whose folder no longer exists is still
// returned. It fails with OldRegistryError when only the old plain registry
// exists, and when the registry cannot be read or breaks its rules.
func Repositories() ([]worktree.Repository, error) {
	loaded, err := load()
	if err != nil {
		return nil, err
	}
	return loaded.repositories, nil
}

// Edit is the registry's content, loaded under its lock for Editing to write
// back once changed. Each change keeps the registry's rules, failing rather
// than breaking one, so callers check them first to give their own messages.
type Edit struct {
	// document is the whole JSON document, unknown keys and fields included,
	// as it is to be written back, with entries in place of its
	// "repositories".
	document     *object
	entries      *object
	repositories []worktree.Repository
	isChanged    bool
}

// Repositories returns the registered repositories, in file order, with
// every change made so far.
func (e *Edit) Repositories() []worktree.Repository {
	return append([]worktree.Repository(nil), e.repositories...)
}

// Add registers the main checkout CHECKOUT under NAME, after every other
// entry, and returns it.
func (e *Edit) Add(name, checkout string) (worktree.Repository, error) {
	if !worktree.FollowsNameRule(name) {
		return worktree.Repository{}, errors.New(worktree.NameRuleError(name))
	}
	if e.has(name) {
		return worktree.Repository{}, fmt.Errorf("a repository is already registered as %s", name)
	}
	if err := e.checkFolderUnregistered(checkout, ""); err != nil {
		return worktree.Repository{}, err
	}

	e.entries.set(name, newEntry(checkout))
	added := worktree.Repository{
		Name:     name,
		Checkout: checkout,
	}
	e.repositories = append(e.repositories, added)
	e.isChanged = true
	return added, nil
}

// Move points registered repository NAME at the main checkout CHECKOUT, the
// entry keeping its position and other fields, and returns it.
func (e *Edit) Move(name, checkout string) (worktree.Repository, error) {
	if err := e.checkFolderUnregistered(checkout, name); err != nil {
		return worktree.Repository{}, err
	}

	entryValue, found := e.entries.get(name)
	if !found {
		return worktree.Repository{}, fmt.Errorf("no repository is registered as %s", name)
	}
	// Loading checked that every entry is an object.
	entry, err := decodeObject(entryValue)
	if err != nil {
		return worktree.Repository{}, err
	}
	entry.set("path", encodeString(worktree.DisplayPath(checkout)))
	e.entries.set(name, entry.encode())
	moved := worktree.Repository{
		Name:     name,
		Checkout: checkout,
	}
	for index, repository := range e.repositories {
		if repository.Name == name {
			e.repositories[index] = moved
		}
	}
	e.isChanged = true
	return moved, nil
}

// Rename registers repository NAME as NEWNAME instead, the entry keeping its
// position, path, and other fields, and returns it.
func (e *Edit) Rename(name, newName string) (worktree.Repository, error) {
	if !worktree.FollowsNameRule(newName) {
		return worktree.Repository{}, errors.New(worktree.NameRuleError(newName))
	}
	if e.has(newName) {
		return worktree.Repository{}, fmt.Errorf("a repository is already registered as %s", newName)
	}
	index := e.index(name)
	if index < 0 {
		return worktree.Repository{}, fmt.Errorf("no repository is registered as %s", name)
	}

	e.entries.rename(name, newName)
	e.repositories[index].Name = newName
	e.isChanged = true
	return e.repositories[index], nil
}

// Remove unregisters repository NAME.
func (e *Edit) Remove(name string) {
	e.entries.delete(name)
	if index := e.index(name); index >= 0 {
		e.repositories = append(e.repositories[:index], e.repositories[index+1:]...)
	}
	e.isChanged = true
}

func (e *Edit) has(name string) bool {
	return e.index(name) >= 0
}

func (e *Edit) index(name string) int {
	for index, repository := range e.repositories {
		if repository.Name == name {
			return index
		}
	}
	return -1
}

func (e *Edit) checkFolderUnregistered(checkout, exceptName string) error {
	for _, repository := range e.repositories {
		if repository.Name != exceptName && worktree.IsSameFolder(repository.Checkout, checkout) {
			return fmt.Errorf("%s is already registered as %s", worktree.DisplayPath(checkout), repository.Name)
		}
	}
	return nil
}

// Editing loads the registry under an exclusive lock, lets CHANGE change it,
// and writes it back when changed. The lock, a sidecar file beside the
// registry's resolved file, is held until CHANGE returns, so two commands
// editing at once cannot lose each other's change. A CHANGE that fails
// writes nothing. The registry is created when missing. It fails as
// Repositories does, and when the registry cannot be written.
func Editing(change func(*Edit) error) error {
	return withLock(func() error {
		loaded, err := load()
		if err != nil {
			return err
		}
		edit := &Edit{
			document:     loaded.document,
			entries:      loaded.entries,
			repositories: loaded.repositories,
		}
		if err := change(edit); err != nil {
			return err
		}
		if edit.isChanged {
			// A document without "repositories" gets it after its other keys.
			edit.document.set("repositories", edit.entries.encode())
			return writeDocument(edit.document)
		}
		return nil
	})
}

// WriteConverted creates the registry holding REPOSITORIES, in order: those
// converted from the old plain registry. It fails, writing nothing, when the
// registry exists by the time its lock is held, or cannot be written.
func WriteConverted(repositories []worktree.Repository) error {
	return withLock(func() error {
		if exists(Path()) {
			return fmt.Errorf("%s appeared while converting; run worktrees repo migrate again", Path())
		}
		entries := &object{}
		for _, repository := range repositories {
			entries.set(repository.Name, newEntry(repository.Checkout))
		}
		document := &object{}
		document.set("repositories", entries.encode())
		return writeDocument(document)
	})
}

// ReadOld returns every main checkout in the old plain registry, or none
// when it is missing. Each line holds one path, with a leading ~ for the
// home directory; blank lines and lines starting with # are skipped. Paths
// are returned with ~ expanded, in file order, each folder once with its
// first spelling.
func ReadOld() ([]string, error) {
	content, err := os.ReadFile(OldPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the registry %s: %w", OldPath(), err)
	}

	var checkouts []string
	for line := range strings.Lines(string(content)) {
		entry := strings.TrimSpace(line)
		if entry == "" || strings.HasPrefix(entry, "#") {
			continue
		}
		path := worktree.ExpandUser(entry)
		seen := false
		for _, checkout := range checkouts {
			seen = seen || worktree.IsSameFolder(path, checkout)
		}
		if !seen {
			checkouts = append(checkouts, path)
		}
	}
	return checkouts, nil
}

// IsConverting reports whether repo migrate would convert: repositories.json
// does not exist and the old registry does.
func IsConverting() bool {
	return !exists(Path()) && exists(OldPath())
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// newEntry returns the registry entry for the main checkout CHECKOUT.
func newEntry(checkout string) json.RawMessage {
	entry := &object{}
	entry.set("path", encodeString(worktree.DisplayPath(checkout)))
	return entry.encode()
}

// loaded is the registry file's whole JSON document, its "repositories"
// object, empty when it has none, and the repositories it registers.
type loaded struct {
	document     *object
	entries      *object
	repositories []worktree.Repository
}

// load reads and checks the registry. A missing one registers nothing unless
// the old plain registry exists.
func load() (loaded, error) {
	path := Path()
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if exists(OldPath()) {
			return loaded{}, OldRegistryError()
		}
		return loaded{
			document: &object{},
			entries:  &object{},
		}, nil
	}
	if err != nil {
		return loaded{}, fmt.Errorf("could not read the registry %s: %w", path, err)
	}

	result, err := parse(content)
	if err != nil {
		return loaded{}, fmt.Errorf("the registry %s is invalid: %w", path, err)
	}
	return result, nil
}

func parse(text []byte) (loaded, error) {
	documentValue, err := decodeDocument(text)
	if err != nil {
		return loaded{}, err
	}
	if !isObject(documentValue) {
		return loaded{}, errors.New("it must hold a JSON object")
	}
	document, err := decodeObject(documentValue)
	if err != nil {
		return loaded{}, err
	}

	result := loaded{
		document: document,
		entries:  &object{},
	}
	entriesValue, ok := document.get("repositories")
	if !ok {
		return result, nil
	}
	if !isObject(entriesValue) {
		return loaded{}, errors.New(`"repositories" must be an object mapping each repository's name to its entry`)
	}
	if result.entries, err = decodeObject(entriesValue); err != nil {
		return loaded{}, err
	}
	folders := map[string]string{}
	for _, member := range result.entries.members {
		name := member.key
		if !worktree.FollowsNameRule(name) {
			return loaded{}, errors.New(worktree.NameRuleError(name))
		}
		path, ok := entryPath(member.value)
		if !ok {
			return loaded{}, fmt.Errorf(`repository %q must be an object with a string "path"`, name)
		}

		checkout := worktree.ExpandUser(path)
		folder := worktree.RealPath(checkout)
		if other, taken := folders[folder]; taken {
			return loaded{}, fmt.Errorf("repositories %q and %q name the same folder, %s", other, name, folder)
		}
		folders[folder] = name
		result.repositories = append(result.repositories, worktree.Repository{
			Name:     name,
			Checkout: checkout,
		})
	}
	return result, nil
}

// entryPath returns the string "path" of a registry entry, and whether the
// entry is an object with one.
func entryPath(entry json.RawMessage) (string, bool) {
	if !isObject(entry) {
		return "", false
	}
	read, err := decodeObject(entry)
	if err != nil {
		return "", false
	}
	value, _ := read.get("path")
	return stringValue(value)
}

// withLock runs LOCKED holding an exclusive lock on the registry's sidecar
// lock file, which sits beside the registry's resolved file, since the
// registry may be a symlink such as one a home manager placed.
func withLock(locked func() error) error {
	resolved := worktree.RealPath(Path())
	lockPath := resolved + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return fmt.Errorf("could not lock the registry with %s: %w", lockPath, err)
	}
	file, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("could not lock the registry with %s: %w", lockPath, err)
	}
	// Closing the file releases the lock; there is nothing to do if it fails.
	defer func() { _ = file.Close() }()

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("could not lock the registry with %s: %w", lockPath, err)
	}
	return locked()
}

// writeDocument replaces the registry with DOCUMENT at once, so a failure
// never leaves it half written. The registry may be a symlink, such as one a
// home manager placed, so the file it points to is replaced.
func writeDocument(document *object) error {
	path := worktree.RealPath(Path())
	fail := func(err error) error {
		return fmt.Errorf("could not write the registry %s: %w", Path(), err)
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, document.encode(), "", "  "); err != nil {
		return fail(err)
	}
	indented.WriteByte('\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fail(err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".repositories-")
	if err != nil {
		return fail(err)
	}
	_, writeErr := file.Write(indented.Bytes())
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(file.Name())
		return fail(err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		_ = os.Remove(file.Name())
		return fail(err)
	}
	return nil
}
