package registry_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func fileWith(t *testing.T, content string) registry.File {
	t.Helper()

	path := filepath.Join(t.TempDir(), "repositories.json")
	clitest.WriteFile(t, path, content)

	return registry.File(path)
}

func contentOf(t *testing.T, f registry.File) string {
	t.Helper()

	content, err := os.ReadFile(string(f))
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func TestRepositories(t *testing.T) {
	t.Setenv("HOME", "/home/me")

	for content, want := range map[string][]worktree.Repository{
		`{}`:                   nil,
		`{"repositories": {}}`: nil,
		`{"repositories": {"z": {"path": "~/z"}, "a": {"path": "/gone/a", "note": [1]}}, "more": {"path": 1}}`: {
			{Name: "z", Checkout: "/home/me/z"}, {Name: "a", Checkout: "/gone/a"},
		},
	} {
		if got, err := fileWith(t, content).Repositories(); !slices.Equal(got, want) || err != nil {
			t.Errorf("%s: got %+v, %v; want %+v", content, got, err, want)
		}
	}

	missing := registry.File(filepath.Join(t.TempDir(), "missing", "repositories.json"))
	if got, err := missing.Repositories(); len(got) != 0 || err != nil {
		t.Errorf("a missing file: got %+v, %v", got, err)
	}
	if got, err := registry.File(t.TempDir()).Repositories(); err == nil {
		t.Errorf("a folder: got %+v", got)
	}
}

func TestAnInvalidFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}

	for content, want := range map[string]string{
		``:                     "line 1 is no valid JSON: unexpected EOF",
		"{\n\n  a: 1}":         "line 3 is no valid JSON: invalid character 'a' at start of string",
		"{} {}":                "line 1 is no valid JSON: invalid character '{' after top-level value",
		"{\"a\": \"\xff\"}":    "line 1 is no valid JSON: invalid UTF-8",
		`[]`:                   "it must be a JSON object",
		`{"repositories": []}`: `"repositories": it must be a JSON object`,
		"{\"repositories\": {\n\"a\": {\"path\": \"/a\"},\n\"a\": {\"path\": \"/b\"}}}":    "line 3 is no valid JSON: duplicate object member name",
		`{"repositories": {"a": {"path": "/a", "path": "/b"}}}`:                            "line 1 is no valid JSON: duplicate object member name",
		`{"repositories": {"a/b": {"path": "/a"}}}`:                                        `repository name "a/b" must be one path component that does not start with -`,
		`{"repositories": {"a": "/a"}}`:                                                    `repository "a" must be an object with a string "path"`,
		`{"repositories": {"a": null}}`:                                                    `repository "a" must be an object with a string "path"`,
		`{"repositories": {"a": {"path": 1}}}`:                                             `repository "a" must be an object with a string "path"`,
		`{"repositories": {"a": {"Path": "/a"}}}`:                                          `repository "a" must be an object with a string "path"`,
		`{"repositories": {"a": {"path": "~you/a"}}}`:                                      `repository "a": "~you" is not a home directory; only ~ is, your own`,
		fmt.Sprintf(`{"repositories": {"a": {"path": %q}, "b": {"path": %q}}}`, dir, link): `repositories "a" and "b" name the same folder, `,
	} {
		f := fileWith(t, content)
		_, err := f.Repositories()
		if err == nil || !strings.HasPrefix(err.Error(), "the registry "+string(f)+" is invalid: "+want) {
			t.Errorf("%s: got %v; want %s", content, err, want)
		}

		called := false
		if err := f.Edit(func(*registry.Registry) error { called = true; return nil }); err == nil || called {
			t.Errorf("%s: got an edit with %v", content, err)
		}
		if got := contentOf(t, f); got != content {
			t.Errorf("%s: got %s", content, got)
		}
	}
}

func TestEditKeepsTheRest(t *testing.T) {
	t.Setenv("HOME", "/home/me")

	const before = `{"version": 1.50, "repositories": {
		"z": {"note": "é\u00e9<", "path": "/z", "big": 12345678901234567890},
		"a": {"path": "/a"}, "m": {"path": "/m"}
	}, "last": [{}, []]}`
	const after = `{
  "version": 1.50,
  "repositories": {
    "y": {
      "note": "éé<",
      "path": "~/moved",
      "big": 12345678901234567890
    },
    "m": {
      "path": "/m"
    },
    "a": {
      "path": "/home/me2"
    }
  },
  "last": [
    {},
    []
  ]
}
`

	f := fileWith(t, before)
	err := f.Edit(func(r *registry.Registry) error {
		return errors.Join(r.Set("z", "/home/me/moved"), r.Remove("a"), r.Set("a", "/home/me2"), r.Rename("z", "y"))
	})
	if got := contentOf(t, f); got != after || err != nil {
		t.Errorf("got %s, %v; want %s", got, err, after)
	}

	fresh := registry.File(filepath.Join(t.TempDir(), "new", "repositories.json"))
	err = fresh.Edit(func(r *registry.Registry) error { return r.Set("a", "/a") })
	if got, want := contentOf(t, fresh), "{\n  \"repositories\": {\n    \"a\": {\n      \"path\": \"/a\"\n    }\n  }\n}\n"; got != want || err != nil {
		t.Errorf("a missing file: got %s, %v; want %s", got, err, want)
	}
}

func TestEditKeepsTheRules(t *testing.T) {
	t.Parallel()

	const content = `{"repositories": {"a": {"path": "/a"}, "b": {"path": "/b"}}}`
	f := fileWith(t, content)
	failure := errors.New("no")
	for name, tt := range map[string]struct {
		change func(*registry.Registry) error
		want   string
	}{
		"a name with a slash":   {func(r *registry.Registry) error { return r.Set("c/d", "/c") }, `repository name "c/d" must be one path component that does not start with -`},
		"a registered folder":   {func(r *registry.Registry) error { return r.Set("c", "/a") }, `repositories "a" and "c" name the same folder, /a`},
		"a rename to an option": {func(r *registry.Registry) error { return r.Rename("a", "-c") }, `repository name "-c" must be one path component that does not start with -`},
		"a rename to another":   {func(r *registry.Registry) error { return r.Rename("a", "b") }, "a repository is already registered as b"},
		"a rename of none":      {func(r *registry.Registry) error { return r.Rename("c", "d") }, "no repository is registered as c"},
		"a later failure":       {func(r *registry.Registry) error { return errors.Join(r.Remove("a"), failure) }, "no"},
	} {
		if err := f.Edit(tt.change); err == nil || err.Error() != tt.want {
			t.Errorf("%s: got %v; want %s", name, err, tt.want)
		}
	}
	if got := contentOf(t, f); got != content {
		t.Errorf("got %s", got)
	}

	err := f.Edit(func(r *registry.Registry) error {
		if err := r.Set("c", "/a"); err == nil {
			t.Error("a registered folder: got no error")
		}
		if got := r.Repositories(); len(got) != 2 {
			t.Errorf("after a change that failed: got %+v", got)
		}

		return nil
	})
	if got := contentOf(t, f); got != content || err != nil {
		t.Errorf("without a change: got %s, %v", got, err)
	}
}

func TestEditWritesThroughALink(t *testing.T) {
	t.Parallel()

	there := fileWith(t, `{}`)
	gone := registry.File(filepath.Join(t.TempDir(), "new", "repositories.json"))
	folder := t.TempDir()
	if err := os.Symlink("later/config/", filepath.Join(folder, "link")); err != nil {
		t.Fatal(err)
	}
	behind := registry.File(filepath.Join(folder, "link", "worktrees", "repositories.json"))
	for _, target := range []registry.File{there, gone, behind} {
		// The first link is relative, and leads to one in another folder.
		dir := t.TempDir()
		link := filepath.Join(dir, "repositories.json")
		for path, to := range map[string]string{
			link:                                  "links/second",
			filepath.Join(dir, "links", "second"): string(target),
		} {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, path); err != nil {
				t.Fatal(err)
			}
		}

		if err := registry.File(link).Edit(func(r *registry.Registry) error { return r.Set("a", "/a") }); err != nil {
			t.Fatal(err)
		}
		if got, err := target.Repositories(); len(got) != 1 || err != nil {
			t.Errorf("got %+v, %v", got, err)
		}
		if got := filesIn(t, dir); !slices.Equal(got, []string{"links", "repositories.json"}) {
			t.Errorf("got the files %q next to the link", got)
		}
		if _, err := os.Readlink(link); err != nil {
			t.Error(err)
		}
		if got, want := filesIn(t, filepath.Dir(string(target))), []string{"repositories.json", "repositories.json.lock"}; !slices.Equal(got, want) {
			t.Errorf("got the files %q; want %q", got, want)
		}
	}

	if got := filesIn(t, filepath.Join(folder, "later", "config")); !slices.Equal(got, []string{"worktrees"}) {
		t.Errorf("got the files %q in the folder of a link", got)
	}

	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatal(err)
	}
	if err := registry.File(loop).Edit(func(r *registry.Registry) error { return r.Set("a", "/a") }); err == nil {
		t.Error("a link to itself: got no error")
	}
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}

	return names
}

func TestEditsDoNotLoseEachOther(t *testing.T) {
	t.Parallel()

	f := fileWith(t, `{}`)
	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() {
			name := fmt.Sprintf("r%d", i)
			if err := f.Edit(func(r *registry.Registry) error { return r.Set(name, "/"+name) }); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()

	if got, err := f.Repositories(); len(got) != 20 || err != nil {
		t.Errorf("got %d repositories, %v", len(got), err)
	}
}
