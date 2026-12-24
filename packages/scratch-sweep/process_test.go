package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestParseLsof(t *testing.T) {
	t.Parallel()

	got := parseLsof("p102\nfcwd\nn/work\nftxt\nn/work/target/debug/my app\nftxt\nn/usr/lib/dyld\n" +
		"p103\nfcwd\nnunknown\nf3\nn/work/notes\n" +
		"p104\nftxt\nn/bin/zsh\n")
	want := []process{
		{"102", "working directory", "/work"},
		{"102", "executable", "/work/target/debug/my app"},
		{"102", "executable", "/usr/lib/dyld"},
		{"104", "executable", "/bin/zsh"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestParsePs(t *testing.T) {
	t.Parallel()

	got := parsePs("    1 /sbin/launchd\n  101 /work/target/debug/my app\n  102 ./target/debug/app\n12345 -fish\n  103\n")
	want := []process{
		{"1", "executable", "/sbin/launchd"},
		{"101", "executable", "/work/target/debug/my app"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestLsofFindsThisProcess(t *testing.T) {
	dir := realPath(t.TempDir())
	t.Chdir(dir)

	processes, err := lsof()
	if err != nil {
		t.Fatal(err)
	}

	pid := strconv.Itoa(os.Getpid())
	for _, want := range []process{
		{pid, "working directory", dir},
		{pid, "executable", realPath(executable(t))},
	} {
		if !slices.Contains(processes, want) {
			t.Errorf("%q is not among the %d processes", want, len(processes))
		}
	}
}

func TestListProcesses(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	processes, err := listProcesses()
	if errors.Is(err, fs.ErrPermission) {
		t.Skip("a Nix build may not run ps")
	}
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []process{
		{strconv.Itoa(os.Getpid()), "working directory", realPath(dir)},
		// Only ps lists the processes of another user.
		{"1", "executable", "/sbin/launchd"},
	} {
		if !slices.Contains(processes, want) {
			t.Errorf("%q is not among the %d processes", want, len(processes))
		}
	}

	// ps lists this test by the path it was started with, which has a link.
	if linked := executable(t); linked != realPath(linked) && slices.ContainsFunc(processes, func(p process) bool { return p.path == linked }) {
		t.Errorf("%s is not a real path", linked)
	}
}

// Without one of the lists, a directory in use would look free.
func TestListProcessesNeedsLsof(t *testing.T) {
	t.Setenv("PATH", "")

	if got, err := listProcesses(); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("got %d processes, %v", len(got), err)
	}
}

func executable(t *testing.T) string {
	t.Helper()

	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func TestOutputOf(t *testing.T) {
	t.Parallel()

	for _, script := range []string{"echo listed", "echo listed; exit 1"} {
		if got, err := outputOf("sh", "-c", script); got != "listed\n" || err != nil {
			t.Errorf("%s: got %q, %v", script, got, err)
		}
	}

	if _, err := outputOf("sh", "-c", "exit 1"); err == nil || err.Error() != "sh: exit status 1" {
		t.Errorf("no output: got %v", err)
	}
	if _, err := outputOf("/missing/lsof"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no program: got %v", err)
	}
}

func TestRealPath(t *testing.T) {
	t.Parallel()

	dir := realPath(t.TempDir())
	if err := os.Mkdir(filepath.Join(dir, "target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		"target":           "target",
		"link":             "target",
		"link/gone":        "target/gone",
		"link/gone/deeper": "target/gone/deeper",
	} {
		if got := realPath(filepath.Join(dir, path)); got != filepath.Join(dir, want) {
			t.Errorf("%s: got %s; want %s", path, got, want)
		}
	}
}

func TestIsInside(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		path, dir string
		want      bool
	}{
		{"/a/target", "/a/target", true},
		{"/a/target/debug/app", "/a/target", true},
		{"/a/target2", "/a/target", false},
		{"/a", "/a/target", false},
		{"/a", "/", true},
	} {
		if got := isInside(tt.path, tt.dir); got != tt.want {
			t.Errorf("%s in %s: got %t", tt.path, tt.dir, got)
		}
	}
}
