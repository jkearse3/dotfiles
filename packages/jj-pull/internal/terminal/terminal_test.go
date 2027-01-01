package terminal_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/jj-pull/internal/terminal"
)

func TestRunConnectsTheStreams(t *testing.T) {
	t.Parallel()

	var out, err strings.Builder
	streams := terminal.Streams{
		In:  strings.NewReader("typed"),
		Out: &out,
		Err: &err,
	}
	if err := streams.Run(t.TempDir(), "sh", "-c", "cat; echo problem >&2"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "typed" || err.String() != "problem\n" {
		t.Errorf("got %q and %q", out.String(), err.String())
	}
}

func TestRunReportsHowItEnded(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		script string
		status int
		want   string
	}{
		{"exit 7", 7, "sh failed: exit status 7"},
		{"kill -TERM $$", -1, "sh failed: signal: terminated"},
	} {
		err := terminal.Streams{}.Run("", "sh", "-c", test.script)
		exit, ok := errors.AsType[*terminal.ExitError](err)
		if !ok || exit.Status() != test.status || err.Error() != test.want {
			t.Errorf("%s: got %v", test.script, err)
		}
	}

	err := terminal.Streams{}.Run("", "no-such-program")
	if _, ok := errors.AsType[*terminal.ExitError](err); ok || err == nil || !strings.Contains(err.Error(), "could not run no-such-program") {
		t.Errorf("got %v for a missing program", err)
	}
}
