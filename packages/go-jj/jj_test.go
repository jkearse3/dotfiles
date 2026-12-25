package jj_test

import (
	"errors"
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
