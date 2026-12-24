package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestParseLsof(t *testing.T) {
	t.Parallel()

	got, err := parseLsof("p102\nfcwd\nn/work\nftxt\nn/work/target/debug/my app\nftxt\nn/usr/lib/dyld\n" +
		"p103\nfcwd\nnunknown\nf3\nn/work/notes\n" +
		"p104\nftxt\nn/bin/zsh\n" +
		"p105\nfcwd\nn/caf\\xc3\\xa9/a\\\\n\\nb\\t\"c\"/^A\n")
	want := []process{
		{"102", "working directory", "/work"},
		{"102", "executable", "/work/target/debug/my app"},
		{"102", "executable", "/usr/lib/dyld"},
		{"104", "executable", "/bin/zsh"},
		{"105", "working directory", "/café/a\\n\nb\t\"c\"/^A"},
	}
	if !slices.Equal(got, want) || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}

	// A path that cannot be read may be one in a build directory.
	if got, err := parseLsof("p102\nfcwd\nn/work/\\q\n"); err == nil {
		t.Errorf("unknown escape: got %q", got)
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
	dir := filepath.Join(realPath(t.TempDir()), "ß \\ \"\n")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	// lsof prints the letters of the user's locale as they are, and others not.
	for _, locale := range []string{"C", "en_US.UTF-8", "en_US.ISO8859-1"} {
		t.Setenv("LC_ALL", locale)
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
				t.Errorf("%s: %q is not among the %d processes", locale, want, len(processes))
			}
		}
	}
}

// ps prints a program by the path it was started with, here a link.
func TestPsFindsAnyName(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	program := filepath.Join(t.TempDir(), "caf\u00e9")
	symlink(t, "/bin/sleep", program)
	cmd := exec.Command(program, "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	processes, err := ps()
	if errors.Is(err, fs.ErrPermission) {
		t.Skip("a Nix build may not run ps")
	}
	want := process{strconv.Itoa(cmd.Process.Pid), "executable", program}
	if !slices.Contains(processes, want) || err != nil {
		t.Errorf("%q is not among the %d processes, %v", want, len(processes), err)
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

	for _, script := range []string{"echo $LC_ALL", "echo $LC_ALL; exit 1"} {
		if got, err := outputOf("C", "sh", "-c", script); got != "C\n" || err != nil {
			t.Errorf("%s: got %q, %v", script, got, err)
		}
	}

	if _, err := outputOf("C", "sh", "-c", "exit 1"); err == nil || err.Error() != "sh: exit status 1" {
		t.Errorf("no output: got %v", err)
	}
	if _, err := outputOf("C", "/missing/lsof"); !errors.Is(err, fs.ErrNotExist) {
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

func TestUsersOf(t *testing.T) {
	t.Parallel()

	dir := tempDir(t)
	for _, path := range []string{"caf\u00e9/target/debug", "caf\u00e9/target2"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for path, want := range map[string]string{
		"caf\u00e9/target/debug/gone/app": "caf\u00e9/target/debug",
		"caf\u00e9/target":                "caf\u00e9/target",
		"caf\u00e9/gone":                  "caf\u00e9",
		"CAF\u00c9/Target/debug":          "caf\u00e9/target/debug",
		"cafe\u0301/target/debug":         "caf\u00e9/target/debug",
	} {
		if exact := strings.HasPrefix(path, "caf\u00e9"); !exact && !isDir(filepath.Join(dir, path)) {
			t.Logf("this file system finds nothing by the name %s", path)
			continue
		}

		p := process{"7", "executable", filepath.Join(dir, path)}
		users := usersOf([]process{p, {"8", "executable", filepath.Join(dir, "caf\u00e9")}, {"9", "executable", p.path}})

		for _, inside := range []string{"caf\u00e9", "caf\u00e9/target", "caf\u00e9/target/debug", "caf\u00e9/target2"} {
			info, err := os.Stat(filepath.Join(dir, inside))
			if err != nil {
				t.Fatal(err)
			}

			used := want == inside || strings.HasPrefix(want, inside+"/")
			if user := users[idOf(info)]; used != (user == p) || !used && user != (process{}) {
				t.Errorf("%s: %s has the user %q", path, inside, user)
			}
		}
	}
}

// A build and a copy of it can share the program's file by a hard link.
func TestUsersOfAFileWithTwoNames(t *testing.T) {
	t.Parallel()

	dir := tempDir(t)
	copied, built := filepath.Join(dir, "copy/app"), filepath.Join(dir, "target/app")
	clitest.WriteFile(t, built, "")
	if err := os.Mkdir(filepath.Dir(copied), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(built, copied); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Dir(built))
	if err != nil {
		t.Fatal(err)
	}

	want := process{"8", "executable", built}
	users := usersOf([]process{{"7", "executable", copied}, want})
	if got := users[idOf(info)]; got != want {
		t.Errorf("the build has the user %q; want %q", got, want)
	}
}
