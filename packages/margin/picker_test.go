package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// pathWith returns a $PATH on which a shell script called name comes first.
func pathWith(t *testing.T, name, script string) string {
	t.Helper()

	bin := t.TempDir()
	clitest.WriteFile(t, filepath.Join(bin, name), "#!/bin/sh\n"+script)
	if err := os.Chmod(filepath.Join(bin, name), 0o755); err != nil {
		t.Fatal(err)
	}

	return bin + string(os.PathListSeparator) + os.Getenv("PATH")
}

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
