package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// standInNix runs the Go on PATH, where the wrapper runs the one flake.lock pins.
func standInNix(args []string) error {
	if os.Getenv("NIX_SKIP_JJ_SNAPSHOT") != "1" {
		return errors.New("the nix wrapper would snapshot the working copy")
	}

	if len(args) < 6 {
		return fmt.Errorf("unexpected arguments %q", args)
	}
	repository := args[5]
	want := []string{
		"run", "--option", "warn-dirty", "false", "--inputs-from", repository, "nixpkgs-unstable#go", "--",
		"-C", repository, "build",
	}
	if len(args) < len(want) || !slices.Equal(args[:len(want)], want) {
		return fmt.Errorf("unexpected arguments %q", args)
	}

	if os.Getenv("NIX_FAILS") != "" {
		// Go leaves its temporary files behind when it is interrupted.
		_, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "go-build")

		return errors.Join(err, errors.New("stand-in Nix failure"))
	}

	cmd := exec.Command("go", args[8:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr

	return cmd.Run()
}

// These command lines never reach the Mac's keys.
func TestWrapperBuildsAndRunsTheProgram(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs Go on PATH")
	}

	settings := filepath.Join(t.TempDir(), "env")
	write(t, settings, "GOFLAGS=-unknown-in-settings\n")
	standIns := installStandIns(t, "nix")
	path := "PATH=" + standIns + ":" + os.Getenv("PATH")

	for name, tt := range map[string]struct {
		args           []string
		environ        []string
		status         int
		stdout, stderr string
	}{
		"success": {[]string{"--help"}, []string{path}, 0, usage, ""},
		"failure": {
			[]string{"two words", "--help"},
			[]string{path},
			1, "",
			"secure-enclave-keys: unknown argument 'two words'; see bootstrap/secure-enclave-keys.sh --help\n",
		},
		// An empty module cache leaves the program only the standard library.
		"the user's Go settings": {
			[]string{"--help"},
			[]string{
				path, "GOENV=" + settings, "GOFLAGS=-unknown", "GOWORK=/missing", "GOPROXY=https://invalid.invalid",
				"GOTOOLCHAIN=go1.99.0", "GOMODCACHE=" + t.TempDir(), "GOROOT=/missing", "GOOS=plan9", "GOARCH=386",
				"GOEXPERIMENT=unknown",
			},
			0, usage, "",
		},
		"Nix that fails": {[]string{"--help"}, []string{path, "NIX_FAILS=1"}, 1, "", "stand-in Nix failure\n"},
		"no Nix": {
			[]string{"--help"},
			[]string{"PATH=/usr/bin:/bin"},
			1, "",
			"secure-enclave-keys: Nix is not on PATH; install it as docs/installation.md, \"Install Bootstrap Tools\", " +
				"describes, open a new terminal, then rerun\n",
		},
		"no temporary directory": {
			[]string{"--help"},
			[]string{path, "TMPDIR=/missing"},
			1, "",
			"secure-enclave-keys: cannot create a temporary directory in /missing; set TMPDIR to a writable directory, " +
				"then rerun\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			temp := t.TempDir()
			var stdout, stderr strings.Builder
			cmd := exec.CommandContext(t.Context(), "../secure-enclave-keys.sh", tt.args...)
			cmd.Env = append(append(os.Environ(), "TMPDIR="+temp), tt.environ...)
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Run(); err != nil && !errors.As(err, new(*exec.ExitError)) {
				t.Fatal(err)
			}

			if status := cmd.ProcessState.ExitCode(); status != tt.status || stdout.String() != tt.stdout || stderr.String() != tt.stderr {
				t.Errorf("got %d, %q, %q; want %d, %q, %q", status, stdout.String(), stderr.String(), tt.status, tt.stdout, tt.stderr)
			}
			if left, _ := filepath.Glob(filepath.Join(temp, "*")); len(left) > 0 {
				t.Errorf("left temporary files: %q", left)
			}
		})
	}
}
