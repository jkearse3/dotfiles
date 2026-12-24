package lsof

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// oddName has characters that lsof prints another way than as they are.
const oddName = "ß \\ \"\n"

// A copy of the test binary with that name is a process to find.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == oddName {
		time.Sleep(time.Minute)
		os.Exit(0)
	}

	m.Run()
}

func TestParse(t *testing.T) {
	t.Parallel()

	got, err := parse("p102\nR1\ncmy app\nfcwd\nn/work\nftxt\nn/work/target/debug/my app\n" +
		"p103\nR102\nccaf\\xc3\\xa9\nfcwd\nnunknown\nftxt\nn/caf\\xc3\\xa9/a\\\\n\\nb\\t\"c\"/^A\n" +
		"p104\nR1\nczsh\n")
	want := []Process{
		{102, 1, "my app", []File{{"cwd", "/work"}, {"txt", "/work/target/debug/my app"}}},
		{103, 102, "café", []File{{"txt", "/café/a\\n\nb\t\"c\"/^A"}}},
		{104, 1, "zsh", nil},
	}
	if !reflect.DeepEqual(got, want) || err != nil {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}

	for _, output := range []string{
		"p102\nfcwd\nn/work/\\q\n", // This may be a path that the caller asks about.
		"pself\n",
		"p102\nR?\n",
		"n/work\n",
	} {
		if got, err := parse(output); err == nil {
			t.Errorf("%q: got %+v", output, got)
		}
	}
}

func TestListFindsAnyName(t *testing.T) {
	dir := filepath.Join(realpath.Resolve(t.TempDir()), oddName)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}

	program := filepath.Join(dir, oddName)
	if err := os.WriteFile(program, content, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(program)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	// lsof prints the letters of the user's locale as they are, and others not.
	t.Setenv("LC_ALL", "")
	for _, locale := range []string{"C", "en_US.UTF-8", "en_US.ISO8859-1"} {
		t.Setenv("LC_ALL", locale)
		processes, err := List("cwd", "txt")
		if err != nil {
			t.Fatal(err)
		}

		i := slices.IndexFunc(processes, func(p Process) bool { return p.PID == cmd.Process.Pid })
		if i < 0 {
			t.Fatalf("%s: %d is not among the %d processes", locale, cmd.Process.Pid, len(processes))
		}

		p := processes[i]
		if p.Parent != os.Getpid() || p.Command != oddName {
			t.Errorf("%s: got the parent %d and the command %q; want %d and %q", locale, p.Parent, p.Command, os.Getpid(), oddName)
		}
		for _, want := range []File{{"cwd", dir}, {"txt", program}} {
			if !slices.Contains(p.Files, want) {
				t.Errorf("%s: %q is not among %q", locale, want, p.Files)
			}
		}
	}
}

func TestListHasOnlyWhatWasAskedFor(t *testing.T) {
	t.Parallel()

	processes, err := List("cwd")
	if err != nil {
		t.Fatal(err)
	}

	for _, p := range processes {
		for _, file := range p.Files {
			if file.Descriptor != "cwd" {
				t.Errorf("got %q of %d", file, p.PID)
			}
		}
	}
}

func TestListWhenLsofFails(t *testing.T) {
	const printed = "echo p7; echo R1; echo czsh; echo fcwd; echo n/work; "
	all := []Process{{7, 1, "zsh", []File{{"cwd", "/work"}}}}

	for script, want := range map[string]struct {
		processes []Process
		err       string
	}{
		"exit 1": {nil, "lsof: exit status 1"},
		"echo 'lsof: no such option' >&2; exit 1":          {nil, "lsof: no such option"},
		printed + "echo 'lsof: not permitted' >&2; exit 1": {all, "lsof: not permitted"},
	} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)

		got, err := List("cwd")
		if !reflect.DeepEqual(got, want.processes) || err == nil || err.Error() != want.err {
			t.Errorf("%s: got %+v, %v; want %+v, %s", script, got, err, want.processes, want.err)
		}
	}

	t.Setenv("PATH", "")
	if got, err := List("cwd"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("no lsof: got %+v, %v", got, err)
	}
}
