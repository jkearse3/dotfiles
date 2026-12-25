// Package comment keeps the comments on documents, and finds the passages they are
// about once a document has changed.
package comment

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
)

// Comment is one comment on a document.
type Comment struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	Passage
	Body   string `json:"body"`
	Status Status `json:"status"`
}

// Status is whether a comment is still to be dealt with.
type Status string

const (
	StatusOpen     Status = "open"
	StatusResolved Status = "resolved"
)

func (s Status) check() error {
	if s != StatusOpen && s != StatusResolved {
		return fmt.Errorf("status %q is neither open nor resolved", s)
	}

	return nil
}

// commentFile is what margin keeps for a document that has or had comments. Its
// format is README.md's.
type commentFile struct {
	Version  int       `json:"version"`
	Document string    `json:"document"`
	Comments []Comment `json:"comments"`
}

const commentFileVersion = 1

// Store keeps the comments on each document in a file of their own: in a
// repository's ignored .agent/margin, which all its worktrees and workspaces share,
// and else in the folder margin of StateHome.
type Store struct {
	StateHome string     // the folder that programs keep the user's state in
	mu        sync.Mutex // Several links may lead to one document.
}

// Read returns the comments on document, the oldest first.
func (s *Store) Read(document string) ([]Comment, error) {
	path, _, err := s.locate(document, false)
	if err != nil {
		return nil, err
	}

	return readComments(path)
}

// Change replaces the comments on document with what edit makes of them, and returns
// those. It never replaces a file that it cannot read.
func (s *Store) Change(document string, edit func([]Comment) ([]Comment, error)) ([]Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path, name, err := s.locate(document, true)
	if err != nil {
		return nil, err
	}

	comments, err := readComments(path)
	if err != nil {
		return nil, err
	}

	comments, err = edit(comments)
	if err != nil {
		return nil, err
	}

	return comments, writeComments(path, commentFile{
		Version:  commentFileVersion,
		Document: name,
		Comments: comments,
	})
}

// locate returns the path of the file with the comments on the document at
// documentPath, and the name the file gives that document. Without prepare it creates
// nothing.
func (s *Store) locate(documentPath string, prepare bool) (path, name string, err error) {
	documentPath = realpath.Resolve(documentPath)
	repository := document.RepositoryRoot(documentPath)
	if repository == "" {
		return filepath.Join(s.StateHome, "margin", documentPath+".json"), documentPath, nil
	}

	name, err = filepath.Rel(repository, documentPath)
	if err != nil {
		return "", "", err
	}

	var folder string
	if prepare {
		folder, err = agentStore("dir", "--workspace", repository, "margin")
	} else {
		folder, err = agentStore("root", "--workspace", repository)
		folder = filepath.Join(folder, ".agent", "margin")
	}

	return filepath.Join(folder, name+".json"), name, err
}

// agentStore returns the path that agent-store prints for args.
func agentStore(args ...string) (string, error) {
	output, err := exec.Command("agent-store", args...).Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return "", fmt.Errorf("agent-store %s failed: %s", args[0], bytes.TrimSpace(exit.Stderr))
	}

	return strings.TrimSuffix(string(output), "\n"), err
}

// readComments returns the comments in the file at path, or none when there is no
// file.
func readComments(path string) ([]Comment, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Comment{}, nil
	}
	if err != nil {
		return nil, err
	}

	comments, err := parseComments(content)
	if err != nil {
		return nil, fmt.Errorf("%s is not a margin comment file: %w", path, err)
	}

	return comments, nil
}

func parseComments(content []byte) ([]Comment, error) {
	var file commentFile
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, err
	}

	if file.Version != commentFileVersion {
		return nil, fmt.Errorf("version %d is not %d", file.Version, commentFileVersion)
	}

	if file.Comments == nil {
		return nil, errors.New("it has no list of comments")
	}

	for _, c := range file.Comments {
		if err := c.Status.check(); err != nil {
			return nil, fmt.Errorf("comment %q: %w", c.ID, err)
		}
	}

	return file.Comments, nil
}

// writeComments replaces the file at path as a whole, so that a reader never sees a
// part of it.
func writeComments(path string, file commentFile) error {
	var content bytes.Buffer
	encoder := json.NewEncoder(&content)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(file); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }() // It is gone once renamed.

	_, err = temporary.Write(content.Bytes())
	if err := errors.Join(err, temporary.Close()); err != nil {
		return err
	}

	return os.Rename(temporary.Name(), path)
}

// Change is a change to a document's comments, as page.js sends it.
type Change struct {
	Action  string `json:"action"`
	ID      string `json:"id"`
	Status  Status `json:"status"`
	Comment Draft  `json:"comment"`
}

// Draft is a new comment.
type Draft struct {
	Passage
	Body string `json:"body"`
}

const (
	changeAdd    = "add"
	changeStatus = "set-status"
	changeDelete = "delete"
)

// ParseChange returns the change that the JSON in content asks for, once it
// has all that the change needs.
func ParseChange(content []byte) (Change, error) {
	var c Change
	if err := json.Unmarshal(content, &c); err != nil {
		return Change{}, err
	}

	switch c.Action {
	case changeAdd:
		if strings.TrimSpace(c.Comment.Quote) == "" || strings.TrimSpace(c.Comment.Body) == "" {
			return Change{}, errors.New("a comment needs a quoted passage and a body")
		}

		return c, nil
	case changeStatus:
		return c, c.Status.check()
	case changeDelete:
		return c, nil
	default:
		return Change{}, fmt.Errorf("unknown action %q", c.Action)
	}
}

// ErrNoComment is that a comment to change is gone, such as after a change in
// another window.
var ErrNoComment = errors.New("no such comment")

// Apply returns comments with the change made to them. It may reuse their memory.
func (c Change) Apply(comments []Comment) ([]Comment, error) {
	if c.Action == changeAdd {
		return append(comments, Comment{
			ID:      rand.Text(),
			Created: time.Now().UTC().Format("2006-01-02T15:04:05-07:00"),
			Passage: c.Comment.Passage,
			Body:    c.Comment.Body,
			Status:  StatusOpen,
		}), nil
	}

	i := slices.IndexFunc(comments, func(existing Comment) bool { return existing.ID == c.ID })
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoComment, c.ID)
	}

	if c.Action == changeDelete {
		return slices.Delete(comments, i, i+1), nil
	}

	comments[i].Status = c.Status

	return comments, nil
}
