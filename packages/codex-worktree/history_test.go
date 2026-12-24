package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestHistory(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "history.json")
	got, err := readHistory(path)
	if err != nil || got == nil || len(got) > 0 {
		t.Errorf("no file: got %v, %v", got, err)
	}

	h := history{"/é & <b>": {"x/SKILL.md": false, "a/SKILL.md": true}, "/a": {}}
	clitest.WriteFile(t, path, string(h.encode()))
	if got, err := readHistory(path); !reflect.DeepEqual(got, h) || err != nil {
		t.Errorf("got %v, %v; want %v", got, err, h)
	}

	for _, content := range []string{
		"", "null", "[]", "{} {}",
		`{"a": {}}`, `{"/a": null}`, `{"/a": []}`,
		`{"/a": {"/x/SKILL.md": true}}`, `{"/a": {"../x/SKILL.md": true}}`, `{"/a": {"x": true}}`,
		`{"/a": {"x/SKILL.md": 1}}`,
	} {
		clitest.WriteFile(t, path, content)
		if got, err := readHistory(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: got %v, %v", content, got, err)
		}
	}
}

// A history that was written before must still be found. The name comes from the path
// behind any links.
func TestHistoryPath(t *testing.T) {
	t.Parallel()

	config := filepath.Join(t.TempDir(), "config.toml")
	if _, err := (files{config, "/state"}).history("/repo"); err == nil {
		t.Error("it found a config that does not exist")
	}

	if err := os.Symlink("/", config); err != nil {
		t.Fatal(err)
	}

	const want = "/state/d724018784b7f2b980655a2be8725053056bf58afd08f1ca410bad99f9642d3d.json"
	if got, err := (files{config, "/state"}).history("/repo"); got != want || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}
