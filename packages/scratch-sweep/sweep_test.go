package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// makeTarget creates a Cargo target directory at dir, last written age ago.
func makeTarget(t *testing.T, dir string, age time.Duration) {
	t.Helper()

	for file, content := range map[string]string{
		"CACHEDIR.TAG":               cargoTag,
		".rustc_info.json":           "{}",
		"debug/.cargo-lock":          "",
		"debug/deps/libexample.rlib": strings.Repeat("x", 20000),
	} {
		clitest.WriteFile(t, filepath.Join(dir, file), content)
	}

	written := time.Now().Add(-age)
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		return errors.Join(err, os.Chtimes(path, written, written))
	})
	if err != nil {
		t.Fatal(err)
	}
}

// tempDir returns a new directory by its real path, as the program names it.
func tempDir(t *testing.T) string {
	t.Helper()

	return realpath.Resolve(t.TempDir())
}

// tempTarget returns a new Cargo target directory, last written age ago.
func tempTarget(t *testing.T, age time.Duration) buildDir {
	t.Helper()

	dir := buildDir{
		path: filepath.Join(tempDir(t), "target"),
		kind: cargo,
	}
	makeTarget(t, dir.path, age)

	return dir
}

func TestFindBuildDirs(t *testing.T) {
	t.Parallel()

	one, two := tempDir(t), tempDir(t)
	for _, dir := range []string{
		"a/target",
		"a/target/debug/nested",
		"a-b/target",
		"registry/src/example/target",
	} {
		makeTarget(t, filepath.Join(one, dir), 0)
	}
	clitest.WriteFile(t, filepath.Join(one, "registry/CACHEDIR.TAG"), cargoTag)
	symlink(t, filepath.Join(one, "a"), filepath.Join(one, "link"))
	unreadable := filepath.Join(one, "a/first")
	if err := os.Mkdir(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	makeTarget(t, two, 0)

	dirs, errs := findBuildDirs([]string{one, two}, kinds)
	var got []string
	for _, dir := range dirs {
		got = append(got, dir.path)
	}
	if want := []string{filepath.Join(one, "a/target"), filepath.Join(one, "a-b/target"), two}; !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}

	if want := "open " + unreadable + ": permission denied"; len(errs) != 1 || errs[0].Error() != want {
		t.Errorf("got the errors %v; want %s", errs, want)
	}
}

func TestMeasure(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(tempDir(t), "target")
	makeTarget(t, dir, 3*time.Hour)
	before, err := measure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if before.bytes < 20000 || before.idle < 3*time.Hour || before.idle > 3*time.Hour+time.Minute {
		t.Errorf("got %+v", before)
	}

	library := filepath.Join(dir, "debug/deps/libexample.rlib")
	if err := os.Link(library, filepath.Join(dir, "debug/libexample.rlib")); err != nil {
		t.Fatal(err)
	}
	// A file of holes takes no space.
	sparse := filepath.Join(dir, "debug/sparse")
	clitest.WriteFile(t, sparse, "")
	if err := os.Truncate(sparse, 1<<30); err != nil {
		t.Fatal(err)
	}

	after, err := measure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if after.bytes != before.bytes || after.idle > time.Minute {
		t.Errorf("got %+v; want the %d bytes of before, written just now", after, before.bytes)
	}
}

// Anything written counts, however deep it is, and a directory is written to when an
// entry of it comes or goes.
func TestMeasureFindsTheLastWrite(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"", "CACHEDIR.TAG", "debug/deps", "debug/deps/libexample.rlib"} {
		dir := tempDir(t)
		makeTarget(t, dir, 3*time.Hour)
		written := time.Now().Add(-time.Hour).Truncate(time.Second)
		if err := os.Chtimes(filepath.Join(dir, path), written, written); err != nil {
			t.Fatal(err)
		}

		if got, err := measure(dir); err != nil || !got.lastWrite.Equal(written) {
			t.Errorf("%q: got %v, %v; want %v", path, got.lastWrite, err, written)
		}
	}
}

func TestMeasureLeavesOutWhatItCannotRead(t *testing.T) {
	t.Parallel()

	dir := tempDir(t)
	clitest.WriteFile(t, filepath.Join(dir, "file"), "text")
	want, err := measure(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(dir, "a"), 0); err != nil {
		t.Fatal(err)
	}
	if got, err := measure(dir); err != nil || got.bytes != want.bytes {
		t.Errorf("got %+v, %v; want %d bytes", got, err, want.bytes)
	}

	if _, err := measure(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing directory: got %v", err)
	}
}

func TestBuildDirString(t *testing.T) {
	t.Parallel()

	dir := buildDir{
		path: "/a/target",
		kind: cargo,
	}
	if got, want := dir.String(), "/a/target (cargo)"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}

	dir.usage = usage{3 << 19, time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local), 90 * time.Minute}
	if got, want := dir.String(), "/a/target (cargo, 1.5 MiB, last activity 2026-01-02 03:04, 1h 30m ago)"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestFormatBytes(t *testing.T) {
	t.Parallel()

	for n, want := range map[int64]string{
		0:           "0 B",
		1023:        "1023 B",
		1024:        "1.0 KiB",
		1 << 20:     "1.0 MiB",
		5 << 29:     "2.5 GiB",
		1<<40 - 1:   "1024.0 GiB",
		3 << 50:     "3072.0 TiB",
		1<<20 - 100: "1023.9 KiB",
	} {
		if got := formatBytes(n); got != want {
			t.Errorf("%d: got %q; want %q", n, got, want)
		}
	}
}

func TestLock(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		clitest.WriteFile(t, filepath.Join(dir, name), "")
	}

	release, err := lock(dir, []string{"a", "missing", "b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		// It takes c first, and has to give it back.
		if _, err := lock(dir, []string{"c", name}); err == nil || err.Error() != name+" is held" {
			t.Errorf("got %v; want %s to be held", err, name)
		}
	}

	release()

	symlink(t, "a", filepath.Join(dir, "link"))
	if _, err := lock(dir, []string{"c", "link"}); err == nil {
		t.Error("it followed a link")
	}

	release, err = lock(dir, []string{"a", "b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	release()

	if _, err := os.Lstat(filepath.Join(dir, "missing")); err == nil {
		t.Error("it created the missing file")
	}
}

// noProcesses is a list of processes that use nothing.
func noProcesses() ([]process, error) { return nil, nil }

func noUsers() (map[fileID]process, error) { return nil, nil }

func TestClaim(t *testing.T) {
	t.Parallel()

	uses := func(role, path string) func(string) ([]process, error) {
		return func(target string) ([]process, error) {
			return []process{{"6", role, "/bin/zsh"}, {"7", role, target + path}}, nil
		}
	}
	for name, tt := range map[string]struct {
		idleFor       time.Duration
		listProcesses func(target string) ([]process, error)
		want          string
	}{
		"free":                      {0, uses("executable", "2/debug/app"), ""},
		"idle for long enough":      {3 * time.Hour, uses("working directory", "2"), ""},
		"written too recently":      {4 * time.Hour, uses("executable", "2"), "written 3h 5m ago, within --idle-for 4h"},
		"a program of it runs":      {0, uses("executable", "/debug/app"), "in use by pid 7 (executable inside)"},
		"a program runs in it":      {0, uses("working directory", ""), "in use by pid 7 (working directory inside)"},
		"the processes are unknown": {0, func(string) ([]process, error) { return nil, errors.New("no lsof") }, "cannot check running processes: no lsof"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := tempTarget(t, 3*time.Hour+5*time.Minute)
			locks := []string{"debug/.cargo-lock"}
			s := sweep{
				idleFor: tt.idleFor,
				findUsers: func() (map[fileID]process, error) {
					if _, err := lock(dir.path, locks); err == nil {
						t.Error("it checks the processes without holding the locks")
					}

					processes, err := tt.listProcesses(dir.path)

					return usersOf(processes), err
				},
			}

			release, err := s.claim(&dir)
			if err == nil {
				if _, err := lock(dir.path, locks); err == nil {
					t.Error("it does not hold the locks")
				}
				release()
			}
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || err.Error() != tt.want) {
				t.Errorf("got %v; want %q", err, tt.want)
			}

			if release, err := lock(dir.path, locks); err != nil {
				t.Errorf("it kept the locks: %v", err)
			} else {
				release()
			}
		})
	}
}

// What was written after the clock was set back is not old, but may go when any may.
func TestClaimOfTheFuture(t *testing.T) {
	t.Parallel()

	dir := tempTarget(t, -time.Hour)

	release, err := sweep{0, noUsers}.claim(&dir)
	if err != nil {
		t.Fatal(err)
	}
	release()

	if _, err := (sweep{time.Second, noUsers}).claim(&dir); err == nil {
		t.Error("it took a directory written later than now for idle")
	}
}

func TestClaimNeedsTheLocks(t *testing.T) {
	t.Parallel()

	dir := tempTarget(t, 0)
	release, err := lock(dir.path, []string{"debug/.cargo-lock"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	_, err = sweep{0, noUsers}.claim(&dir)
	if want := "locked: debug/.cargo-lock is held"; err == nil || err.Error() != want {
		t.Errorf("got %v; want %s", err, want)
	}
}

func TestSetAside(t *testing.T) {
	t.Parallel()

	dir := tempTarget(t, 0)
	hidden, err := sweep{0, noUsers}.setAside(&dir)
	if err != nil {
		t.Fatal(err)
	}

	parent := filepath.Dir(dir.path)
	if left := names(t, parent); len(left) != 1 || filepath.Join(parent, left[0]) != hidden || !isCargoTarget(hidden) {
		t.Errorf("left %q; want only %s", left, hidden)
	}

	release, err := lock(hidden, []string{"debug/.cargo-lock"})
	if err != nil {
		t.Fatalf("it kept the locks: %v", err)
	}
	release()
}

// A build that waited for the locks must not start in a directory that is about to
// go. It may not get there first every time, so this tries often.
func TestSetAsideBeforeAWaitingBuild(t *testing.T) {
	t.Parallel()

	for range 50 {
		dir := tempTarget(t, 0)
		file, err := os.Open(filepath.Join(dir.path, "debug/.cargo-lock"))
		if err != nil {
			t.Fatal(err)
		}

		found := make(chan error)
		s := sweep{0, func() (map[fileID]process, error) {
			go func() {
				err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
				if err == nil {
					_, err = os.Lstat(dir.path)
				}
				found <- err
			}()
			time.Sleep(time.Millisecond)

			return nil, nil
		}}
		if _, err := s.setAside(&dir); err != nil {
			t.Fatal(err)
		}

		if err := <-found; !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the build looked for the directory and got %v", err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
