// Package jjtest gives tests jj repositories. gittest.Isolate has to keep the user's
// configuration away from them.
package jjtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// Checkout is a workspace of a repository.
type Checkout struct {
	Path string
}

// At returns the checkout at path.
func At(path string) Checkout {
	return Checkout{path}
}

// Init creates a repository in the folder repo of a new directory, and returns its main
// checkout. Its trunk() is an empty commit, which main is at, here and on a remote.
func Init(t *testing.T) Checkout {
	t.Helper()

	// Most tests need one, and copying it is far faster.
	template.once.Do(func() { template.dir = create(t) })
	if template.dir == "" {
		t.Fatal("another test could not create a repository")
	}

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(template.dir)); err != nil {
		t.Fatal(err)
	}

	c := Checkout{filepath.Join(dir, "repo")}
	c.Run(t, "root") // The first jj warns that this is a copy.

	return c
}

var template struct {
	once sync.Once
	dir  string
}

// create creates the repository for Init in a directory that it returns. That is in the
// home directory, which gittest.Isolate removes after all tests.
func create(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp(os.Getenv("HOME"), "jjtest-*") //nolint:usetesting // It outlives the test.
	if err != nil {
		t.Fatal(err)
	}

	c := Checkout{filepath.Join(dir, "repo")}
	gittest.Init(t, c.Path)
	gittest.Run(t, dir, "clone", "-q", "--bare", "repo", "remote.git")
	gittest.Run(t, c.Path, "remote", "add", "origin", "../remote.git")
	gittest.Run(t, c.Path, "fetch", "-q", "origin")
	c.Run(t, "git", "init", "--colocate")

	return dir
}

// Add adds the workspace name to the repository, in a new directory with only jj, and
// returns its path.
func (c Checkout) Add(t *testing.T, name string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), filepath.Base(name))
	c.Run(t, "workspace", "add", "--colocate", "--name", name, "-r", "trunk()", path)

	return path
}

// Clone clones the remote of the repository, for someone else who works on it.
func (c Checkout) Clone(t *testing.T) Checkout {
	t.Helper()

	clone := Checkout{filepath.Join(t.TempDir(), "clone")}
	c.Run(t, "git", "clone", filepath.Join(filepath.Dir(c.Path), "remote.git"), clone.Path)

	return clone
}

// Publish creates a change on parent with the message, and with a file of that name. It
// pushes the bookmark, which it moves to the change.
func (c Checkout) Publish(t *testing.T, bookmark, message, parent string) {
	t.Helper()

	c.Run(t, "new", parent, "-m", message)
	if err := os.WriteFile(filepath.Join(c.Path, message), []byte(message), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Run(t, "bookmark", "set", "--allow-backwards", bookmark, "-r", "@")
	c.Run(t, "git", "push", "--bookmark", bookmark)
}

// Intercept returns a PATH whose jj runs script first, for what the real one does not do
// when asked, such as to fail. The script, for sh, has the arguments of jj, and can run the
// real one as "$jj".
func Intercept(t *testing.T, script string) string {
	t.Helper()

	jj, err := exec.LookPath("jj")
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	content := "#!/bin/sh\njj='" + jj + "'\n" + script + "\nexec \"$jj\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "jj"), []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}

	return bin + ":" + os.Getenv("PATH")
}

// CommitID returns the ID of the commit that revision names in the checkout.
func (c Checkout) CommitID(t *testing.T, revision string) string {
	t.Helper()

	return c.Run(t, "log", "--no-graph", "-r", revision, "-T", "commit_id")
}

// Run runs jj in the checkout, where it has to succeed, and returns what it prints.
func (c Checkout) Run(t *testing.T, args ...string) string {
	t.Helper()

	var stderr strings.Builder
	cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.com"}, args...)...)
	cmd.Dir = c.Path
	cmd.Stderr = &stderr

	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("jj %q: %v\n%s", args, err, stderr.String())
	}

	return string(output)
}
