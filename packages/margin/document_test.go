package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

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
		if got := repositoryRoot(filepath.Join(dir, path)); got != filepath.Join(dir, want) {
			t.Errorf("%s: got %q; want %s", path, got, want)
		}
	}

	if got := repositoryRoot(filepath.Join(dir, "none", "a.md")); got != "" {
		t.Errorf("outside a repository: got %q", got)
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "folder", "sub", "a.md"), "")
	if err := os.Symlink(filepath.Join(dir, "folder", "sub"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"/link/a.md":        "/folder/sub/a.md",
		"/link/gone.md":     "/folder/sub/gone.md",
		"/link/gone/b.md":   "/folder/sub/gone/b.md",
		"/link/../sub/a.md": "/folder/sub/a.md",
		"/link/../gone.md":  "/folder/gone.md",
		"/link/gone/":       "/folder/sub/gone",
	} {
		if got := resolve(dir + path); got != dir+want {
			t.Errorf("%s: got %s; want %s", path, got, dir+want)
		}
	}
}

func TestRegistry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "repository", ".git"), "")
	inRepository := filepath.Join(dir, "repository", "docs", "a.md")
	alone := filepath.Join(dir, "b.md")

	var r registry
	first := r.register(inRepository)
	second := r.register(alone)
	if first.id != "@1" || second.id != "@2" || first.token == second.token {
		t.Errorf("got %+v and %+v", first, second)
	}
	if first.root != filepath.Join(dir, "repository") || second.root != dir {
		t.Errorf("got the roots %s and %s", first.root, second.root)
	}
	if again := r.register(inRepository); again != first {
		t.Errorf("got %+v; want the same link again", again)
	}
	if list := r.list(); len(list) != 2 || list[0] != second || list[1] != first {
		t.Errorf("got %+v; want the newest first", list)
	}

	if !r.remove(hasID("@2")) || r.remove(hasID("@2")) {
		t.Error("the document was not removed exactly once")
	}
	if _, ok := r.find(hasToken(second.token)); ok {
		t.Error("the old link still works")
	}
	if found, ok := r.find(hasPath(inRepository)); !ok || found != first {
		t.Errorf("got %+v, %t for the document that stays", found, ok)
	}

	if third := r.register(alone); third.id != "@3" || third.token == second.token {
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
		d := document{path: filepath.Join(dir, name)}
		if title, isAvailable := d.title(), d.isAvailable(); title != want.title || isAvailable != want.isAvailable {
			t.Errorf("%s: got %q, %t; want %+v", name, title, isAvailable, want)
		}
	}
}

func TestDocumentURL(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		d    document
		want string
	}{
		{document{path: "/repo/docs/a b?#%é.md", root: "/repo", token: "T"}, "http://localhost:1/T/docs/a%20b%3F%23%25%C3%A9.md"},
		{document{path: "/a.md", root: "/", token: "T"}, "http://localhost:1/T/a.md"},
	} {
		if got := tt.d.url("http://localhost:1"); got != tt.want {
			t.Errorf("got %s; want %s", got, tt.want)
		}
	}
}
