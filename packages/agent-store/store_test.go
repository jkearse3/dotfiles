package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestCheckName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"tool":      true,
		"my-tool-2": true,
		"":          false,
		"Tool":      false,
		"-tool":     false,
		"my--tool":  false,
		"../escape": false,
		"tool\n":    false,
	} {
		if err := checkName(name); (err == nil) != want {
			t.Errorf("checkName(%q) = %v", name, err)
		}
	}
}

func TestNormalizeSlug(t *testing.T) {
	t.Parallel()

	for slug, want := range map[string]string{
		"Fast Note!":     "fast-note",
		"--help me":      "help-me",
		"a / b__c":       "a-b-c",
		"café":           "caf",
		"already-a-slug": "already-a-slug",
		"!!!":            "",
	} {
		if got := normalizeSlug(slug); got != want {
			t.Errorf("normalizeSlug(%q) = %q; want %q", slug, got, want)
		}
	}
}

func TestHasOnlyTheWildcard(t *testing.T) {
	t.Parallel()

	for content, want := range map[string]bool{
		"*\n":                     true,
		"*":                       true,
		"# local state\n*\n\n*":   true,
		"":                        false,
		"# nothing ignored\n":     false,
		"*\n*.tmp\n":              false,
		"*\n!keep\n":              false,
		"# local state\n\n*.md\n": false,
	} {
		if got := hasOnlyTheWildcard(content); got != want {
			t.Errorf("hasOnlyTheWildcard(%q) = %t; want %t", content, got, want)
		}
	}
}

func TestPrepareStore(t *testing.T) {
	t.Parallel()

	// changes prints what a checkout holds that its repository would record.
	gitChanges := func(t *testing.T, checkout string) string {
		t.Helper()
		return gittest.Run(t, checkout, "status", "--porcelain")
	}
	jjChanges := func(t *testing.T, checkout string) string {
		t.Helper()
		return runJJ(t, checkout, "diff", "--summary")
	}

	for name, tt := range map[string]struct {
		newRepository func(t *testing.T) repository
		changes       func(t *testing.T, checkout string) string
	}{
		"git":          {newGit, gitChanges},
		"jj":           {newJJ, jjChanges},
		"colocated jj": {newColocatedJJ, jjChanges},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := tt.newRepository(t)
			want := filepath.Join(r.main, ".agent", "tool")
			state := filepath.Join(want, "state.md")

			// The second call finds the store, and what it holds, already there.
			for _, checkout := range []string{r.other, r.main} {
				if got, err := prepareStore(checkout, "tool"); err != nil || got != want {
					t.Fatalf("prepareStore(%q) = %q, %v; want %q", checkout, got, err, want)
				}
				clitest.WriteFile(t, state, "state\n")
			}

			for _, checkout := range []string{r.main, r.other} {
				if changes := tt.changes(t, checkout); changes != "" {
					t.Errorf("%s has changes: %s", checkout, changes)
				}
			}
		})
	}
}

func TestPrepareStoreRefusesATrackedStore(t *testing.T) {
	git, jj := newGit(t), newJJ(t)
	for _, r := range []repository{git, jj} {
		clitest.WriteFile(t, filepath.Join(r.main, ".agent/tool/tracked.md"), "tracked\n")
	}
	gittest.Run(t, git.main, "add", ".agent")
	runJJ(t, jj.main, "commit", "-m", "tracked")

	// Only main tracks the store, so neither other checkout nor the current
	// directory, which is in the other repository, may decide.
	for name, tt := range map[string]struct {
		repository
		current string
	}{
		"git": {git, jj.main},
		"jj":  {jj, git.main},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(tt.current)

			const want = ".agent/tool must be entirely untracked"
			if got, err := prepareStore(tt.other, "tool"); err == nil || err.Error() != want {
				t.Errorf("got %q, %v; want the error %q", got, err, want)
			}
		})
	}
}

func TestPrepareStoreIgnoresTheRepositoryOfAGitHook(t *testing.T) {
	git, jj, hook := newGit(t), newJJ(t), newGit(t)
	gitDir := strings.TrimSpace(gittest.Run(t, hook.other, "rev-parse", "--absolute-git-dir"))
	t.Setenv("GIT_DIR", gitDir)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(gitDir, "index"))

	for _, r := range []repository{git, jj} {
		want := filepath.Join(r.main, ".agent", "tool")
		if got, err := prepareStore(r.other, "tool"); err != nil || got != want {
			t.Errorf("got %q, %v; want %q", got, err, want)
		}
	}
}

func TestPrepareStoreDoesNotSnapshot(t *testing.T) {
	t.Parallel()

	r := newJJ(t)
	clitest.WriteFile(t, filepath.Join(r.main, "new.txt"), "")
	operations := func() string {
		return runJJ(t, r.main, "--ignore-working-copy", "op", "log", "--no-graph", "-T", `id ++ "\n"`)
	}

	before := operations()
	if _, err := prepareStore(r.other, "tool"); err != nil {
		t.Fatal(err)
	}

	if after := operations(); after != before {
		t.Errorf("jj recorded operations:\n%s\nwant:\n%s", after, before)
	}
}

func TestPrepareStoreRefusesAnotherIgnoreFile(t *testing.T) {
	t.Parallel()

	r := newGit(t)
	ignoreFile := filepath.Join(r.main, ".agent/tool/.gitignore")
	clitest.WriteFile(t, ignoreFile, "*.tmp\n")

	want := ignoreFile + " must ignore everything with '*'"
	if got, err := prepareStore(r.main, "tool"); err == nil || err.Error() != want {
		t.Errorf("got %q, %v; want the error %q", got, err, want)
	}
}

func TestRequireIgnored(t *testing.T) {
	t.Parallel()

	r := newGit(t)

	if err := requireIgnored(r.main, ".agent/tool"); err == nil || err.Error() != ".agent/tool is not ignored" {
		t.Errorf("got %v", err)
	}
}

func TestRequireUntrackedReportsWhyItCannotTell(t *testing.T) {
	t.Parallel()

	git := newGit(t)
	clitest.WriteFile(t, filepath.Join(git.main, ".git/index"), "damaged")

	for root, want := range map[string]string{
		git.main:    "could not inspect Git tracking for .agent/tool: git ls-files failed",
		t.TempDir(): "could not inspect jj tracking for .agent/tool: jj file failed",
	} {
		if err := requireUntracked(root, ".agent/tool"); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got %v; want %q", err, want)
		}
	}
}

func TestReserveEntry(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)

	for name, tt := range map[string]struct {
		isDir bool
		want  []string
	}{
		"files": {false, []string{
			"2026-01-02-030405-note.md", "2026-01-02-030405-note-2.md", "2026-01-02-030405-note-3.md",
		}},
		"folders": {true, []string{
			"2026-01-02-030405-note", "2026-01-02-030405-note-2", "2026-01-02-030405-note-3",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := t.TempDir()
			for _, want := range tt.want {
				path, err := reserveEntry(store, "note", now, tt.isDir)
				if err != nil || path != filepath.Join(store, want) {
					t.Fatalf("got %q, %v; want %q", path, err, want)
				}

				if info, err := os.Stat(path); err != nil || info.IsDir() != tt.isDir {
					t.Errorf("%s is %v, %v", path, info, err)
				}
			}
		})
	}
}

func TestReserveEntryKeepsWhatIsThere(t *testing.T) {
	t.Parallel()

	store, now := t.TempDir(), time.Now()
	first, err := reserveEntry(store, "note", now, false)
	if err != nil {
		t.Fatal(err)
	}
	clitest.WriteFile(t, first, "note\n")

	if _, err := reserveEntry(store, "note", now, false); err != nil {
		t.Fatal(err)
	}

	if content, err := os.ReadFile(first); err != nil || string(content) != "note\n" {
		t.Errorf("%s holds %q, %v", first, content, err)
	}
}

func TestReserveEntryStopsInAnUnwritableStore(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	store := filepath.Join(t.TempDir(), "store")
	if err := os.Mkdir(store, 0o555); err != nil {
		t.Fatal(err)
	}

	for _, isDir := range []bool{false, true} {
		if path, err := reserveEntry(store, "note", time.Now(), isDir); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("got %q, %v; want a permission error", path, err)
		}
	}
}
