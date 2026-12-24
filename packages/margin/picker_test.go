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

	for name, tt := range map[string]struct {
		fzf, want string
		fails     string
	}{
		"several":         {"tail -n +2 | grep -v Beta", "[@12 @1]", ""},
		"no match":        {"exit 1", "[]", ""},
		"Esc":             {"exit 130", "[]", ""},
		"fzf fails":       {"echo 'bad option' >&2; exit 2", "[]", "fzf failed: exit status 2"},
		"draws on screen": {"echo drawing >&2; exit 1", "[]", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", pathWith(t, "fzf", tt.fzf))

			var screen strings.Builder
			ids, err := pickDocuments(table, &screen)
			if got := fmt.Sprint(ids); got != tt.want {
				t.Errorf("got %s; want %s", got, tt.want)
			}
			if tt.fails == "" && err != nil || tt.fails != "" && (err == nil || err.Error() != tt.fails) {
				t.Errorf("got the error %v; want %q", err, tt.fails)
			}
			if strings.Contains(tt.fzf, "drawing") && screen.String() != "drawing\n" {
				t.Errorf("the screen shows %q", screen.String())
			}
		})
	}

	t.Run("no fzf", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())

		if _, err := pickDocuments(table, t.Output()); err == nil || !strings.HasPrefix(err.Error(), "fzf could not run: ") {
			t.Errorf("got the error %v", err)
		}
	})
}
