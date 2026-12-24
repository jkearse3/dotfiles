package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// addition is the change that adds a comment with body.
func addition(body string) commentChange {
	return commentChange{
		Action: changeAdd,
		Comment: commentDraft{
			passage: passage{Quote: "the plan"},
			Body:    body,
		},
	}
}

// bodies returns the text of each comment.
func bodies(comments []comment) []string {
	texts := []string{}
	for _, c := range comments {
		texts = append(texts, c.Body)
	}

	return texts
}

func TestCommentsInARepository(t *testing.T) {
	t.Parallel()

	repository := filepath.Join(t.TempDir(), "repository")
	gittest.Init(t, repository)
	clitest.WriteFile(t, filepath.Join(repository, "docs", "plan.md"), "This is the plan.\n")
	gittest.Run(t, repository, "add", ".")
	gittest.Run(t, repository, "commit", "-q", "-m", "plan")
	worktree := filepath.Join(t.TempDir(), "worktree")
	gittest.Run(t, repository, "worktree", "add", "-q", worktree)

	store := commentStore{stateHome: t.TempDir()}
	document := filepath.Join(repository, "docs", "plan.md")
	if comments, err := store.read(document); err != nil || comments == nil || len(comments) != 0 {
		t.Errorf("before the first: got %#v, %v; want an empty list", comments, err)
	}
	if _, err := os.Stat(filepath.Join(repository, ".agent")); err == nil {
		t.Error("reading created the store")
	}

	if _, err := store.change(filepath.Join(worktree, "docs", "plan.md"), addition("Which plan?").apply); err != nil {
		t.Fatal(err)
	}

	comments, err := store.read(document)
	if err != nil || fmt.Sprint(bodies(comments)) != "[Which plan?]" {
		t.Errorf("after a comment in another worktree: got %+v, %v", comments, err)
	}
	if _, err := os.Stat(filepath.Join(repository, ".agent", "margin", "docs", "plan.md.json")); err != nil {
		t.Error(err)
	}
	for _, checkout := range []string{repository, worktree} {
		if changes := gittest.Run(t, checkout, "status", "--porcelain"); changes != "" {
			t.Errorf("git sees the store: %s", changes)
		}
	}
}

func TestCommentsOutsideARepository(t *testing.T) {
	t.Parallel()

	store := commentStore{stateHome: t.TempDir()}
	folder := t.TempDir()
	document := filepath.Join(folder, "note.md")
	clitest.WriteFile(t, document, "the plan\n")
	link := filepath.Join(folder, "link.md")
	if err := os.Symlink(document, link); err != nil {
		t.Fatal(err)
	}

	if _, err := store.change(link, addition("Which plan?").apply); err != nil {
		t.Fatal(err)
	}

	comments, err := readComments(filepath.Join(store.stateHome, "margin", document+".json"))
	if err != nil || len(comments) != 1 {
		t.Errorf("got %+v, %v", comments, err)
	}
}

// The files outlive this version of the program, and people and agents read them.
func TestCommentFileKeepsItsFormat(t *testing.T) {
	t.Parallel()

	store := commentStore{stateHome: t.TempDir()}
	document := filepath.Join(t.TempDir(), "plan.md")
	path := filepath.Join(store.stateHome, "margin", document+".json")
	file := `{
  "version": 1,
  "document": "` + document + `",
  "comments": [
    {
      "id": "3f9c0a1b2d4e",
      "created": "2026-12-08T09:30:00+00:00",
      "quote": "a <b> & “c”",
      "prefix": "before ",
      "suffix": "\nafter",
      "line_hint": 12,
      "body": "Why?",
      "status": "open"
    },
    {
      "id": "aaaaaaaaaaaa",
      "created": "2026-12-08T09:31:00+00:00",
      "quote": "d",
      "prefix": "",
      "suffix": "",
      "line_hint": null,
      "body": "This too.",
      "status": "resolved"
    }
  ]
}
`
	clitest.WriteFile(t, path, file)

	reopen := commentChange{
		Action: changeStatus,
		ID:     "aaaaaaaaaaaa",
		Status: statusOpen,
	}
	if _, err := store.change(document, reopen.apply); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(file, "resolved", "open", 1); string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	left, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(left) != 1 {
		t.Errorf("got %v, %v; want only the file itself", left, err)
	}
}

func TestCommentFilesItCannotReadStay(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{
		"not JSON":          "{ not json",
		"a later version":   `{"version": 2, "comments": []}`,
		"no comments":       `{"version": 1}`,
		"an unknown status": `{"version": 1, "comments": [{"id": "a", "status": "done"}]}`,
		"no status":         `{"version": 1, "comments": [{"id": "a"}]}`,
		"a line as text":    `{"version": 1, "comments": [{"id": "a", "status": "open", "line_hint": "3"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := commentStore{stateHome: t.TempDir()}
			document := filepath.Join(t.TempDir(), "plan.md")
			path := filepath.Join(store.stateHome, "margin", document+".json")
			clitest.WriteFile(t, path, content)

			_, readError := store.read(document)
			_, changeError := store.change(document, addition("Why?").apply)
			for _, err := range []error{readError, changeError} {
				if err == nil || !strings.HasPrefix(err.Error(), path+" is not a margin comment file: ") {
					t.Errorf("got the error %v", err)
				}
			}

			if got, err := os.ReadFile(path); err != nil || string(got) != content {
				t.Errorf("the file became %s, %v", got, err)
			}
		})
	}
}

func TestCommentsAtTheSameTimeLoseNothing(t *testing.T) {
	t.Parallel()

	store := commentStore{stateHome: t.TempDir()}
	document := filepath.Join(t.TempDir(), "plan.md")

	var writers sync.WaitGroup
	for i := range 20 {
		writers.Go(func() {
			if _, err := store.change(document, addition(fmt.Sprint(i)).apply); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()

	comments, err := store.read(document)
	ids := map[string]bool{}
	for _, c := range comments {
		ids[c.ID] = true
	}
	if err != nil || len(comments) != 20 || len(ids) != 20 {
		t.Errorf("got %d comments with %d IDs, %v; want 20", len(comments), len(ids), err)
	}
}

func TestCommentsReportAFailingAgentStore(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "agent-store", "echo 'it broke' >&2; exit 1"))
	repository := filepath.Join(t.TempDir(), "repository")
	gittest.Init(t, repository)
	store := commentStore{stateHome: t.TempDir()}

	_, err := store.read(filepath.Join(repository, "plan.md"))
	if err == nil || err.Error() != "agent-store root failed: it broke" {
		t.Errorf("got the error %v", err)
	}
}

func TestParseCommentChange(t *testing.T) {
	t.Parallel()

	for _, content := range []string{
		`{"action": "add", "comment": {"quote": "a", "prefix": "", "suffix": "", "line_hint": null, "body": "b"}}`,
		`{"action": "add", "comment": {"quote": "a", "line_hint": 3, "body": "b"}}`,
		`{"action": "set-status", "id": "a", "status": "resolved"}`,
		`{"action": "delete", "id": "a"}`,
	} {
		if _, err := parseCommentChange([]byte(content)); err != nil {
			t.Errorf("%s: %v", content, err)
		}
	}

	for _, content := range []string{
		`{"action": "add", "comment": {"quote": "a", "body": " \n"}}`,
		`{"action": "add", "comment": {"quote": " ", "body": "b"}}`,
		`{"action": "add", "comment": {"quote": "a", "line_hint": "3", "body": "b"}}`,
		`{"action": "add"}`,
		`{"action": "set-status", "id": "a", "status": "done"}`,
		`{"action": "set-status", "id": "a"}`,
		`{"action": "rename"}`,
		`["add"]`,
		`{`,
	} {
		if c, err := parseCommentChange([]byte(content)); err == nil {
			t.Errorf("%s: got %+v; want an error", content, c)
		}
	}
}

func TestApplyCommentChange(t *testing.T) {
	t.Parallel()

	comments := func() []comment {
		return []comment{
			{ID: "a", Body: "one", Status: statusOpen},
			{ID: "b", Body: "two", Status: statusOpen},
		}
	}

	for _, tt := range []struct {
		change commentChange
		want   string
	}{
		{commentChange{Action: changeStatus, ID: "b", Status: statusResolved}, "[{a one open} {b two resolved}]"},
		{commentChange{Action: changeDelete, ID: "a"}, "[{b two open}]"},
	} {
		changed, err := tt.change.apply(comments())
		if err != nil {
			t.Errorf("%+v: %v", tt.change, err)
		}

		var got []string
		for _, c := range changed {
			got = append(got, fmt.Sprintf("{%s %s %s}", c.ID, c.Body, c.Status))
		}
		if fmt.Sprint(got) != tt.want {
			t.Errorf("%+v: got %v; want %s", tt.change, got, tt.want)
		}

		tt.change.ID = "gone"
		if _, err := tt.change.apply(comments()); !errors.Is(err, errNoComment) {
			t.Errorf("%+v: got the error %v", tt.change, err)
		}
	}

	added, err := addition("three").apply(comments())
	if err != nil || len(added) != 3 {
		t.Fatalf("got %+v, %v", added, err)
	}
	if c := added[2]; c.ID == "" || c.Created == "" || c.Quote != "the plan" || c.Body != "three" || c.Status != statusOpen {
		t.Errorf("got %+v", c)
	}
}
