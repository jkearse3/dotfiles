package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
)

func TestMain(m *testing.M) { defer gittest.Isolate()(); m.Run() }

func TestBackup(t *testing.T) {
	t.Parallel()
	repo := jjtest.Init(t)
	repo.Run(t, "git", "remote", "rename", "origin", "fork")
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	got := clitest.Run(newCommand(repo.Path, now), "main", "--remote", "fork")
	if got.Status != 0 || got.Stdout != "backup-20260102T030405Z/main\n" {
		t.Errorf("backup: %+v", got)
	}
	got = clitest.Run(newCommand(repo.Path, now), "main")
	if got.Status != 1 || got.Stdout != "" || !strings.Contains(got.Stderr, "jj git fetch failed") {
		t.Errorf("missing origin: %+v", got)
	}
}

func TestCompletions(t *testing.T) {
	t.Parallel()
	repo := jjtest.Init(t)
	repo.Run(t, "bookmark", "create", "gone", `"sp ace"`, "-r", "main")
	repo.Run(t, "git", "push", "--bookmark", "gone")
	repo.Run(t, "bookmark", "delete", "gone")
	repo.Run(t, "git", "remote", "add", "fork", "../fork.git")
	for _, tt := range []struct {
		dir        string
		args, want []string
	}{
		{repo.Path, []string{""}, []string{"gone", "main", "sp ace"}},
		{repo.Path, []string{"--remote", ""}, []string{"fork", "origin"}},
		{t.TempDir(), []string{""}, nil},
	} {
		got, _ := clitest.Complete(t, newCommand(tt.dir, time.Now), tt.args...)
		if !slices.Equal(got, tt.want) {
			t.Errorf("completion %q: got %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestBackupReportsPreservedBookmarkWhenUntrackingFails(t *testing.T) {
	repo := jjtest.Init(t)
	t.Setenv("PATH", jjtest.Intercept(t, `case "$*" in *"bookmark untrack"*) echo unavailable >&2; exit 1 ;; esac`))
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
	const backup = "backup-20260102T030405Z/main"
	got := clitest.Run(newCommand(repo.Path, now), "main")
	if got.Status != 1 || got.Stdout != "" || !strings.Contains(got.Stderr, backup) || !strings.Contains(got.Stderr, "the backup was preserved") {
		t.Errorf("untrack failure: %+v", got)
	}
	if repo.CommitID(t, backup) != repo.CommitID(t, "main@origin") {
		t.Error("backup did not preserve main@origin")
	}
}
