package realpath_test

import (
	"os"
	"path/filepath"
	"testing"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	dir := realpath.Resolve(t.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "folder", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("folder", "sub"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nothing", filepath.Join(dir, "broken")); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"/folder":           "/folder",
		"/link":             "/folder/sub",
		"/link/gone":        "/folder/sub/gone",
		"/link/gone/deeper": "/folder/sub/gone/deeper",
		"/link/../sub":      "/folder/sub",
		"/link/../gone":     "/folder/gone",
		"/link/gone/":       "/folder/sub/gone",
		"/gone//":           "/gone",
		"/broken":           "/broken",
	} {
		if got := realpath.Resolve(dir + path); got != dir+want {
			t.Errorf("%s: got %s; want %s", path, got, dir+want)
		}
	}

	for _, path := range []string{"/", "gone"} {
		if got := realpath.Resolve(path); got != path {
			t.Errorf("%q: got %q", path, got)
		}
	}
}

func TestGetwd(t *testing.T) {
	dir := realpath.Resolve(t.TempDir())
	link := filepath.Join(dir, "link")
	work := filepath.Join(dir, "Work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(work, link); err != nil {
		t.Fatal(err)
	}

	t.Chdir(work)
	for _, path := range []string{work, link, filepath.Join(dir, "work")} {
		if _, err := os.Stat(path); err != nil {
			t.Logf("this file system finds nothing by the name %s", path)
			continue
		}

		t.Chdir(path) // This sets $PWD to path too.
		if got, err := realpath.Getwd(); got != work || err != nil {
			t.Errorf("in %s: got %s, %v; want %s", path, got, err, work)
		}
	}

	if err := os.Rename(work, work+".old"); err != nil {
		t.Fatal(err)
	}
	if got, err := realpath.Getwd(); got != work+".old" || err != nil {
		t.Errorf("in a renamed directory: got %s, %v", got, err)
	}

	if err := os.Remove(work + ".old"); err != nil {
		t.Fatal(err)
	}
	if got, err := realpath.Getwd(); err == nil {
		t.Errorf("in a removed directory: got %s", got)
	}
	if err := os.Mkdir(work+".old", 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := realpath.Getwd(); err == nil {
		t.Errorf("in a replaced directory: got %s", got)
	}
}
