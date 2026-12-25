package english_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
)

func TestCount(t *testing.T) {
	t.Parallel()

	for n, want := range map[int]string{0: "0 panes", 1: "1 pane", 2: "2 panes"} {
		if got := english.Count(n, "pane"); got != want {
			t.Errorf("got %s; want %s", got, want)
		}
	}
}

func TestList(t *testing.T) {
	t.Parallel()

	for words, want := range map[string]string{"": "", "A": "A", "A B": "A or B", "A B C": "A, B, or C", "A B C D": "A, B, C, or D"} {
		if got := english.List(strings.Fields(words), "or"); got != want {
			t.Errorf("%s: got %s; want %s", words, got, want)
		}
	}
}
