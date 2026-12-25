package document

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestRepositoryRoot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for _, path := range []string{"jj/.jj/repo/store", "jj/docs/a.md", "git/.git/HEAD", "git/worktree/.git", "git/worktree/a.md", "none/.jj", "none/a.md"} {
		clitest.WriteFile(t, filepath.Join(dir, path), "")
	}

	for path, want := range map[string]string{
		"jj/docs/a.md":      "jj",
		"git/gone/a.md":     "git",
		"git/worktree/a.md": "git/worktree", // A linked worktree has a file .git.
	} {
		if got := RepositoryRoot(filepath.Join(dir, path)); got != filepath.Join(dir, want) {
			t.Errorf("%s: got %q; want %s", path, got, want)
		}
	}

	if got := RepositoryRoot(filepath.Join(dir, "none", "a.md")); got != "" {
		t.Errorf("outside a repository: got %q", got)
	}
}

func TestRegistry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "repository", ".git"), "")
	inRepository := filepath.Join(dir, "repository", "docs", "a.md")
	alone := filepath.Join(dir, "b.md")

	var r Registry
	first := r.Register(inRepository)
	second := r.Register(alone)
	if first.ID != "@1" || second.ID != "@2" || first.Token == second.Token {
		t.Errorf("got %+v and %+v", first, second)
	}
	if first.Root != filepath.Join(dir, "repository") || second.Root != dir {
		t.Errorf("got the roots %s and %s", first.Root, second.Root)
	}
	if again := r.Register(inRepository); again != first {
		t.Errorf("got %+v; want the same link again", again)
	}
	if list := r.List(); len(list) != 2 || list[0] != second || list[1] != first {
		t.Errorf("got %+v; want the newest first", list)
	}

	if !r.Remove(HasID("@2")) || r.Remove(HasID("@2")) {
		t.Error("the document was not removed exactly once")
	}
	if _, ok := r.Find(HasToken(second.Token)); ok {
		t.Error("the old link still works")
	}
	if found, ok := r.Find(HasPath(inRepository)); !ok || found != first {
		t.Errorf("got %+v, %t for the document that stays", found, ok)
	}

	if third := r.Register(alone); third.ID != "@3" || third.Token == second.Token {
		t.Errorf("got %+v; want a new ID and link", third)
	}
}

func TestDocumentTitle(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, content := range map[string]string{
		"level.md":    "text\n\n### Third *level*\n",
		"text.md":     "text\n",
		"heading.txt": "# Heading\n",
		"other.md":    "# Other\n",
	} {
		clitest.WriteFile(t, filepath.Join(dir, name), content)
	}
	if err := os.Symlink(filepath.Join(dir, "other.md"), filepath.Join(dir, "replaced.md")); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]struct {
		title       string
		isAvailable bool
	}{
		"level.md":    {"Third *level*", true},
		"text.md":     {"text.md", true},
		"heading.txt": {"heading.txt", true},
		"gone.md":     {"gone.md", false},
		"replaced.md": {"replaced.md", false},
	} {
		d := Document{Path: filepath.Join(dir, name)}
		if title, isAvailable := d.Title(), d.IsAvailable(); title != want.title || isAvailable != want.isAvailable {
			t.Errorf("%s: got %q, %t; want %+v", name, title, isAvailable, want)
		}
	}
}

func TestDocumentURL(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		d    Document
		want string
	}{
		{Document{Path: "/repo/docs/a b?#%é.md", Root: "/repo", Token: "T"}, "http://localhost:1/T/docs/a%20b%3F%23%25%C3%A9.md"},
		{Document{Path: "/a.md", Root: "/", Token: "T"}, "http://localhost:1/T/a.md"},
	} {
		if got := tt.d.URL("http://localhost:1"); got != tt.want {
			t.Errorf("got %s; want %s", got, tt.want)
		}
	}
}
