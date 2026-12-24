// Package gittest gives tests Git repositories that the user's configuration does
// not reach.
package gittest

import (
	"os"
	"path/filepath"
	"testing"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// Isolate gives the tests of a package an empty home directory and Git an author,
// and returns the function that removes the directory. TestMain calls it before it
// runs them, because a test that sets a variable cannot run beside others:
//
//	defer gittest.Isolate()()
//	m.Run()
//
// The home directory is also the current one. go test starts them in the folder of the
// package, where a command that lacks its directory would change the repository of
// whoever runs them.
func Isolate() (remove func()) {
	// Git prints resolved paths, so t.TempDir has to return them too.
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		panic(err)
	}

	home, err := os.MkdirTemp(temp, "home")
	if err != nil {
		panic(err)
	}

	for name, value := range map[string]string{
		"TMPDIR":                temp,
		"HOME":                  home,
		"XDG_CACHE_HOME":        "",
		"XDG_CONFIG_HOME":       "",
		"XDG_DATA_HOME":         "",
		"GIT_CONFIG_COUNT":      "0",
		"GIT_CONFIG_GLOBAL":     os.DevNull,
		"GIT_CONFIG_NOSYSTEM":   "1",
		"GIT_CONFIG_PARAMETERS": "",
		"GIT_AUTHOR_NAME":       "Test",
		"GIT_AUTHOR_EMAIL":      "test@example.com",
		"GIT_COMMITTER_NAME":    "Test",
		"GIT_COMMITTER_EMAIL":   "test@example.com",
	} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}

	if err := os.Chdir(home); err != nil {
		panic(err)
	}

	return func() { _ = os.RemoveAll(home) }
}

// Init creates a repository with an empty commit on the branch main at dir.
func Init(t *testing.T, dir string) {
	t.Helper()

	Run(t, filepath.Dir(dir), "init", "-q", "-b", "main", dir)
	Run(t, dir, "commit", "-q", "--allow-empty", "-m", "initial")
}

// Run runs git in dir, where it has to succeed, and returns its output.
func Run(t *testing.T, dir string, args ...string) string {
	t.Helper()

	output, err := git.Run(dir, args...)
	if err != nil {
		t.Fatal(err)
	}

	return string(output)
}
