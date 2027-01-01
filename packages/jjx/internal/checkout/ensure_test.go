package checkout_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/checkout"
)

// newRepo returns the path of a new Git repository without jj.
func newRepo(t *testing.T) string {
	t.Helper()

	repo := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, repo)
	gittest.Run(t, repo, "config", "user.name", "Tess")
	gittest.Run(t, repo, "config", "user.email", "tess@example.com")

	return repo
}

// addWorktree adds a linked Git worktree to repo, and returns its path.
func addWorktree(t *testing.T, repo string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "linked")
	gittest.Run(t, repo, "worktree", "add", "-q", "--detach", path)

	return path
}

// ensure runs Ensure, which has to succeed for the checkout at root without a warning.
func ensure(t *testing.T, root string) {
	t.Helper()

	got, err := checkout.Ensure(root, func(err error) { t.Errorf("warning: %v", err) })
	if got != root || err != nil {
		t.Fatalf("got %q, %v; want %q", got, err, root)
	}
}

// checkRefused checks that neither function accepts dir, for the reason problem, and that
// Ensure does not change the folder .jj.
func checkRefused(t *testing.T, dir, problem string) {
	t.Helper()

	jj := filepath.Join(dir, ".jj")
	before := snapshot(t, jj)
	for name, do := range map[string]func(string, func(error)) (string, error){
		"Ensure":   checkout.Ensure,
		"Describe": checkout.Describe,
	} {
		got, err := do(dir, func(err error) { t.Errorf("warning: %v", err) })
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, problem)
		}
	}
	if after := snapshot(t, jj); after != before {
		t.Errorf("%s changed from\n%s\nto\n%s", jj, before, after)
	}
}

// checkDescribed checks what Describe returns for dir.
func checkDescribed(t *testing.T, dir, want string) {
	t.Helper()

	got, err := checkout.Describe(dir, func(err error) { t.Errorf("warning: %v", err) })
	if got != want || err != nil {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

// snapshot returns the paths below dir, with the content of those that jj or Ensure keep a
// path in.
func snapshot(t *testing.T, dir string) string {
	t.Helper()

	var files strings.Builder
	err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			if path == dir {
				return nil // It is missing.
			}
			return err
		}

		files.WriteString(path)
		if name := filepath.Base(path); name == "git_target" || name == "jj-ensure-target" {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files.WriteString(": " + string(content))
		}
		files.WriteString("\n")

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files.String()
}

func operations(t *testing.T, root string) string {
	t.Helper()

	return jjtest.At(root).Run(t, "op", "log", "--ignore-working-copy", "--no-graph", "-T", `description ++ "\n"`)
}

const identity = "would mirror jj commit identity tess@example.com (signing disabled)"

func TestPrimaryCheckout(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	clitest.WriteFile(t, filepath.Join(repo, ".git", "info", "exclude"), "sub")
	clitest.WriteFile(t, filepath.Join(repo, "sub", "file"), "ignored")

	checkDescribed(t, repo, "would initialize colocated jj workspace at "+repo+"; "+identity)
	if _, err := os.Stat(filepath.Join(repo, ".jj")); err == nil {
		t.Fatal("describing it created .jj")
	}

	if got, err := checkout.Ensure(filepath.Join(repo, "sub"), nil); got != repo || err != nil {
		t.Fatalf("got %q, %v; want %q", got, err, repo)
	}
	if author := author(t, repo); author != "Tess <tess@example.com>" {
		t.Errorf("the working copy is by %q", author)
	}

	before := operations(t, repo)
	checkDescribed(t, repo, "no changes: compatible jj workspace at "+repo)
	ensure(t, repo)
	if after := operations(t, repo); after != before {
		t.Errorf("a second run has the operations\n%s\nafter\n%s", after, before)
	}
}

// jj takes the changes into the working copy, whose author then stays.
func TestCheckoutWithChanges(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	file := filepath.Join(repo, "file")
	clitest.WriteFile(t, file, "uncommitted")
	ensure(t, repo)

	if content, err := os.ReadFile(file); string(content) != "uncommitted" || err != nil {
		t.Errorf("the file has %q, %v", content, err)
	}
	if author := author(t, repo); author != " <>" {
		t.Errorf("the working copy is by %q", author)
	}
}

func author(t *testing.T, root string) string {
	t.Helper()

	return jjtest.At(root).Run(t, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", `author.name() ++ " <" ++ author.email() ++ ">"`)
}

// A linked worktree gets a repository of its own, on its private Git directory.
func TestLinkedWorktree(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	linked := addWorktree(t, repo)
	gitDir := filepath.Join(repo, ".git", "worktrees", "linked")

	checkDescribed(t, linked, "would initialize linked jj workspace at "+linked+" using "+gitDir+"; "+identity)
	ensure(t, linked)
	if got := jjtest.At(linked).Run(t, "git", "root"); got != gitDir+"\n" {
		t.Errorf("jj uses %q; want %q", got, gitDir)
	}
	if _, err := os.Stat(filepath.Join(repo, ".jj")); err == nil {
		t.Error("the primary checkout got .jj too")
	}

	// Older versions left no marker.
	marker := filepath.Join(gitDir, "jj-ensure-target")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	before := operations(t, linked)
	checkDescribed(t, linked, "would create linked-worktree identity marker "+marker)
	ensure(t, linked)
	if content, err := os.ReadFile(marker); string(content) != gitDir || err != nil {
		t.Errorf("the marker has %q, %v; want %q", content, err, gitDir)
	}
	if after := operations(t, linked); after != before {
		t.Errorf("the marker changed the operations to\n%s", after)
	}
}

func TestSharedWorkspace(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	ensure(t, repo)
	linked := addWorktree(t, repo)
	ensure(t, linked)

	for owner, backend := range map[string]string{
		repo:   filepath.Join(repo, ".git"),
		linked: filepath.Join(repo, ".git", "worktrees", "linked"),
	} {
		added := filepath.Join(t.TempDir(), "added")
		jjtest.At(owner).Run(t, "workspace", "add", "--colocate", added)
		before := operations(t, added)

		checkDescribed(t, added, "no changes: jj workspace at "+added+" shares the jj repository backed by "+backend)
		ensure(t, added)
		if after := operations(t, added); after != before {
			t.Errorf("the operations changed to\n%s", after)
		}

		if got, err := checkout.AddedRoot(added); got != added || err != nil {
			t.Errorf("AddedRoot: got %q, %v; want %q", got, err, added)
		}
		if got, err := checkout.AddedRoot(owner); err == nil || !strings.Contains(err.Error(), "is not a workspace created by jj workspace add") {
			t.Errorf("AddedRoot of the owner: got %q, %v", got, err)
		}
	}
}

// With this setting, which is to become Git's default, Git uses a bare repository only when
// it is told where that is.
func TestSharedWorkspaceOfABareRepository(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "safe.bareRepository")
	t.Setenv("GIT_CONFIG_VALUE_0", "explicit")

	repo := newRepo(t)
	bare := filepath.Join(t.TempDir(), ".bare")
	linked := filepath.Join(t.TempDir(), "linked")
	gittest.Run(t, repo, "clone", "-q", "--bare", repo, bare)
	gittest.Run(t, repo, "--git-dir="+bare, "worktree", "add", "-q", linked, "main")

	ensure(t, linked)
	ensure(t, jjtest.At(linked).Add(t, "shared"))
}

func TestSharedWorkspaceOfAnotherRepository(t *testing.T) {
	t.Parallel()

	other := newRepo(t)
	ensure(t, other)
	repo := newRepo(t)
	clitest.WriteFile(t, filepath.Join(repo, ".jj", "repo"), filepath.Join(other, ".jj", "repo"))
	source := filepath.Join(other, ".jj", "working_copy")
	if err := os.CopyFS(filepath.Join(repo, ".jj", "working_copy"), os.DirFS(source)); err != nil {
		t.Fatal(err)
	}

	checkRefused(t, repo, "shared jj workspace does not use this repository's Git directory")
}

func TestWhatIsNoCheckout(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	file := filepath.Join(repo, "file")
	clitest.WriteFile(t, file, "")

	checkRefused(t, t.TempDir(), "not a git repository")
	checkRefused(t, filepath.Join(repo, "gone"), "no such file or directory")
	checkRefused(t, file, "not a directory: "+file)

	clitest.WriteFile(t, filepath.Join(repo, ".jj"), "")
	checkRefused(t, repo, "pre-existing .jj is not a compatible directory")

	// The other one is where Git has the worktree, and this one a copy.
	linked := addWorktree(t, newRepo(t))
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.CopyFS(moved, os.DirFS(linked)); err != nil {
		t.Fatal(err)
	}
	checkRefused(t, moved, "the Git checkout is not uniquely registered as a worktree")
}

func TestWorkspaceWithoutGit(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	plain := filepath.Join(repo, "plain")
	jjtest.At(repo).Run(t, "git", "init", "--no-colocate", plain)
	added := filepath.Join(t.TempDir(), "added")
	jjtest.At(plain).Run(t, "workspace", "add", added)

	checkRefused(t, plain, "has no .git; only colocated jj workspaces are supported; convert it with 'jj git colocation enable'")
	checkRefused(t, added, "remove it with 'jj workspace remove <name>'")

	// A checkout of its own in there is another matter.
	nested := filepath.Join(plain, "nested")
	gittest.Init(t, nested)
	ensure(t, nested)
}

func TestFailedInitializationLeavesNothing(t *testing.T) {
	t.Parallel()

	linked := addWorktree(t, newRepo(t))
	gitDir := strings.TrimSpace(gittest.Run(t, linked, "rev-parse", "--absolute-git-dir"))
	clitest.WriteFile(t, filepath.Join(gitDir, "jj-ensure-target"), "/another/.git/worktrees/linked")

	got, err := checkout.Ensure(linked, nil)
	if err == nil || !strings.Contains(err.Error(), "could not initialize jj repository: the Git worktree has an incompatible") {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(linked, ".jj")); !os.IsNotExist(err) {
		t.Errorf("it left .jj: %v", err)
	}
}

func TestLFS(t *testing.T) {
	t.Parallel()

	const attributes = "# comment\n*.bin -text filter=lfs diff=lfs\n"
	for _, test := range []struct {
		path string
		// config is the value of core.attributesFile.
		config    string
		isRefused bool
	}{
		{path: ".gitattributes", isRefused: true},
		{path: "deep/down/.gitattributes", isRefused: true},
		{path: ".git/info/attributes", isRefused: true},
		{path: "mine", config: "mine", isRefused: true},
		{path: "mine"},
		{path: "nested/.gitattributes"},
	} {
		repo := newRepo(t)
		gittest.Init(t, filepath.Join(repo, "nested"))
		clitest.WriteFile(t, filepath.Join(repo, ".gitattributes"), "# *.bin filter=lfs\n*.txt text\n")
		clitest.WriteFile(t, filepath.Join(repo, test.path), attributes)
		if test.config != "" {
			gittest.Run(t, repo, "config", "core.attributesFile", test.config)
		}

		if test.isRefused {
			checkRefused(t, repo, "jj does not support Git LFS, which "+filepath.Join(repo, test.path)+" sets up")
		} else {
			ensure(t, repo)
		}
	}
}

// Git reads the attributes that all worktrees share. Those of one alone could be read by
// another version of it.
func TestLFSOfALinkedWorktree(t *testing.T) {
	t.Parallel()

	for _, folder := range []string{"--git-common-dir", "--absolute-git-dir"} {
		linked := addWorktree(t, newRepo(t))
		gitDir := strings.TrimSpace(gittest.Run(t, linked, "rev-parse", folder))
		file := filepath.Join(gitDir, "info", "attributes")
		clitest.WriteFile(t, file, "* filter=lfs\n")

		checkRefused(t, linked, "jj does not support Git LFS, which "+file+" sets up")
	}
}

// These come from the configuration of the user, which all tests share.
func TestLFSOfTheUser(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	file := filepath.Join(config, "git", "attributes")
	clitest.WriteFile(t, file, "* filter=lfs\n")

	checkRefused(t, newRepo(t), "jj does not support Git LFS, which "+file+" sets up")
}
