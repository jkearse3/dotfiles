package workspace_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/workspace"
)

// The programs that prepare a workspace are stand-ins, which write down their arguments
// in the workspace, and fail in one with their name.
func TestMain(m *testing.M) {
	defer gittest.Isolate()()

	bin := filepath.Join(os.Getenv("HOME"), "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		panic(err)
	}
	for _, name := range []string{"codex-worktree", "worktree-include", "direnv-worktree"} {
		script := `#!/bin/sh
for root; do :; done
echo "` + name + ` $*" | tee -a "$root/prepared"
case $root in *` + name + `*) exit 3 ;; esac
`
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			panic(err)
		}
	}
	if err := os.Setenv("PATH", bin+":"+os.Getenv("PATH")); err != nil {
		panic(err)
	}

	m.Run()
}

// add runs Add, and returns also what the programs print.
func add(repo jjtest.Checkout, args ...string) (root, output string, err error) {
	var printed strings.Builder
	root, err = workspace.Add(repo.Path, args, terminal.Streams{
		Out: &printed,
		Err: &printed,
	}, func(err error) { printed.WriteString(err.Error() + "\n") })

	return root, printed.String(), err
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

func TestAddPreparesTheWorkspace(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	repo.Run(t, "config", "set", "--repo", "git.colocate", "false")
	path := filepath.Join(t.TempDir(), "w")

	root, output, err := add(repo, "-r", "main", "-m", "work", path)
	check(t, root, err, path, "")

	want := "codex-worktree prepare " + path + "\nworktree-include " + path + "\ndirenv-worktree prepare " + path + "\n"
	if prepared, err := os.ReadFile(filepath.Join(path, "prepared")); string(prepared) != want || err != nil {
		t.Errorf("got %q, %v; want %q", prepared, err, want)
	}
	if !strings.HasSuffix(output, want) {
		t.Errorf("the output of the programs is missing in\n%s", output)
	}

	added := jjtest.At(path)
	if got := added.Run(t, "log", "--no-graph", "-r", "@ | @-", "-T", `description.first_line() ++ ","`); got != "work,initial," {
		t.Errorf("the workspace has %q", got)
	}
	if got := gittest.Run(t, path, "rev-parse", "--show-toplevel"); got != path+"\n" {
		t.Errorf("Git has the checkout at %q", got)
	}
}

func TestAddRunsAllPreparations(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	path := filepath.Join(t.TempDir(), "codex-worktree and worktree-include")

	root, _, err := add(repo, path)
	check(t, root, err, path, "created workspace at "+path+", but preparation failed; after fixing the cause, rerun: "+
		"codex-worktree prepare '"+path+"'; worktree-include '"+path+"'")
	if prepared, err := os.ReadFile(filepath.Join(path, "prepared")); strings.Count(string(prepared), "\n") != 3 || err != nil {
		t.Errorf("got %q, %v", prepared, err)
	}
}

func TestAddReportsAPreparationThatCannotRun(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "worktree-include"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	path := filepath.Join(t.TempDir(), "w")

	root, output, err := add(jjtest.Init(t), path)
	check(t, root, err, path, "but preparation failed; after fixing the cause, rerun: worktree-include "+path)
	if !strings.Contains(output, "could not run worktree-include: ") {
		t.Errorf("the reason is missing in\n%s", output)
	}
}

func TestAddRefuses(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	other := filepath.Join(t.TempDir(), "other")

	for _, test := range []struct {
		args    []string
		problem string
	}{
		{nil, "jj workspace add failed: exit status 2"},
		{[]string{"--name", "a/b"}, `workspace name "a/b" cannot name a folder under ~/.worktrees; give a destination`},
		{[]string{"--no-colocate", other}, "--no-colocate is not supported"},
		{[]string{"-r", "nothing", other}, "jj workspace add failed: exit status 1"},
	} {
		root, _, err := add(repo, test.args...)
		check(t, root, err, "", test.problem)
	}

	if _, err := os.Stat(other); err == nil {
		t.Error("a workspace was added")
	}
}

func TestAddRefusesAWorkspaceWithoutAGitWorktree(t *testing.T) {
	jj, err := exec.LookPath("jj")
	if err != nil {
		t.Fatal(err)
	}

	repo := jjtest.Init(t)
	path := filepath.Join(t.TempDir(), "w 1")

	// This jj does not know the option.
	bin := t.TempDir()
	script := "#!/bin/bash\nexec '" + jj + "' \"${@/#--colocate/--no-colocate}\"\n"
	if err := os.WriteFile(filepath.Join(bin, "jj"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	root, _, err := add(repo, path)
	check(t, root, err, "", "created workspace w 1 at "+path+", but it has no Git worktree of its own; "+
		"jjx supports only colocated workspaces; remove it with: jj workspace remove 'w 1'")
	if _, err := os.Stat(filepath.Join(path, "prepared")); err == nil {
		t.Error("the workspace was prepared")
	}
}

func TestDefaultPath(t *testing.T) {
	outside := jjtest.Init(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	inside := jjtest.At(filepath.Join(home, "src", "app"))
	gittest.Run(t, home, "init", "-q", inside.Path)
	inside.Run(t, "git", "init", "--colocate")

	for repo, folder := range map[jjtest.Checkout]string{
		inside:  filepath.Join(home, ".worktrees", "src", "app"),
		outside: filepath.Join(home, ".worktrees", "_", outside.Path),
	} {
		got, err := jj.DefaultWorkspaceFolder(repo.Path)
		check(t, got, err, folder, "")

		root, _, err := add(repo, "--name", "w")
		check(t, root, err, filepath.Join(folder, "w"), "")

		// It is the same from the new workspace.
		got, err = jj.DefaultWorkspacePath(root, "other")
		check(t, got, err, filepath.Join(folder, "other"), "")
	}

	// The path starts as the user has it, even when that is through a link.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	got, err := jj.DefaultWorkspaceFolder(inside.Path)
	check(t, got, err, filepath.Join(link, ".worktrees", "src", "app"), "")
}

func TestDefaultPathRefuses(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	for _, name := range []string{"", ".", "..", "a/b", "/"} {
		got, err := jj.DefaultWorkspacePath(repo.Path, name)
		check(t, got, err, "", "cannot name a folder under ~/.worktrees")
	}

	got, err := jj.DefaultWorkspacePath(t.TempDir(), "w")
	check(t, got, err, "", "is not in a jj repository")
}

func TestAddToAFolderThatExists(t *testing.T) {
	repo := jjtest.Init(t)
	t.Setenv("HOME", t.TempDir())
	folder, err := jj.DefaultWorkspaceFolder(repo.Path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(folder, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	empty, _, err := add(repo, "--name", "empty")
	check(t, empty, err, filepath.Join(folder, "empty"), "")

	clitest.WriteFile(t, filepath.Join(folder, "full", "file"), "")
	root, _, err := add(repo, "--name", "full")
	check(t, root, err, "", "is not empty and holds no workspace of this repository; choose another name or remove the folder")

	// A renamed workspace keeps its folder.
	jjtest.At(empty).Run(t, "workspace", "rename", "renamed")
	root, _, err = add(repo, "--name", "empty")
	check(t, root, err, "", empty+" holds workspace renamed; choose another name")
}

func TestRemove(t *testing.T) {
	t.Parallel()

	repo := jjtest.Init(t)
	const added = "with #1"
	path := repo.Add(t, added)
	clitest.WriteFile(t, filepath.Join(path, "new"), "unsaved")

	name, err := workspace.Remove(path, true, terminal.Streams{})
	check(t, name, err, added, "")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a dry run: %v", err)
	}

	name, err = workspace.Remove(path, false, terminal.Streams{})
	check(t, name, err, added, "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if saved := repo.Run(t, "file", "show", "-r", `heads(all()) & files("new")`, "new"); saved != "unsaved" {
		t.Errorf("the repository has %q", saved)
	}

	name, err = workspace.Remove(repo.Path, true, terminal.Streams{})
	check(t, name, err, "default", "")
}
