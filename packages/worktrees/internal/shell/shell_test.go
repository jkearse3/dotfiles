package shell_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/shell"
)

func TestCommand(t *testing.T) {
	t.Parallel()

	for want, args := range map[string][]string{
		"worktrees open dotfiles/login": {"worktrees", "open", "dotfiles/login"},
		"open 'some repo/a1' --app rex": {"open", "some repo/a1", "--app", "rex"},
		`rename 'it'"'"'s' ''`:          {"rename", "it's", ""},
		"reset 'café' 'trunk()'":        {"reset", "café", "trunk()"},
	} {
		if got := shell.Command(args...); got != want {
			t.Errorf("%q: got %s; want %s", args, got, want)
		}
	}
}

func TestTheShellReadsWhatQuoteWrites(t *testing.T) {
	t.Parallel()

	words := []string{"plain", "", " ", "a b", "it's", `"$HOME"`, "`id`", `back\slash`, "line\nbreak", "*", "~", "#x", "a;b", "é", "!!", "-n", "[a]", "a&&b"}
	output, err := exec.Command("sh", "-c", `printf '%s\0' `+shell.Command(words...)).Output()
	if got := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00"); err != nil || strings.Join(got, "\x00") != strings.Join(words, "\x00") {
		t.Errorf("got %q, %v; want %q", got, err, words)
	}
}
