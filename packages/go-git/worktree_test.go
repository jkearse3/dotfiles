package git_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestWorktreeRoot(t *testing.T) {
	t.Parallel()

	temp := t.TempDir()
	root := filepath.Join(temp, "root\n")
	inside := filepath.Join(root, "sub", "dir")
	bare := filepath.Join(temp, "bare.git")
	file := filepath.Join(temp, "file")
	gittest.Init(t, root)
	gittest.Run(t, temp, "init", "-q", "--bare", bare)
	if err := errors.Join(os.MkdirAll(inside, 0o755), os.WriteFile(file, nil, 0o644)); err != nil {
		t.Fatal(err)
	}

	for dir, want := range map[string]string{root: root, inside: root} {
		if got, err := git.WorktreeRoot(dir); err != nil || got != want {
			t.Errorf("WorktreeRoot(%q) = %q, %v; want %q", dir, got, err, want)
		}
	}

	for dir, want := range map[string]string{
		temp:           "not inside a Git worktree: " + temp,
		bare:           "not inside a Git worktree: " + bare,
		file:           "not a directory: " + file,
		file + "/none": "not a directory: " + file + "/none",
	} {
		if got, err := git.WorktreeRoot(dir); err == nil || err.Error() != want {
			t.Errorf("WorktreeRoot(%q) = %q, %v; want the error %q", dir, got, err, want)
		}
	}
}

func TestAddedWorktree(t *testing.T) {
	t.Parallel()

	const null = "0000000000000000000000000000000000000000"

	outside := t.TempDir()
	root := filepath.Join(outside, "root")
	gittest.Init(t, root)

	for name, tt := range map[string]struct {
		dir, previousHead, checkoutKind, want string
	}{
		"new worktree":       {root, null, "1", root},
		"SHA-256":            {root, null + "000000000000000000000000", "1", root},
		"files checkout":     {root, null, "0", ""},
		"ordinary checkout":  {root, "0000000000000000000000000000000000000001", "1", ""},
		"no previous head":   {root, "", "1", ""},
		"outside a worktree": {outside, null, "1", ""},
	} {
		if got, err := git.AddedWorktree(tt.dir, tt.previousHead, tt.checkoutKind); err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tt.want)
		}
	}
}

func TestTellsWorktreesApart(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"primary", "ends in a newline\n"} {
		temp := t.TempDir()
		primary, linked := filepath.Join(temp, name), filepath.Join(temp, "linked\n")
		gittest.Init(t, primary)
		gittest.Run(t, primary, "worktree", "add", "-q", "--detach", linked)

		for checkout, want := range map[string]bool{primary: true, linked: false} {
			isPrimary, err := git.IsPrimaryCheckout(checkout)
			if err != nil || isPrimary != want {
				t.Errorf("IsPrimaryCheckout(%q) = %t, %v; want %t", checkout, isPrimary, err, want)
			}

			path, isBare, err := git.PrimaryWorktree(checkout)
			if err != nil || path != primary || isBare {
				t.Errorf("PrimaryWorktree(%q) = %q, %t, %v; want %q", checkout, path, isBare, err, primary)
			}

			paths, isBare, err := git.Worktrees(checkout)
			if err != nil || !slices.Equal(paths, []string{primary, linked}) || isBare {
				t.Errorf("Worktrees(%q) = %q, %t, %v; want %q and %q", checkout, paths, isBare, err, primary, linked)
			}
		}
	}
}

func TestPrimaryWorktreeCanBeBare(t *testing.T) {
	t.Parallel()

	bare := filepath.Join(t.TempDir(), "bare.git")
	gittest.Run(t, filepath.Dir(bare), "init", "-q", "--bare", bare)

	path, isBare, err := git.PrimaryWorktree(bare)
	if err != nil || path != bare || !isBare {
		t.Errorf("got %q, %t, %v; want %q, true", path, isBare, err, bare)
	}
}
