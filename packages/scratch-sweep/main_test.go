package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func noRoots() []string { return nil }

// run runs a command line that needs no default roots.
func run(listProcesses func() ([]process, error), args ...string) clitest.Result {
	return clitest.Run(newCommand(noRoots, listProcesses), args...)
}

// describe returns how the program names the target directory at path.
func describe(t *testing.T, path string) (string, int64) {
	t.Helper()

	usage, err := measure(path)
	if err != nil {
		t.Fatal(err)
	}

	return buildDir{path, cargo, usage}.String(), usage.bytes
}

// scratch returns a directory with the target directories busy, where a process
// runs, and idle, and with other files, and a list of processes that counts its uses.
func scratch(t *testing.T) (root string, listProcesses func() ([]process, error), lists *int) {
	t.Helper()

	root = tempDir(t)
	makeTarget(t, filepath.Join(root, "busy"), 3*time.Hour)
	makeTarget(t, filepath.Join(root, "idle"), 3*time.Hour)
	clitest.WriteFile(t, filepath.Join(root, "idle/debug/more"), strings.Repeat("x", 50000))
	clitest.WriteFile(t, filepath.Join(root, "notes"), "")

	lists = new(int)
	listProcesses = func() ([]process, error) {
		*lists++
		return []process{{"7", "executable", filepath.Join(root, "busy/debug/app")}}, nil
	}

	return root, listProcesses, lists
}

func names(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names
}

func TestReport(t *testing.T) {
	t.Parallel()

	root, listProcesses, lists := scratch(t)
	busy, busyBytes := describe(t, filepath.Join(root, "busy"))
	idle, idleBytes := describe(t, filepath.Join(root, "idle"))

	listUnlocked := func() ([]process, error) {
		release, err := lock(root, []string{"busy/debug/.cargo-lock", "idle/debug/.cargo-lock"})
		if err != nil {
			t.Errorf("a build has to wait for the list: %v", err)
			return nil, err
		}
		release()

		return listProcesses()
	}
	got := run(listUnlocked, "report", root)
	want := clitest.Result{
		Stdout: "skip " + busy + ": in use by pid 7 (executable inside)\n" +
			"would remove " + idle + "\n\n" +
			"2 build directories, " + formatBytes(busyBytes+idleBytes) +
			"; clean would remove 1 (" + formatBytes(idleBytes) + ")\n",
	}
	if got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}

	if got, want := names(t, root), []string{"busy", "idle", "notes"}; !slices.Equal(got, want) {
		t.Errorf("left %q; want %q", got, want)
	}
	if *lists != 1 {
		t.Errorf("it listed the processes %d times", *lists)
	}
	if release, err := lock(root, []string{"idle/debug/.cargo-lock"}); err != nil {
		t.Errorf("it kept the locks: %v", err)
	} else {
		release()
	}
}

// The processes may change while it removes a directory, so it lists them for each.
func TestClean(t *testing.T) {
	t.Parallel()

	root, listProcesses, lists := scratch(t)
	busy, _ := describe(t, filepath.Join(root, "busy"))
	idle, idleBytes := describe(t, filepath.Join(root, "idle"))

	got := run(listProcesses, "clean", root)
	want := clitest.Result{
		Stdout: "skip " + busy + ": in use by pid 7 (executable inside)\n" +
			"removed " + idle + "\n\n" +
			"Freed " + formatBytes(idleBytes) + " from 1 build directory; 1 skipped, 0 failed\n",
	}
	if got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}

	if got, want := names(t, root), []string{"busy", "notes"}; !slices.Equal(got, want) {
		t.Errorf("left %q; want %q", got, want)
	}
	if *lists != 2 {
		t.Errorf("it listed the processes %d times", *lists)
	}
}

// It goes on after a directory it cannot remove, and says where the rest of it is.
func TestCleanFails(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTarget(t, filepath.Join(root, "a"), 0)
	makeTarget(t, filepath.Join(root, "b"), 0)
	if err := os.Chmod(filepath.Join(root, "a/debug/deps"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		left, _ := filepath.Glob(filepath.Join(root, ".scratch-sweep-*/debug/deps"))
		for _, dir := range left {
			_ = os.Chmod(dir, 0o700)
		}
	})

	got := run(noProcesses, "clean", root)
	left := names(t, root)
	if len(left) != 1 || !strings.HasPrefix(left[0], ".scratch-sweep-") {
		t.Fatalf("left %q; want a hidden directory", left)
	}
	if !strings.Contains(got.Stdout, "removed "+root+"/b (cargo, ") ||
		!strings.HasSuffix(got.Stdout, " from 1 build directory; 0 skipped, 1 failed\n") {
		t.Errorf("got the output %q", got.Stdout)
	}
	if got.Status != 1 || !strings.HasPrefix(got.Stderr, "scratch-sweep: could not remove "+root+"/a (cargo, ") ||
		!strings.HasSuffix(got.Stderr, "permission denied; the rest is in "+filepath.Join(root, left[0])+"\n") {
		t.Errorf("got the status %d and the error %q", got.Status, got.Stderr)
	}
}

func TestUnknownProcesses(t *testing.T) {
	t.Parallel()

	target := tempTarget(t, 0).path
	listProcesses := func() ([]process, error) { return nil, errors.New("no lsof") }
	for _, command := range []string{"report", "clean"} {
		got := run(listProcesses, command, target)
		if !strings.Contains(got.Stdout, ": cannot check running processes: no lsof\n") || !isCargoTarget(target) {
			t.Errorf("%s: got %+v", command, got)
		}
	}
}

func TestCleanSkipsWhatItCannotMove(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTarget(t, filepath.Join(root, "target"), 0)
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })

	got := run(noProcesses, "clean", root)
	if got.Status != 0 || !strings.HasPrefix(got.Stdout, "skip "+root+"/target (cargo, ") ||
		!strings.HasSuffix(got.Stdout, ": permission denied\n\nFreed 0 B from 0 build directories; 1 skipped, 0 failed\n") {
		t.Errorf("got %+v", got)
	}
	if !isCargoTarget(filepath.Join(root, "target")) {
		t.Error("the target directory is gone")
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()

	for args, want := range map[string]string{
		"--idle-for 2h":              "would remove",
		"--idle-for 4h":              "skip",
		"--idle-for 4h --idle-for 0": "would remove",
		"--kind cargo --kind cargo":  "would remove",
	} {
		t.Run(args, func(t *testing.T) {
			t.Parallel()

			root := tempDir(t)
			makeTarget(t, root, 3*time.Hour)

			got := run(noProcesses, append([]string{"report", root}, strings.Fields(args)...)...)
			if got.Status != 0 || !strings.HasPrefix(got.Stdout, want+" "+root+" (cargo, ") {
				t.Errorf("got %+v; want %s", got, want)
			}
		})
	}
}

func TestDefaultRoots(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	missing := filepath.Join(root, "missing")
	makeTarget(t, filepath.Join(root, "target"), 0)

	cmd := newCommand(func() []string { return []string{missing, root} }, noProcesses)
	if got := clitest.Run(cmd, "report"); got.Status != 0 || !strings.HasPrefix(got.Stdout, "would remove "+root+"/target (") {
		t.Errorf("got %+v", got)
	}

	cmd = newCommand(func() []string { return []string{missing} }, noProcesses)
	want := clitest.Result{Stdout: "No build directories found under: (no existing roots)\n"}
	if got := clitest.Run(cmd, "clean"); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestNothingFound(t *testing.T) {
	t.Parallel()

	one, two := tempDir(t), tempDir(t)
	unreadable := filepath.Join(one, "unreadable")
	if err := os.Mkdir(unreadable, 0); err != nil {
		t.Fatal(err)
	}

	for _, command := range []string{"report", "clean"} {
		got := run(noProcesses, command, one, two)
		want := clitest.Result{
			Stdout: "note: open " + unreadable + ": permission denied\n" +
				"No build directories found under: " + one + ", " + two + "\n",
		}
		if got != want {
			t.Errorf("%s: got %+v; want %+v", command, got, want)
		}
	}
}

func TestCommandRefuses(t *testing.T) {
	t.Parallel()

	root := tempDir(t)
	makeTarget(t, root, 0)
	file := filepath.Join(root, "CACHEDIR.TAG")
	for want, args := range map[string][]string{
		"expected a command":                                             {},
		`unknown command "sweep" for "scratch-sweep"`:                    {"sweep", root},
		"root is not a directory: " + root + "/missing":                  {"clean", root, root + "/missing"},
		"root is not a directory: " + file:                               {"clean", root, file},
		"root is not a directory: ":                                      {"clean", ""},
		`invalid argument "npm" for "--kind" flag: must be one of cargo`: {"clean", "--kind", "npm", root},
		`invalid argument "2" for "--idle-for" flag: must be 0 or a whole number followed by s, m, h, or d, such as 2h`: {"clean", "--idle-for", "2", root},
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			got := run(noProcesses, args...)
			if got.Status != 2 || got.Stdout != "" || !strings.HasSuffix(got.Stderr, "scratch-sweep: "+want+"\n") {
				t.Errorf("got %+v; want %s", got, want)
			}
			if !isCargoTarget(root) {
				t.Error("the target directory is gone")
			}
		})
	}
}

// An agent runs it with a TMPDIR of its own, and other agents' output is elsewhere.
func TestTemporaryRoots(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp/agent")

	got := temporaryRoots()
	uid := strconv.Itoa(os.Getuid())
	if len(got) != 3 || got[0] != "/tmp/agent-"+uid || got[1] != "/tmp/claude-"+uid ||
		!strings.HasPrefix(got[2], "/var/folders/") || !strings.HasSuffix(got[2], "/T/") {
		t.Errorf("got %q", got)
	}
}

func TestScanRoots(t *testing.T) {
	t.Parallel()

	dir := tempDir(t)
	for _, path := range []string{"a/inside", "a-b"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	clitest.WriteFile(t, filepath.Join(dir, "file"), "")
	symlink(t, "a", filepath.Join(dir, "link"))

	var dirs []string
	// Where a file system tells capitals apart, A is missing too.
	for _, path := range []string{"missing", "a/inside", "A/inside", "A", "a-b", "link", "file", "a"} {
		dirs = append(dirs, filepath.Join(dir, path))
	}
	got, err := scanRoots(dirs)
	if want := []string{filepath.Join(dir, "a"), filepath.Join(dir, "a-b")}; !slices.Equal(got, want) || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

// ROOT is the directory that the system finds there. That is not the text without
// .. where the .. comes after a link, such as the one in the shell's path of the
// current directory.
func TestRootThroughALink(t *testing.T) {
	dir := tempDir(t)
	for _, path := range []string{"real/work/sub", "linked"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "linked/link")
	symlink(t, "../real/work", link)
	t.Chdir(link)

	for root, want := range map[string]string{
		".":                    "real/work",
		"sub":                  "real/work/sub",
		"..":                   "real",
		"sub/../..":            "real",
		link + "/..":           "real",
		"../../linked":         "linked",
		"../../linked/link/..": "real",
	} {
		got := run(noProcesses, "clean", root)
		if want := "No build directories found under: " + filepath.Join(dir, want) + "\n"; got.Stdout != want {
			t.Errorf("%s: got %+v; want %q", root, got, want)
		}
	}
}

// macOS finds a directory whatever its capitals are, and a shell keeps those that
// were typed, but a process is listed with the real ones.
func TestRootWithOtherCapitals(t *testing.T) {
	dir := tempDir(t)
	target := filepath.Join(dir, "Work/target")
	makeTarget(t, target, 0)
	if !isDir(filepath.Join(dir, "work")) {
		t.Skip("this file system tells capitals apart")
	}
	t.Chdir(filepath.Join(dir, "work"))

	listProcesses := func() ([]process, error) {
		return []process{{"7", "working directory", target}}, nil
	}
	for _, root := range []string{".", "target", "../work", filepath.Join(dir, "WORK")} {
		got := run(listProcesses, "clean", root)
		if !strings.Contains(got.Stdout, ": in use by pid 7 (working directory inside)\n") || !isCargoTarget(target) {
			t.Errorf("%s: got %+v", root, got)
		}
	}
}

// A shell can stay in a directory that something else deletes and makes again.
func TestRootInADirectoryThatIsGone(t *testing.T) {
	work := filepath.Join(tempDir(t), "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	if err := os.Remove(work); err != nil {
		t.Fatal(err)
	}

	if got := run(noProcesses, "clean", "."); got.Status == 0 {
		t.Errorf("deleted: got %+v", got)
	}

	target := filepath.Join(work, "target")
	makeTarget(t, target, 0)
	for _, root := range []string{".", "..", "../work"} {
		if got := run(noProcesses, "clean", root); got.Status == 0 || !isCargoTarget(target) {
			t.Errorf("made again, %s: got %+v", root, got)
		}
	}

	if got := run(noProcesses, "report", work); got.Status != 0 || !strings.HasPrefix(got.Stdout, "would remove "+target) {
		t.Errorf("by its path: got %+v", got)
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"report", "clean"} {
		for _, args := range [][]string{{""}, {"a", ""}, {"--kind", "cargo", ""}} {
			candidates, directive := clitest.Complete(t, newCommand(noRoots, noProcesses), append([]string{command}, args...)...)
			if len(candidates) > 0 || directive != cobra.ShellCompDirectiveFilterDirs {
				t.Errorf("%s %q: got %q, %d; want directories", command, args, candidates, directive)
			}
		}

		candidates, directive := clitest.Complete(t, newCommand(noRoots, noProcesses), command, "--kind", "")
		if !slices.Equal(candidates, []string{"cargo"}) || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%s --kind: got %q, %d", command, candidates, directive)
		}
	}
}
