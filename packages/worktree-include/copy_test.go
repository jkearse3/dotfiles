package main

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// newRoots returns two empty directories to copy between.
func newRoots(t *testing.T) (srcRoot, dstRoot string) {
	t.Helper()

	temp := t.TempDir()
	srcRoot, dstRoot = filepath.Join(temp, "src"), filepath.Join(temp, "dst")
	mkdir(t, srcRoot)
	mkdir(t, dstRoot)

	return srcRoot, dstRoot
}

func symlink(t *testing.T, target, path string) {
	t.Helper()

	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()

	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// link returns the function that creates a symlink to target.
func link(target string) func(t *testing.T, path string) {
	return func(t *testing.T, path string) {
		t.Helper()

		symlink(t, target, path)
	}
}

// file returns the function that writes a file with content.
func file(content string) func(t *testing.T, path string) {
	return func(t *testing.T, path string) {
		t.Helper()

		clitest.WriteFile(t, path, content)
	}
}

// lock leaves path only the permissions of mode until the test ends. Root ignores
// permissions, so the test is skipped for it.
func lock(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}

	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
}

func TestCopyKeepsTheModeAndModificationTime(t *testing.T) {
	t.Parallel()

	srcRoot, dstRoot := newRoots(t)
	modified := time.Unix(981_173_106, 0)

	for path, mode := range map[string]os.FileMode{"secret": 0o600, "sub/dir/script": 0o755} {
		src := filepath.Join(srcRoot, path)
		clitest.WriteFile(t, src, "content\n")
		if err := errors.Join(os.Chmod(src, mode), os.Chtimes(src, modified, modified)); err != nil {
			t.Fatal(err)
		}

		if outcome, err := copyIncludedFile(srcRoot, dstRoot, path, false); err != nil || outcome != copied {
			t.Fatalf("copying %s: got %q, %v", path, outcome, err)
		}

		dst := filepath.Join(dstRoot, path)
		content, err := os.ReadFile(dst)
		if err != nil || string(content) != "content\n" {
			t.Errorf("%s holds %q, %v", path, content, err)
		}

		info, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != mode || !info.ModTime().Equal(modified) {
			t.Errorf("%s has mode %v and time %v; want %v and %v", path, info.Mode(), info.ModTime(), mode, modified)
		}
	}
}

func TestCopyKeepsASymlink(t *testing.T) {
	t.Parallel()

	srcRoot, dstRoot := newRoots(t)
	symlink(t, "missing", filepath.Join(srcRoot, "link"))

	for _, want := range []copyOutcome{copied, unchanged} {
		if outcome, err := copyIncludedFile(srcRoot, dstRoot, "link", false); err != nil || outcome != want {
			t.Errorf("got %q, %v; want %q", outcome, err, want)
		}
	}

	if target, err := os.Readlink(filepath.Join(dstRoot, "link")); err != nil || target != "missing" {
		t.Errorf("the copy points to %q, %v", target, err)
	}
}

func TestCopyRefusesADirectoryItCannotCreate(t *testing.T) {
	t.Parallel()

	const notADir = "cannot create DIR: DIR is not a directory"

	for name, tt := range map[string]struct {
		block func(t *testing.T, dir string)
		want  string // DIR stands for the directory.
	}{
		"a file":          {file(""), notADir},
		"a dangling link": {link("missing"), notADir},
		"a link that leaves the worktree": {
			link(t.TempDir()),
			"refusing to write outside the destination worktree: DIR",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srcRoot, dstRoot := newRoots(t)
			clitest.WriteFile(t, filepath.Join(srcRoot, "dir/file"), "content\n")
			dir := filepath.Join(dstRoot, "dir")
			tt.block(t, dir)
			want := strings.ReplaceAll(tt.want, "DIR", dir)

			for _, dryRun := range []bool{true, false} {
				if _, err := copyIncludedFile(srcRoot, dstRoot, "dir/file", dryRun); err == nil || err.Error() != want {
					t.Errorf("dryRun %t: got %v; want %s", dryRun, err, want)
				}
			}

			if _, err := os.Stat(filepath.Join(dir, "file")); err == nil {
				t.Error("the file was copied")
			}
		})
	}
}

func TestFailedCopyChangesNothing(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		locked   string
		mode     os.FileMode
		existing map[string]string // The files already in the destination's directory.
	}{
		"unreadable source": {
			locked: "src/dir/file",
		},
		"unreadable source to compare": {
			locked:   "src/dir/file",
			existing: map[string]string{"file": "another\n"},
		},
		"unwritable destination": {
			locked: "dst/dir",
			mode:   0o555,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srcRoot, dstRoot := newRoots(t)
			src, dst := filepath.Join(srcRoot, "dir/file"), filepath.Join(dstRoot, "dir/file")
			clitest.WriteFile(t, src, "content\n")
			mkdir(t, filepath.Dir(dst))
			for path, content := range tt.existing {
				clitest.WriteFile(t, filepath.Join(filepath.Dir(dst), path), content)
			}
			lock(t, filepath.Join(filepath.Dir(srcRoot), tt.locked), tt.mode)

			_, err := copyIncludedFile(srcRoot, dstRoot, "dir/file", false)
			if !errors.Is(err, fs.ErrPermission) || !strings.HasPrefix(err.Error(), "could not copy "+src+" to "+dst+": ") {
				t.Errorf("got %v", err)
			}

			left := map[string]string{}
			entries, err := os.ReadDir(filepath.Dir(dst))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				content, _ := os.ReadFile(filepath.Join(filepath.Dir(dst), entry.Name()))
				left[entry.Name()] = string(content)
			}
			if !maps.Equal(left, tt.existing) {
				t.Errorf("the directory holds %q; want %q", left, tt.existing)
			}
		})
	}
}

func TestIsSameContent(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 200_000)

	for name, tt := range map[string]struct {
		a, b func(t *testing.T, path string)
		want bool
	}{
		"same bytes":            {file(long), file(long), true},
		"same size":             {file("1"), file("2"), false},
		"another size":          {file("1"), file("12"), false},
		"another end":           {file(long + "1"), file(long + "2"), false},
		"both empty":            {file(""), file(""), true},
		"same target":           {link("one"), link("one"), true},
		"another target":        {link("one"), link("two"), false},
		"a link and its target": {link("b"), file("1"), false},
		"directories":           {mkdir, mkdir, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			temp := t.TempDir()
			a, b := filepath.Join(temp, "a"), filepath.Join(temp, "b")
			tt.a(t, a)
			tt.b(t, b)

			if got, err := isSameContent(a, b); err != nil || got != tt.want {
				t.Errorf("got %t, %v; want %t", got, err, tt.want)
			}
		})
	}
}
