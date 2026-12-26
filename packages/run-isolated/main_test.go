package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestMain(m *testing.M) {
	clitest.RunAs("run-isolated", main)
	os.Exit(m.Run())
}

func TestExtraDescriptor(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file, err := os.Create(filepath.Join(root, "outside"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})

	// Attempt a write as soon as the sandbox launcher takes over.
	if err := os.WriteFile(filepath.Join(root, "nono"), []byte("#!/bin/sh\n(echo leaked >&3) 2>/dev/null || :\necho started\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	check := exec.Command(clitest.Install(t), "--", "/bin/sh")
	check.Env = []string{"PATH=" + root, "TMPDIR=" + root}
	check.ExtraFiles = []*os.File{file}
	if out, err := check.CombinedOutput(); err != nil || string(out) != "started\n" {
		t.Fatalf("launcher: %q, %v", out, err)
	}
	if contents, err := os.ReadFile(file.Name()); err != nil || len(contents) != 0 {
		t.Errorf("inherited descriptor: %q, %v", contents, err)
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{nil, {"--"}, {"echo"}, {"echo", "--", "command"}, {"--", ""}} {
		if got := clitest.Run(newCommand(), args...); got.Status != 2 {
			t.Errorf("%q: %+v", args, got)
		}
	}
}

func TestChildPath(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]string{
		":.:bin:/one:/two words:../bin:": "/one:/two words",
		"":                               "/usr/bin:/bin",
		"::bin":                          "/usr/bin:/bin",
	} {
		if got := childPath(path); got != want {
			t.Errorf("childPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestSetupFailure(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "started")
	fake := filepath.Join(root, "nono")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho started > \"${0%/*}/started\"\nexit 73\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("TMPDIR", filepath.Join(root, "missing"))

	args := []string{"--", "/bin/sh", "-c", `echo payload`}
	if got := clitest.Run(newCommand(), args...); got.Status != 1 || got.Stdout != "" {
		t.Errorf("missing temp parent: %+v", got)
	}
	if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("started sandbox on setup failure: %v", err)
	}

	parent := filepath.Join(root, "temp")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", parent)
	if got := clitest.Run(newCommand(), args...); got.Status != 73 || got.Stdout != "" {
		t.Errorf("sandbox refused: %+v", got)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) > 0 {
		t.Errorf("after refusal: %v, %v", entries, err)
	}
}

// Policy queries also work where macOS will not nest a sandbox inside Nix.
func TestProfile(t *testing.T) {
	t.Parallel()

	control, work, temp := t.TempDir(), t.TempDir(), t.TempDir()
	file := filepath.Join(control, "profile.json")
	clitest.WriteFile(t, file, string(profile))
	for _, query := range [][]string{
		{"--path", "/private/tmp/other/report", "--op", "write"},
		{"--path", "/private/var/folders/other", "--op", "write"},
		{"--path", "/Users/example/project", "--op", "write"},
		{"--unix-socket", "/private/tmp/other/control.sock"},
		{"--host", "example.invalid"},
	} {
		args := append([]string{"why", "--profile", file, "--workdir", work, "--json"}, query...)
		cmd := exec.Command("nono", args...)
		// The profile grants $TMPDIR. Query it with the same private roots as runCheck.
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + control, "TMPDIR=" + temp, "PATH=" + childPath(os.Getenv("PATH"))}
		output, err := cmd.Output()
		var result struct{ Status string }
		if err != nil || json.Unmarshal(output, &result) != nil || result.Status != "denied" {
			t.Errorf("nono why %q: %s, %v", query, output, err)
		}
	}
}

// Run this outside the Nix build sandbox to exercise macOS enforcement.
func TestIsolation(t *testing.T) {
	if os.Getenv("NIX_BUILD_TOP") != "" {
		t.Skip("macOS cannot nest the check sandbox in the Nix build sandbox")
	}
	base := t.TempDir()
	project := filepath.Join(base, "project")
	parent := project + ",backup"
	for _, dir := range []string{project, parent} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tempLink := filepath.Join(base, "temp")
	if err := os.Symlink(parent, tempLink); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	nono, err := exec.LookPath("nono")
	if err != nil {
		t.Fatal(err)
	}
	path := project + ":" + filepath.Dir(nono) + ":/bin:/usr/bin"
	t.Setenv("PATH", ".::bin:"+path+":")
	t.Setenv("TMPDIR", tempLink)
	t.Setenv("NONO_ALLOW", project)
	t.Setenv("NONO_WRAPPER_DISABLE", "1")
	t.Setenv("GIT_DIR", project)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	t.Setenv("SSH_AUTH_SOCK", "fake")
	t.Setenv("TEST_CREDENTIAL", "fake")
	clitest.WriteFile(t, filepath.Join(project, ".nono", "profile.json"), "invalid overlay")
	clitest.WriteFile(t, filepath.Join(project, ".jj", "repo", "marker"), "original")
	clitest.WriteFile(t, filepath.Join(parent, "sibling"), "original")
	clitest.WriteFile(t, filepath.Join(parent, ".jj", "repo", "marker"), "ancestor")
	if err := os.WriteFile("check", []byte(`#!/bin/sh
set -eu
test "$1" = "--arg with spaces"
test "$PATH" = "$3"
test "$GIT_CONFIG_NOSYSTEM" = 1
if cat "$2" 2>/dev/null; then exit 7; fi
test -z "${NONO_ALLOW-}${GIT_DIR-}${SSH_AUTH_SOCK-}${TEST_CREDENTIAL-}"
test "$PWD" != "$HOME"
test "$TMPDIR" != "$HOME"
test "$PWD" != "$TMPDIR"
dir=$PWD
while test "$dir" != /; do
    if cat "$dir/.jj/repo/marker" 2>/dev/null; then exit 6; fi
    dir=$(dirname "$dir")
done
read -r fixture
echo "$fixture" > "$HOME/input"
cp "$HOME/input" "$TMPDIR/output"
cat "$TMPDIR/output"
echo diagnostic >&2
ln -s "$2" link
for outside in link ../../sibling; do
    if /bin/sh -c 'echo changed > "$1"' sh "$outside" 2>/dev/null; then exit 5; fi
done
exit 37
`), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := newCommand()
	cmd.SetIn(strings.NewReader("fixture\n"))
	marker := filepath.Join(project, ".jj", "repo", "marker")
	got := clitest.Run(cmd, "--", "./check", "--arg with spaces", marker, path)
	if got.Status != 37 || got.Stdout != "fixture\n" || !strings.Contains(got.Stderr, "diagnostic") {
		t.Errorf("check: %+v", got)
	}
	for _, file := range []string{marker, filepath.Join(parent, "sibling")} {
		if contents, err := os.ReadFile(file); err != nil || string(contents) != "original" {
			t.Errorf("outside file %s: %q, %v", file, contents, err)
		}
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 2 {
		t.Errorf("after return: %v, %v", entries, err)
	}
}

func TestExecutableWithEquals(t *testing.T) {
	if os.Getenv("NIX_BUILD_TOP") != "" {
		t.Skip("macOS cannot nest sandboxes")
	}
	bin := filepath.Join(t.TempDir(), "project=dev")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "check"), []byte("#!/bin/sh\necho selected\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, args := range [][]string{{"--", filepath.Join(bin, "check")}, {"--", "check", "/bin/echo", "wrong"}} {
		if got := clitest.Run(newCommand(), args...); got.Status != 0 || got.Stdout != "selected\n" {
			t.Errorf("%q: %+v", args, got)
		}
	}
}

func TestReadOnlyFixture(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	outside := filepath.Join(other, "untouched")
	if err := os.Mkdir(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", root)
	fake := filepath.Join(other, "nono")
	t.Setenv("PATH", other+":/bin:/usr/bin")
	for _, exit := range []struct {
		code   string
		status int
	}{{"0", 0}, {"37", 37}} {
		script := `#!/bin/sh
set -eu
mkdir data
echo fixture > data/file
ln -s "${0%/*}/untouched" data/link
chmod 0555 data
exit ` + exit.code + "\n"
		if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		if got := clitest.Run(newCommand(), "--", "/bin/sh"); got.Status != exit.status || strings.Contains(got.Stderr, "permission denied") {
			t.Errorf("status %d: %+v", exit.status, got)
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
			t.Errorf("after cleanup: %v, %v", entries, err)
		}
		if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 {
			t.Fatalf("outside dir: %v, %v", info, err)
		}
	}
}
