package jj_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

func TestRunReportsHowJJFailed(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)

	for want, args := range map[string][]string{
		"jj log failed: Error: Revision `nothing` doesn't exist": {"log", "-r", "nothing"},
		"jj bookmark move gone failed: ":                         {"bookmark", "move", "gone", "--to", "nothing"},
	} {
		_, err := jj.Run(repo.Path, args...)
		if _, ok := errors.AsType[*jj.ExitError](err); !ok || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: got %v; want %s", args, err, want)
		}
	}
}

func TestRunWithInput(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	if _, err := jj.RunWithInput(repo.Path, "subject\n\nbody\n", "describe", "--stdin"); err != nil {
		t.Fatal(err)
	}
	if got, err := jj.Run(repo.Path, "log", "--no-graph", "-r", "@", "-T", "description"); got != "subject\n\nbody\n" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPathKeepsItsOwnNewline(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "line\n")
	repo := jjtest.At(t.TempDir())
	repo.Run(t, "git", "init", root)

	if got, err := jj.Path(root, "root"); got != root || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, root)
	}
}

func TestDecode(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "bookmark", "create", `"line\nbreak"`, `"sp ace"`, "-r", "main")
	output, err := jj.Run(repo.Path, "bookmark", "list", "-T", `if(!remote, json(name) ++ "\n")`)
	if err != nil {
		t.Fatal(err)
	}

	got, err := jj.Decode[string](output)
	if want := []string{"line\nbreak", "main", "sp ace"}; !slices.Equal(got, want) || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
	if got, err := jj.Decode[string](""); len(got) > 0 || err != nil {
		t.Errorf("of nothing: got %q, %v", got, err)
	}
	if _, err := jj.Decode[string]("\"a\"\nb\n"); err == nil || !strings.HasPrefix(err.Error(), `jj printed "b\n": `) {
		t.Errorf("got %v for what is no JSON", err)
	}
}
