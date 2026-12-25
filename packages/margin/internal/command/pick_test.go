package command

import (
	"fmt"
	"strings"
	"testing"
)

func TestPickDocuments(t *testing.T) {
	const table = "ID   TITLE  LOCATION\n@12  Alpha  …/a.md\n@9   Beta   …/b.md\n@1   Gamma  …/c.md"

	for script, want := range map[string]string{
		"tail -n +2 | grep -v Beta": "[@12 @1] <nil>",
		"exit 130":                  "[] <nil>",
		"exit 2":                    "[] fzf failed: exit status 2",
	} {
		t.Run(script, func(t *testing.T) {
			t.Setenv("PATH", pathWith(t, "fzf", "echo drawing >&2\n"+script))

			var screen strings.Builder
			ids, err := pickDocuments(table, &screen)
			if got := fmt.Sprint(ids, " ", err); got != want {
				t.Errorf("got %s; want %s", got, want)
			}
			if screen.String() != "drawing\n" {
				t.Errorf("the screen shows %q", screen.String())
			}
		})
	}
}
