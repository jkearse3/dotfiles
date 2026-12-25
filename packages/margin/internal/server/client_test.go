package server

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
)

func TestExchangeDoesNotWaitForever(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		command, server := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, server) }() // It reads, and never replies.

		_, err := exchange(command, ActionStatus, "")
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("got the error %v", err)
		}
		_ = command.Close()
	})
}

func TestServerFolder(t *testing.T) {
	t.Parallel()

	state := t.TempDir()
	folder, err := serverFolder(state)
	if want := filepath.Join(state, "margin", "run"); folder != want || err != nil {
		t.Fatalf("got %s, %v; want %s", folder, err, want)
	}

	// Others could then connect to the server.
	if err := os.Chmod(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := serverFolder(state); err == nil || err.Error() != "expected a private directory owned by you: "+folder {
		t.Errorf("got the error %v", err)
	}
}

// Only one of the commands that find no server may start one.
func TestLockIsExclusive(t *testing.T) {
	t.Chdir(t.TempDir())

	err := withLock(func(*os.File) error {
		return withLock(func(*os.File) error { return nil })
	})
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Errorf("got the error %v for a second lock", err)
	}
	if err := withLock(func(*os.File) error { return nil }); err != nil {
		t.Errorf("got the error %v once it was free", err)
	}
}

func TestServerEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", "/elsewhere")
	t.Setenv("LANG", "C")

	environ := serverEnviron()
	for variable, want := range map[string]bool{
		"GIT_DIR=/elsewhere":        false,
		"LANG=C":                    true,
		"PATH=" + os.Getenv("PATH"): true,
	} {
		if slices.Contains(environ, variable) != want {
			t.Errorf("got %s in %q: want %t", variable, environ, want)
		}
	}
}
