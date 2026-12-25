package description_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/description"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

const messy = "fix: keep it\n\nThese words\nare on two lines.\n"

func TestFormatAndApply(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "describe", "-m", messy)
	repo.Run(t, "new")

	change, err := description.Format(repo.Path, "@-", description.Widths{})
	if err != nil {
		t.Fatal(err)
	}
	want := "fix: keep it\n\nThese words are on two lines.\n"
	if change.Current != messy || change.Formatted != want {
		t.Errorf("got %+v", change)
	}
	if got := repo.Run(t, "log", "--no-graph", "-r", "@-", "-T", "description"); got != messy {
		t.Errorf("formatting alone changed the description to %q", got)
	}

	// It is about the commit from before, wherever @- is now.
	repo.Run(t, "new")
	if err := change.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := repo.Run(t, "log", "--no-graph", "-r", "@--", "-T", "description"); got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestFormatWidths(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "describe", "-m", messy)

	change, err := description.Format(repo.Path, "@", description.Widths{Body: 17})
	if want := "fix: keep it\n\nThese words are\non two lines.\n"; err != nil || change.Formatted != want {
		t.Errorf("got %q, %v; want %q", change.Formatted, err, want)
	}

	_, err = description.Format(repo.Path, "@", description.Widths{Subject: 5})
	if err == nil || !strings.Contains(err.Error(), "subject is 12 characters (max 5)") {
		t.Errorf("got %v for a subject that is too long", err)
	}
}

func TestFormatRefuses(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	for target, problem := range map[string]string{
		"@":       "revision has no description: @",
		"none()":  "revset must match exactly one revision, got 0: none()",
		"all()":   "revset must match exactly one revision, got 3: all()",
		"nothing": "jj log failed",
	} {
		if _, err := description.Format(repo.Path, target, description.Widths{}); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: got %v; want %q", target, err, problem)
		}
	}
}

func TestDiff(t *testing.T) {
	t.Parallel()

	change := description.Change{
		Current:   "subject\n\na\nb\nc\nd\ne\nf\n",
		Formatted: "subject\n\na\nb\nc\nd\ne\ng\nh\n",
	}
	got, err := change.Diff()
	want := `--- current
+++ formatted
@@ -5,4 +5,5 @@
 c
 d
 e
-f
+g
+h
`
	if err != nil || got != want {
		t.Errorf("got %v\n%s\nwant\n%s", err, got, want)
	}
}
