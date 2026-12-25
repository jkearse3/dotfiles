// Package document is the files that margin shows, and the links that lead to them.
package document

import (
	"crypto/rand"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jkearse3/dotfiles/packages/margin/internal/markdown"
)

// Document is a file with a link. Whoever has the link can read every file under
// Root, and comment on the Markdown ones.
type Document struct {
	Path  string // absolute and without symbolic links
	Root  string // of the repository that has the file, or else its folder
	ID    string // names it on the command line, such as @7
	Token string // names it in URLs, and is what makes them secret
}

// Title returns the document's first heading, or its file name when it has none or
// cannot be read.
func (d Document) Title() string {
	if IsMarkdown(d.Path) && d.IsAvailable() {
		if source, err := markdown.Read(d.Path); err == nil {
			if title := markdown.Title(source); title != "" {
				return title
			}
		}
	}

	return filepath.Base(d.Path)
}

// URL returns the document's address below origin. It keeps the path under Root, so
// that relative links in the document lead to the files beside it.
func (d Document) URL(origin string) string {
	address := url.URL{Path: "/" + d.Token + "/" + PathBelow(d.Root, d.Path)}

	return origin + address.EscapedPath()
}

// IsAvailable reports whether the file is still where it was, and not a link to
// another one by now.
func (d Document) IsAvailable() bool {
	path, err := filepath.EvalSymlinks(d.Path)

	return err == nil && path == d.Path && IsFile(path)
}

// Registry is the documents with a link, the oldest first.
type Registry struct {
	mu        sync.Mutex
	documents []Document
	lastID    int
}

// Register returns the document at path, which it gives a link if it has none.
func (r *Registry) Register(path string) Document {
	r.mu.Lock()
	defer r.mu.Unlock()

	if i := slices.IndexFunc(r.documents, HasPath(path)); i >= 0 {
		return r.documents[i]
	}

	root := RepositoryRoot(path)
	if root == "" {
		root = filepath.Dir(path)
	}

	r.lastID++
	d := Document{
		Path:  path,
		Root:  root,
		ID:    "@" + strconv.Itoa(r.lastID),
		Token: rand.Text(),
	}
	r.documents = append(r.documents, d)

	return d
}

// Find returns the document for which is holds, such as HasID, if one has a link.
func (r *Registry) Find(is func(Document) bool) (Document, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	i := slices.IndexFunc(r.documents, is)
	if i < 0 {
		return Document{}, false
	}

	return r.documents[i], true
}

// Remove retires the link of the document that is what the caller looks for, and
// reports whether one had it. The next link of that file is a new one.
func (r *Registry) Remove(is func(Document) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	count := len(r.documents)
	r.documents = slices.DeleteFunc(r.documents, is)

	return len(r.documents) < count
}

// List returns the documents, the newest first.
func (r *Registry) List() []Document {
	r.mu.Lock()
	defer r.mu.Unlock()

	documents := slices.Clone(r.documents)
	slices.Reverse(documents)

	return documents
}

// HasPath looks for the document at path.
func HasPath(path string) func(Document) bool {
	return func(d Document) bool { return d.Path == path }
}

// HasID looks for the document that id names on the command line.
func HasID(id string) func(Document) bool {
	return func(d Document) bool { return d.ID == id }
}

// HasToken looks for the document that token names in URLs.
func HasToken(token string) func(Document) bool {
	return func(d Document) bool { return d.Token == token }
}

// RepositoryRoot returns the root of the jj or Git working copy that the file at
// path is in, or "" when it is in none.
func RepositoryRoot(path string) string {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, ".jj")); err == nil && info.IsDir() {
			return dir
		}

		// This is a file in a linked worktree.
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}

		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// PathBelow returns path, which is in the folder root or a folder below it, from there.
func PathBelow(root, path string) string {
	return strings.TrimPrefix(strings.TrimPrefix(path, root), "/")
}

// IsFile reports whether path leads to a regular file.
func IsFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}

// IsMarkdown tells by its name whether the file at path shows as a page.
func IsMarkdown(path string) bool {
	return filepath.Ext(path) == ".md"
}
