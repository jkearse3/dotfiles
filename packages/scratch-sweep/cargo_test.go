package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

const cargoTag = "Signature: 8a477f597d28d172789f06886806bc55\n" +
	"# This file is a cache directory tag created by cargo.\n"

func TestCargoKind(t *testing.T) {
	t.Parallel()

	const tag, info = "CACHEDIR.TAG", ".rustc_info.json"
	for name, tt := range map[string]struct {
		files map[string]string
		// link is a file that is only a link to one with the right content.
		link              string
		matches, protects bool
	}{
		"target":                  {map[string]string{tag: cargoTag, info: ""}, "", true, true},
		"downloads":               {map[string]string{tag: cargoTag}, "", false, true},
		"link to the info":        {map[string]string{tag: cargoTag}, info, false, true},
		"link to the tag":         {map[string]string{info: ""}, tag, false, false},
		"no tag":                  {map[string]string{info: ""}, "", false, false},
		"directory as the tag":    {map[string]string{tag + "/file": "", info: ""}, "", false, false},
		"tag of another tool":     {map[string]string{tag: "Signature: 8a477f597d28d172789f06886806bc55\n", info: ""}, "", false, false},
		"tag without a signature": {map[string]string{tag: "# created by cargo\n" + cargoTag, info: ""}, "", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for file, content := range tt.files {
				clitest.WriteFile(t, filepath.Join(dir, file), content)
			}
			if tt.link != "" {
				elsewhere := filepath.Join(t.TempDir(), "file")
				clitest.WriteFile(t, elsewhere, cargoTag)
				symlink(t, elsewhere, filepath.Join(dir, tt.link))
			}

			if got := cargo.matches(dir); got != tt.matches {
				t.Errorf("matches: got %t", got)
			}
			if got := cargo.protects(dir); got != tt.protects {
				t.Errorf("protects: got %t", got)
			}
		})
	}
}

func TestCargoLockFiles(t *testing.T) {
	t.Parallel()

	target, elsewhere := t.TempDir(), t.TempDir()
	for _, file := range []string{
		".cargo-lock",
		"aarch64-apple-darwin/release/.cargo-lock",
		"debug/.cargo-artifact-lock",
		"debug/.cargo-build-lock",
		"debug/.cargo-lock",
		// These are no locks of a build.
		"debug/.lock",
		"debug/build/example-1234/.cargo-lock",
		"release/.cargo-lock/file",
	} {
		clitest.WriteFile(t, filepath.Join(target, file), "")
	}
	clitest.WriteFile(t, filepath.Join(elsewhere, ".cargo-lock"), "")
	if err := os.Mkdir(filepath.Join(target, "a"), 0); err != nil {
		t.Fatal(err)
	}
	symlink(t, elsewhere, filepath.Join(target, "link"))
	symlink(t, filepath.Join(elsewhere, ".cargo-lock"), filepath.Join(target, "release/.cargo-build-lock"))

	want := []string{
		".cargo-lock",
		"aarch64-apple-darwin/release/.cargo-lock",
		"debug/.cargo-artifact-lock",
		"debug/.cargo-build-lock",
		"debug/.cargo-lock",
	}
	if got := cargoLockFiles(target); !slices.Equal(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}

	if got := cargoLockFiles(filepath.Join(target, "missing")); got != nil {
		t.Errorf("a missing target: got %q", got)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()

	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
