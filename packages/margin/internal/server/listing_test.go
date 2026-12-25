package server

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
)

func TestListTable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	var documents []document.Document
	for _, d := range []struct{ id, path, title string }{
		{"@12", "2026-alpha/docs/report.md", "A long report with a shared title"},
		{"@9", "2026-beta/docs/report.md", "A long report with a shared title"},
		{"@1", "notes/plan.md", "計画\x1b[31m"},
	} {
		path := filepath.Join(dir, d.path)
		clitest.WriteFile(t, path, "# "+d.title+"\n")
		documents = append(documents, document.Document{
			Path: path,
			ID:   d.id,
		})
	}

	for columns, want := range map[int]string{
		100: `
ID   TITLE                              LOCATION
@12  A long report with a shared title  …/2026-alpha/docs/report.md
@9   A long report with a shared title  …/2026-beta/docs/report.md
@1   計画\x1b[31m                       …/notes/plan.md`,
		40: `
ID   TITLE             LOCATION
@12  A long report w…  …/2026-alpha/doc…
@9   A long report w…  …/2026-beta/docs…
@1   計画\x1b[31m      …/notes/plan.md`,
		26: `
ID   TITLE      LOCATION
@12  A long r…  …/2026-al…
@9   A long r…  …/2026-be…
@1   計画\x1b…  …/notes/p…`,
	} {
		if got := listTable(documents, columns); "\n"+got != want {
			t.Errorf("in %d columns: got\n%s\nwant%s", columns, got, want)
		}
	}

	if got := listTable(nil, 80); got != "" {
		t.Errorf("without documents: got %q", got)
	}
}

func TestFitLocations(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		width     int
		locations []string
	}{
		"one group that starts the same": {
			18,
			[]string{
				"…/2026-12-18-120749-command-line-titles/report.md",
				"…/2026-12-18-120749-command-line-links/report.md",
				"…/2026-12-18-120749-add-item/report.md",
			},
		},
		"groups that differ early and late": {
			30,
			[]string{
				"…/2026-12-18-120749-command-line-titles/report.md",
				"…/2026-12-18-120749-command-line-links/report.md",
				"…/2026-12-18-142017-command-line-titles/report.md",
				"…/2026-12-18-142017-command-line-links/report.md",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := fitLocations(tt.locations, tt.width)
			distinct := slices.Compact(slices.Sorted(slices.Values(got)))
			if len(distinct) != len(tt.locations) {
				t.Errorf("got the same location twice in %q", got)
			}
			for _, location := range got {
				if displayWidth(location) > tt.width {
					t.Errorf("%q is wider than %d", location, tt.width)
				}
			}
		})
	}

	// No shorter form of these differs.
	same := []string{"/a.md", "/a.md"}
	if got := fitLocations(same, 3); !slices.Equal(got, same) {
		t.Errorf("got %q; want %q whole", got, same)
	}
}

func TestDisplayWidth(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int{
		"plan":           4,
		"計画":             4,
		"e\u0301":        1,
		"a\u200d\u00adb": 2,
		"…":              1,
	} {
		if got := displayWidth(text); got != want {
			t.Errorf("%+q: got %d; want %d", text, got, want)
		}
	}
}

func TestListDetails(t *testing.T) {
	t.Parallel()

	documents := []document.Document{
		{Path: "/repo/a\nb.md", Root: "/repo", ID: "@2", Token: "TWO"},
		{Path: "/repo/c.md", Root: "/repo", ID: "@1", Token: "ONE"},
	}
	want := strings.Join([]string{
		`@2  a\nb.md`,
		`  /repo/a\nb.md`,
		`  http://localhost:1/TWO/a%0Ab.md`,
		``,
		`@1  c.md`,
		`  /repo/c.md`,
		`  http://localhost:1/ONE/c.md`,
	}, "\n")
	if got := listDetails(documents, "http://localhost:1"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
