package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// cargo is a target directory of Cargo.
var cargo = kind{
	name:    "cargo",
	matches: isCargoTarget,
	// Cargo puts its tag on its downloads too, $CARGO_HOME/registry and
	// $CARGO_HOME/git. Offline builds need them, and the source of a crate in there
	// may come with a target directory of its own.
	protects:  hasCargoTag,
	lockFiles: cargoLockFiles,
}

// isCargoTarget reports whether dir has Cargo's tag and the file that Cargo writes
// only to the top of a target directory.
func isCargoTarget(dir string) bool {
	return hasCargoTag(dir) && isRegular(filepath.Join(dir, ".rustc_info.json"))
}

// hasCargoTag reports whether dir is one that Cargo tagged as a cache.
// https://bford.info/cachedir describes the tag, which other tools write too.
func hasCargoTag(dir string) bool {
	path := filepath.Join(dir, "CACHEDIR.TAG")
	if !isRegular(path) {
		return false
	}

	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()

	tag, err := io.ReadAll(io.LimitReader(file, 4096))

	return err == nil && bytes.HasPrefix(tag, []byte("Signature: 8a477f597d28d172789f06886806bc55")) &&
		bytes.Contains(tag, []byte("created by cargo"))
}

// isRegular reports whether path is a regular file, and not a link to one.
func isRegular(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// cargoLockFiles returns Cargo's lock files in target, in target/PROFILE, and in
// target/TRIPLE/PROFILE.
func cargoLockFiles(target string) []string {
	var files []string
	// It fails only as the function does, which is never.
	_ = fs.WalkDir(os.DirFS(target), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() && strings.Count(path, "/") == 2 {
			return fs.SkipDir
		}

		names := []string{".cargo-lock", ".cargo-build-lock", ".cargo-artifact-lock"}
		if entry.Type().IsRegular() && slices.Contains(names, entry.Name()) {
			files = append(files, path)
		}

		return nil
	})

	return files
}
