package bookmark_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/go-jj/revset"
	"github.com/jkearse3/dotfiles/packages/jj-backup/internal/bookmark"
)

var now = time.Date(2026, 1, 2, 4, 5, 6, 0, time.FixedZone("", 3600))

const backupOfFeature = "backup-20260102T030506Z/feature"

// history returns the descriptions of the revisions from main to revision, newest first.
func history(t *testing.T, repo jjtest.Checkout, revision string) string {
	t.Helper()

	return repo.Run(t, "log", "--no-graph", "-r", "main.."+revision, "-T", `description.first_line() ++ " "`)
}

func TestBackupDuplicatesWhatOnlyTheRemoteHas(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	other := repo.Clone(t)
	other.Publish(t, "feature", "one", "main")
	other.Publish(t, "feature", "two", "feature")

	got, err := bookmark.Backup(repo.Path, "feature", "origin", now)
	check(t, got, err, backupOfFeature, "")

	if history := history(t, repo, backupOfFeature); history != "two one " {
		t.Errorf("the backup has %q", history)
	}
	if shared := repo.Run(t, "log", "--no-graph", "-r", backupOfFeature+":: & feature@origin"); shared != "" {
		t.Errorf("the backup shares revisions with the remote:\n%s", shared)
	}
	if tracked := repo.Run(t, "bookmark", "list", "--tracked", backupOfFeature); tracked != "" {
		t.Errorf("the backup is tracked: %s", tracked)
	}
}

func TestBackupOfANameThatNeedsQuotes(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	const name = `fix/#1"2`
	repo.Run(t, "bookmark", "create", revset.Symbol(name), "-r", "main")
	repo.Run(t, "git", "push", "--bookmark", revset.Exact(name))

	got, err := bookmark.Backup(repo.Path, name, "origin", now)
	check(t, got, err, "backup-20260102T030506Z/"+name, "")
	if target := repo.Run(t, "log", "--no-graph", "-r", revset.Bookmark(got), "-T", "commit_id"); target != repo.Run(t, "log", "--no-graph", "-r", "main", "-T", "commit_id") {
		t.Errorf("backup points to %s", target)
	}
}

func TestBackupKeepsWhatIsNotNew(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	other := repo.Clone(t)
	other.Publish(t, "feature", "one", "main")
	repo.Run(t, "git", "fetch")
	repo.Run(t, "bookmark", "track", "feature", "--remote", "origin")

	got, err := bookmark.Backup(repo.Path, "feature", "origin", now)
	check(t, got, err, backupOfFeature, "")
	if repo.CommitID(t, backupOfFeature) != repo.CommitID(t, "feature") {
		t.Error("the backup is another revision than the bookmark, which has all of the remote")
	}

	// Of a longer branch, it duplicates what is above the local bookmark.
	repo.Run(t, "bookmark", "untrack", "feature", "--remote", "origin")
	other.Publish(t, "feature", "two", "feature")
	got, err = bookmark.Backup(repo.Path, "feature", "origin", now.Add(time.Second))
	check(t, got, err, "backup-20260102T030507Z/feature", "")
	if repo.CommitID(t, got+"-") != repo.CommitID(t, "feature") {
		t.Error("the backup is not on the local bookmark")
	}
}

// What another jj adds meanwhile cannot be told from the copies.
func TestBackupStopsWhenAnotherOperationRaces(t *testing.T) {
	repo := jjtest.Init(t)
	repo.Clone(t).Publish(t, "feature", "one", "main")
	t.Setenv("PATH", jjtest.Intercept(t, `case "$*" in *duplicate*) "$jj" --quiet new main -m other ;; esac`))

	got, err := bookmark.Backup(repo.Path, "feature", "origin", now)
	check(t, got, err, "", "another repository operation raced with revision duplication")
	if backups := repo.Run(t, "bookmark", "list", "glob:backup-*"); backups != "" {
		t.Errorf("it created %s", backups)
	}
}

func TestBackupRefuses(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Clone(t).Publish(t, "feature", "one", "main")
	repo.Run(t, "git", "fetch")
	repo.Run(t, "bookmark", "create", "backup-20260102T030506Z/main", "-r", "main")
	tear(t, repo, "feature")

	for _, test := range []struct{ name, remote, problem string }{
		{"", "origin", "bookmark must not be empty"},
		{"main", "", "remote must not be empty"},
		{"main", "elsewhere", "jj git fetch failed"},
		{"nothing", "origin", "bookmark nothing@origin does not exist"},
		{"main", "origin", "bookmark backup-20260102T030506Z/main already exists"},
		{"feature", "origin", "bookmark feature is conflicted"},
	} {
		before := repo.Run(t, "log", "--no-graph", "-r", "all()", "-T", "commit_id")
		got, err := bookmark.Backup(repo.Path, test.name, test.remote, now)
		check(t, got, err, "", test.problem)
		if after := repo.Run(t, "log", "--no-graph", "-r", "all()", "-T", "commit_id"); after != before {
			t.Errorf("%s: revisions changed", test.problem)
		}
	}
}

// check compares what a function returned with want, or its error with problem.
func check(t *testing.T, got string, err error, want, problem string) {
	t.Helper()

	message := ""
	if err != nil {
		message = err.Error()
	}
	if got != want || !strings.Contains(message, problem) || (problem == "") != (err == nil) {
		t.Errorf("got %q, %v; want %q, %q", got, err, want, problem)
	}
}

// tear creates the bookmark name, and moves it to two places at once.
func tear(t *testing.T, repo jjtest.Checkout, name string) {
	t.Helper()

	repo.Run(t, "new", "main", "-m", "here")
	repo.Run(t, "new", "main", "-m", "there")
	repo.Run(t, "bookmark", "create", name, "-r", "main")
	repo.Run(t, "bookmark", "move", name, "--to", "description(substring:here) ~ @")
	repo.Run(t, "bookmark", "move", name, "--to", "@", "--at-operation", "@-")
}
