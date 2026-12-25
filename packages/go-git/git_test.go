package git_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestRunReportsHowGitFailed(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for _, args := range [][]string{
		{"config", "--bogus"},
		{"--no-pager", "config", "--bogus"},
	} {
		_, err := git.Run(dir, args...)
		exit, ok := errors.AsType[*git.ExitError](err)
		if !ok || exit.Code != 129 || exit.Stderr == "" || !strings.HasPrefix(err.Error(), "git config failed in "+dir+": ") {
			t.Errorf("%q: got %#v", args, err)
		}
	}
}

func TestRunReturnsTheOutputOfAnAnswer(t *testing.T) {
	t.Parallel()

	output, err := git.Run(t.TempDir(), "diff", "--no-index", "--name-only", os.DevNull, os.Args[0])
	exit, ok := errors.AsType[*git.ExitError](err)
	if !ok || exit.Code != 1 || string(output) != os.Args[0]+"\n" {
		t.Errorf("got %q, %v", output, err)
	}
}

func TestRunFindsTheRepositoryFromDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repository")
	gittest.Init(t, dir)
	t.Setenv("GIT_DIR", "/nonexistent")

	if root, err := git.Path(dir, "rev-parse", "--show-toplevel"); err != nil || root != dir {
		t.Errorf("got %q, %v; want %q", root, err, dir)
	}
}

// The tests run in none, so that this cannot be the one with their code.
func TestRunWithoutADirectoryFindsNoRepository(t *testing.T) {
	t.Parallel()

	if output, err := git.Run("", "rev-parse", "--show-toplevel"); err == nil {
		t.Errorf("got %s", output)
	}
}

func TestEnvironLeavesOutWhatChoosesARepository(t *testing.T) {
	t.Setenv("GIT_EDITOR", "set")
	for _, name := range strings.Fields(gittest.Run(t, t.TempDir(), "rev-parse", "--local-env-vars")) {
		t.Setenv(name, "set")
	}

	var got []string
	for _, variable := range git.Environ() {
		if name, isSet := strings.CutSuffix(variable, "=set"); isSet {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if want := []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_EDITOR"}; !slices.Equal(got, want) {
		t.Errorf("it keeps %q; want %q", got, want)
	}
}

// Git gives a hook the settings of git -c, too.
func TestRunKeepsTheSettingsOfTheEnvironment(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Counted")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.email'='parameter@example.com'")

	for name, want := range map[string]string{
		"user.name":  "Counted",
		"user.email": "parameter@example.com",
	} {
		if got, err := git.Path(t.TempDir(), "config", name); got != want || err != nil {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, want)
		}
	}
}
