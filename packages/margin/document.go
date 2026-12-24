package main

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// document is a file with a link. Whoever has the link can read every file under
// root, and comment on the Markdown ones.
type document struct {
	path  string // absolute and without symbolic links
	root  string
	id    string // names it on the command line, such as @7
	token string // names it in URLs, and is what makes them secret
}

// title returns the document's first heading, or its file name when it has none or
// cannot be read.
func (d document) title() string {
	if isMarkdown(d.path) && d.isAvailable() {
		if source, err := readMarkdown(d.path); err == nil {
			if title := firstHeading(parseMarkdown(source), source, 6); title != "" {
				return title
			}
		}
	}

	return filepath.Base(d.path)
}

// url returns the document's address below origin. It keeps the path under root, so
// that relative links in the document lead to the files beside it.
func (d document) url(origin string) string {
	address := url.URL{Path: "/" + d.token + "/" + pathBelow(d.root, d.path)}

	return origin + address.EscapedPath()
}

// isAvailable reports whether the file is still where it was, and not a link to
// another one by now.
func (d document) isAvailable() bool {
	path, err := filepath.EvalSymlinks(d.path)

	return err == nil && path == d.path && isFile(path)
}

// registry is the documents with a link, the oldest first.
type registry struct {
	mu        sync.Mutex
	documents []document
	lastID    int
}

// register returns the document at path, which it gives a link if it has none.
func (r *registry) register(path string) document {
	r.mu.Lock()
	defer r.mu.Unlock()

	if i := slices.IndexFunc(r.documents, hasPath(path)); i >= 0 {
		return r.documents[i]
	}

	root := repositoryRoot(path)
	if root == "" {
		root = filepath.Dir(path)
	}

	r.lastID++
	d := document{
		path:  path,
		root:  root,
		id:    "@" + strconv.Itoa(r.lastID),
		token: rand.Text(),
	}
	r.documents = append(r.documents, d)

	return d
}

// find returns the document that is what the caller looks for, if one has a link.
func (r *registry) find(is func(document) bool) (document, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	i := slices.IndexFunc(r.documents, is)
	if i < 0 {
		return document{}, false
	}

	return r.documents[i], true
}

// remove retires the link of the document that is what the caller looks for, and
// reports whether one had it. The next link of that file is a new one.
func (r *registry) remove(is func(document) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	count := len(r.documents)
	r.documents = slices.DeleteFunc(r.documents, is)

	return len(r.documents) < count
}

// list returns the documents, the newest first.
func (r *registry) list() []document {
	r.mu.Lock()
	defer r.mu.Unlock()

	documents := slices.Clone(r.documents)
	slices.Reverse(documents)

	return documents
}

func hasPath(path string) func(document) bool {
	return func(d document) bool { return d.path == path }
}

func hasID(id string) func(document) bool {
	return func(d document) bool { return d.id == id }
}

func hasToken(token string) func(document) bool {
	return func(d document) bool { return d.token == token }
}

// repositoryRoot returns the root of the jj or Git working copy that the file at
// path is in, or "" when it is in none.
func repositoryRoot(path string) string {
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

// pathBelow returns path, which is in the folder root or a folder below it, from there.
func pathBelow(root, path string) string {
	return strings.TrimPrefix(strings.TrimPrefix(path, root), "/")
}

// resolve returns the absolute path without symbolic links, as far as it exists.
func resolve(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}

	// filepath.Dir would drop "..", which after a link does not lead back.
	parent, name := filepath.Split(strings.TrimRight(path, "/"))
	if !errors.Is(err, fs.ErrNotExist) || parent == "" {
		return filepath.Clean(path)
	}

	return filepath.Join(resolve(parent), name)
}

func isFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}

func isMarkdown(path string) bool {
	return filepath.Ext(path) == ".md"
}
