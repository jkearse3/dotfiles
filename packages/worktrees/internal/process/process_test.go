package process_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
)

// start starts a program that works in dir until the test ends, and returns it.
func start(t *testing.T, dir string) process.Process {
	t.Helper()

	cmd := exec.Command("/bin/sleep", "60")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	return process.Process{PID: cmd.Process.Pid, Command: "sleep", Dir: dir}
}

func TestIn(t *testing.T) {
	// This process and what started it do not count.
	temp := realpath.Resolve(t.TempDir())
	t.Chdir(temp)

	folder, sibling, link := filepath.Join(temp, "a"), filepath.Join(temp, "ab"), filepath.Join(temp, "link")
	inside := filepath.Join(folder, "deep", "é")
	for _, dir := range []string{inside, sibling} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}

	first := start(t, folder)
	second := start(t, inside)
	third := start(t, sibling)

	got, err := process.In([]string{temp, link, sibling, filepath.Join(temp, "gone")})
	want := map[string][]process.Process{
		temp:    {first, second, third},
		link:    {first, second},
		sibling: {third},
	}
	if !reflect.DeepEqual(got, want) || err != nil {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}

	got, err = process.In([]string{"/"})
	isCaller := func(p process.Process) bool { return p.PID == os.Getpid() || p.PID == os.Getppid() }
	if len(got["/"]) < 3 || slices.ContainsFunc(got["/"], isCaller) || err != nil {
		t.Errorf("got %+v, %v; want none of the callers", got, err)
	}
}

func TestInWhenLsofFails(t *testing.T) {
	bin := t.TempDir()
	lsof := filepath.Join(bin, "lsof")
	// A program that is missing from the list could lose its folder.
	clitest.WriteFile(t, lsof, "#!/bin/sh\necho p1\necho 'lsof: not permitted' >&2\nexit 1\n")
	if err := os.Chmod(lsof, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	got, err := process.In([]string{t.TempDir()})
	if got != nil || err == nil || err.Error() != "could not list running programs with lsof: not permitted" {
		t.Errorf("got %+v, %v", got, err)
	}

	if got, err := process.In(nil); len(got) != 0 || err != nil {
		t.Errorf("without a folder: got %+v, %v", got, err)
	}
}
