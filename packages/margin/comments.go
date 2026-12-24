package main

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
)

// comment is one comment on a document.
type comment struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	passage
	Body   string `json:"body"`
	Status status `json:"status"`
}

// status is whether a comment is still to be dealt with.
type status string

const (
	statusOpen     status = "open"
	statusResolved status = "resolved"
)

func (s status) check() error {
	if s != statusOpen && s != statusResolved {
		return fmt.Errorf("status %q is neither open nor resolved", s)
	}

	return nil
}

// commentFile is what margin keeps for a document that has or had comments. Its
// format is README.md's.
type commentFile struct {
	Version  int       `json:"version"`
	Document string    `json:"document"`
	Comments []comment `json:"comments"`
}

const commentFileVersion = 1

// commentStore keeps the comments on each document in a file of their own: in a
// repository's ignored .agent/margin, which all its worktrees and workspaces share,
// and else in the folder margin of stateHome.
type commentStore struct {
	stateHome string
	mu        sync.Mutex // Several links may lead to one document.
}

// read returns the comments on document, the oldest first.
func (s *commentStore) read(document string) ([]comment, error) {
	path, _, err := s.locate(document, false)
	if err != nil {
		return nil, err
	}

	return readComments(path)
}

// change replaces the comments on document with what edit makes of them, and returns
// those. It never replaces a file that it cannot read.
func (s *commentStore) change(document string, edit func([]comment) ([]comment, error)) ([]comment, error) {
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

// locate returns the path of the file with the comments on document, and the name
// the file gives the document. Without prepare it creates nothing.
func (s *commentStore) locate(document string, prepare bool) (path, name string, err error) {
	document = realpath.Resolve(document)
	repository := repositoryRoot(document)
	if repository == "" {
		return filepath.Join(s.stateHome, "margin", document+".json"), document, nil
	}

	name, err = filepath.Rel(repository, document)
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
func readComments(path string) ([]comment, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []comment{}, nil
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

func parseComments(content []byte) ([]comment, error) {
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

// commentChange is a change to a document's comments, as page.js sends it.
type commentChange struct {
	Action  string       `json:"action"`
	ID      string       `json:"id"`
	Status  status       `json:"status"`
	Comment commentDraft `json:"comment"`
}

// commentDraft is a new comment.
type commentDraft struct {
	passage
	Body string `json:"body"`
}

const (
	changeAdd    = "add"
	changeStatus = "set-status"
	changeDelete = "delete"
)

// parseCommentChange returns the change that the JSON in content asks for, once it
// has all that the change needs.
func parseCommentChange(content []byte) (commentChange, error) {
	var c commentChange
	if err := json.Unmarshal(content, &c); err != nil {
		return commentChange{}, err
	}

	switch c.Action {
	case changeAdd:
		if strings.TrimSpace(c.Comment.Quote) == "" || strings.TrimSpace(c.Comment.Body) == "" {
			return commentChange{}, errors.New("a comment needs a quoted passage and a body")
		}

		return c, nil
	case changeStatus:
		return c, c.Status.check()
	case changeDelete:
		return c, nil
	default:
		return commentChange{}, fmt.Errorf("unknown action %q", c.Action)
	}
}

// errNoComment is that a comment to change is gone, such as after a change in
// another window.
var errNoComment = errors.New("no such comment")

// apply returns comments with the change made to them. It may reuse their memory.
func (c commentChange) apply(comments []comment) ([]comment, error) {
	if c.Action == changeAdd {
		return append(comments, comment{
			ID:      rand.Text(),
			Created: time.Now().UTC().Format("2006-01-02T15:04:05-07:00"),
			passage: c.Comment.passage,
			Body:    c.Comment.Body,
			Status:  statusOpen,
		}), nil
	}

	i := slices.IndexFunc(comments, func(existing comment) bool { return existing.ID == c.ID })
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", errNoComment, c.ID)
	}

	if c.Action == changeDelete {
		return slices.Delete(comments, i, i+1), nil
	}

	comments[i].Status = c.Status

	return comments, nil
}
