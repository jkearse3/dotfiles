package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

// newWorktrees returns the primary checkout of a repository, which ignores .env*,
// /local/, and *.log and tracks tracked.env, and a worktree linked to it.
func newWorktrees(t *testing.T) (primary, linked string) {
	t.Helper()

	temp := t.TempDir()
	primary, linked = filepath.Join(temp, "primary"), filepath.Join(temp, "linked")
	gittest.Init(t, primary)
	clitest.WriteFile(t, filepath.Join(primary, ".gitignore"), ".env*\n/local/\n*.log\n")
	clitest.WriteFile(t, filepath.Join(primary, "tracked.env"), "tracked\n")
	gittest.Run(t, primary, "add", ".")
	gittest.Run(t, primary, "commit", "-qm", "files")
	gittest.Run(t, primary, "worktree", "add", "-q", "--detach", linked)

	return primary, linked
}

// untracked returns the content of every file in worktree that Git does not track.
func untracked(t *testing.T, worktree string) map[string]string {
	t.Helper()

	files := map[string]string{}
	for path := range strings.SplitSeq(gittest.Run(t, worktree, "ls-files", "-z", "--others"), "\x00") {
		if path == "" {
			continue
		}

		content, err := os.ReadFile(filepath.Join(worktree, path))
		if err != nil {
			t.Fatal(err)
		}
		files[path] = string(content)
	}

	return files
}

func TestPopulate(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		primary, linked map[string]string
		dryRun          bool
		want            []populatedFile
		wantLinked      map[string]string
	}{
		"only files that are included and ignored": {
			primary: map[string]string{
				includeFile:         ".env\nlocal/\nuntracked\ntracked.env\n",
				".env":              "SECRET=1\n",
				"local/a/deep.json": "{}\n",
				"untracked":         "not ignored\n",
				"debug.log":         "not included\n",
				"tracked.env":       "changed\n",
			},
			want:       []populatedFile{{".env", copied}, {"local/a/deep.json", copied}},
			wantLinked: map[string]string{".env": "SECRET=1\n", "local/a/deep.json": "{}\n"},
		},
		"nothing that is ignored": {
			primary: map[string]string{includeFile: "untracked\n", "untracked": "not ignored\n"},
		},
		"negated pattern": {
			primary: map[string]string{
				includeFile:  "local/**\n!local/skip\n",
				"local/keep": "keep\n",
				"local/skip": "skip\n",
			},
			want:       []populatedFile{{"local/keep", copied}},
			wantLinked: map[string]string{"local/keep": "keep\n"},
		},
		"jj metadata": {
			primary: map[string]string{
				includeFile:          "*\n",
				".env":               "SECRET=1\n",
				".jj/.gitignore":     "/*\n",
				".jj/repo/config-id": "id\n",
			},
			want:       []populatedFile{{".env", copied}},
			wantLinked: map[string]string{".env": "SECRET=1\n"},
		},
		"existing files": {
			primary:    map[string]string{includeFile: ".env*\n", ".env": "SECRET=1\n", ".env.edited": "SOURCE=1\n"},
			linked:     map[string]string{".env": "SECRET=1\n", ".env.edited": "EDITED=1\n"},
			want:       []populatedFile{{".env", unchanged}, {".env.edited", keptExisting}},
			wantLinked: map[string]string{".env": "SECRET=1\n", ".env.edited": "EDITED=1\n"},
		},
		"dry run": {
			primary: map[string]string{includeFile: ".env\n", ".env": "SECRET=1\n"},
			dryRun:  true,
			want:    []populatedFile{{".env", wouldCopy}},
		},
		"no include file": {
			primary: map[string]string{".env": "SECRET=1\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary, linked := newWorktrees(t)
			for path, content := range tt.primary {
				clitest.WriteFile(t, filepath.Join(primary, path), content)
			}
			for path, content := range tt.linked {
				clitest.WriteFile(t, filepath.Join(linked, path), content)
			}

			got, err := populate(linked, tt.dryRun)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("got %v, %v; want %v", got, err, tt.want)
			}
			if files := untracked(t, linked); !maps.Equal(files, tt.wantLinked) {
				t.Errorf("the worktree holds %q; want %q", files, tt.wantLinked)
			}
		})
	}
}

func TestPopulateSkipsANestedRepository(t *testing.T) {
	t.Parallel()

	primary, linked := newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, includeFile), "local/\n")
	gittest.Init(t, filepath.Join(primary, "local"))

	if got, err := populate(linked, false); err != nil || len(got) > 0 {
		t.Errorf("got %v, %v; want nothing", got, err)
	}
}

func TestPopulateFindsAPrimaryPathWithANewline(t *testing.T) {
	t.Parallel()

	primary, linked := newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, includeFile), ".env\n")
	clitest.WriteFile(t, filepath.Join(primary, ".env"), "SECRET=1\n")
	renamed := filepath.Join(filepath.Dir(primary), "pri\nmary\n")
	if err := os.Rename(primary, renamed); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, renamed, "worktree", "repair", linked)

	if got, err := populate(linked, false); err != nil || !slices.Equal(got, []populatedFile{{".env", copied}}) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestPopulateLeavesOtherCheckoutsAlone(t *testing.T) {
	t.Parallel()

	primary, _ := newWorktrees(t)
	temp := filepath.Dir(primary)
	separate, bare, bareLinked := filepath.Join(temp, "separate"), filepath.Join(temp, "bare.git"), filepath.Join(temp, "bare")
	gittest.Run(t, temp, "clone", "-q", "--separate-git-dir", filepath.Join(temp, "separate.git"), primary, separate)
	gittest.Run(t, temp, "clone", "-q", "--bare", primary, bare)
	gittest.Run(t, bare, "worktree", "add", "-q", "--detach", bareLinked)

	for _, checkout := range []string{primary, separate, bareLinked} {
		clitest.WriteFile(t, filepath.Join(checkout, includeFile), ".env\n")
		clitest.WriteFile(t, filepath.Join(checkout, ".env"), "SECRET=1\n")

		if got, err := populate(checkout, false); err != nil || len(got) > 0 {
			t.Errorf("%s: got %v, %v; want nothing", checkout, got, err)
		}
	}
}

func TestPopulateReportsAnUnreadableIncludeFile(t *testing.T) {
	t.Parallel()

	for name, spoil := range map[string]func(t *testing.T, path string){
		"no permission": func(t *testing.T, path string) {
			t.Helper()

			clitest.WriteFile(t, path, ".env\n")
			lock(t, path, 0)
		},
		"a link to itself": link(includeFile),
		"a folder":         mkdir,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			primary, linked := newWorktrees(t)
			path := filepath.Join(primary, includeFile)
			spoil(t, path)

			if got, err := populate(linked, false); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("got %v, %v; want an error that names %s", got, err, path)
			}
		})
	}
}

func TestPopulateKeepsTheFilesBeforeOneThatFails(t *testing.T) {
	t.Parallel()

	primary, linked := newWorktrees(t)
	clitest.WriteFile(t, filepath.Join(primary, includeFile), ".env*\n")
	for _, name := range []string{".env.1", ".env.2", ".env.3"} {
		clitest.WriteFile(t, filepath.Join(primary, name), "SECRET=1\n")
	}
	lock(t, filepath.Join(primary, ".env.2"), 0)

	got := clitest.Run(newCommand(), linked)
	if got.Status != 1 || got.Stdout != "copied .env.1\n" || !strings.HasPrefix(got.Stderr, "worktree-include: could not copy ") {
		t.Errorf("got %+v", got)
	}
	if files := untracked(t, linked); !maps.Equal(files, map[string]string{".env.1": "SECRET=1\n"}) {
		t.Errorf("the worktree holds %q", files)
	}
}
