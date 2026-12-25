package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fixture is a Mac whose tools are stand-ins that act on a fake one.
type fixture struct {
	mac
	fakeDir string
	tools   string
}

// macOf returns the Mac whose tools are the stand-ins in tools, which act on the fake
// Mac in dir.
func macOf(dir, tools string) mac {
	return mac{
		home:      filepath.Join(dir, "home"),
		tempRoot:  filepath.Join(dir, "temp"),
		scAuth:    filepath.Join(tools, "sc_auth"),
		sshKeygen: filepath.Join(tools, "ssh-keygen"),
		swVers:    filepath.Join(tools, "sw_vers"),
		provider:  filepath.Join(tools, "ssh-keychain.dylib"),
		environ: append(os.Environ(), fakeMacVariable+"="+dir,
			"SSH_AUTH_SOCK=/not/used", "SSH_ASKPASS=/not/used", "SSH_ASKPASS_REQUIRE=never"),
		exportLimit: 30 * time.Second,
	}
}

func newFixture(t *testing.T, fake fakeMac) fixture {
	t.Helper()

	dir := t.TempDir()
	tools := installStandIns(t, "sc_auth", "secure-enclave-keys", "ssh-keygen", "sw_vers")
	f := fixture{macOf(dir, tools), dir, tools}
	write(t, f.provider, "")
	for _, dir := range []string{f.home, f.tempRoot} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.set(t, fake)

	return f
}

// set replaces the fake Mac, and keeps what is installed in its home.
func (f fixture) set(t *testing.T, fake fakeMac) {
	t.Helper()

	if err := fake.save(f.fakeDir); err != nil {
		t.Fatal(err)
	}
}

// identities returns the labels of the fake Mac's identities.
func (f fixture) identities(t *testing.T) []string {
	t.Helper()

	fake, err := loadFakeMac(f.fakeDir)
	if err != nil {
		t.Fatal(err)
	}

	var labels []string
	for _, id := range fake.Identities {
		labels = append(labels, id.Label)
	}

	return labels
}

// give gives f its keys and returns what it prints. The program must succeed.
func (f fixture) give(t *testing.T) string {
	t.Helper()

	status, stdout, stderr := f.run(t.Context(), t)
	if status != 0 || stderr != "" {
		t.Fatalf("got status %d and stderr %q", status, stderr)
	}

	return stdout
}

// refuse checks that the program fails with one line that holds each of parts.
func (f fixture) refuse(t *testing.T, parts ...string) {
	t.Helper()

	status, stdout, stderr := f.run(t.Context(), t)
	if status != 1 || stdout != "" {
		t.Errorf("got status %d and stdout %q; want 1 and none", status, stdout)
	}

	line, isLine := strings.CutSuffix(stderr, "\n")
	if !isLine || strings.Contains(line, "\n") || !strings.HasPrefix(line, "secure-enclave-keys: ") {
		t.Errorf("stderr is not one line of the program: %q", stderr)
	}
	for _, part := range parts {
		if !strings.Contains(line, part) {
			t.Errorf("got %q\nwithout %q", line, part)
		}
	}
}

// run runs the program, which must leave no temporary file, and starts a new log.
func (f fixture) run(ctx context.Context, t *testing.T, args ...string) (status int, stdout, stderr string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(f.fakeDir, "log"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var out, err strings.Builder
	status = run(ctx, f.mac, args, &out, &err)

	f.checkNoTemporaryFiles(t)

	return status, out.String(), err.String()
}

func (f fixture) checkNoTemporaryFiles(t *testing.T) {
	t.Helper()

	if left, _ := filepath.Glob(filepath.Join(f.tempRoot, "*")); len(left) > 0 {
		t.Errorf("left temporary files: %q", left)
	}
}

// ran returns the command lines of the tools that the last run started.
func (f fixture) ran(t *testing.T) []string {
	t.Helper()

	return strings.Split(strings.TrimSuffix(read(t, filepath.Join(f.fakeDir, "log")), "\n"), "\n")
}

// hasExported reports whether the last run exported the handles.
func (f fixture) hasExported(t *testing.T) bool {
	t.Helper()

	return slices.Contains(f.ran(t), "ssh-keygen -w "+f.provider+" -K -N ")
}

// checkInstalled checks the handle installed under label and its public key.
func (f fixture) checkInstalled(t *testing.T, label string, k fakeKey) {
	t.Helper()

	handle := f.keyFor(label).handle
	if got := read(t, handle); got != handleOf(k) {
		t.Errorf("the %s handle is %q", label, got)
	}
	if got := read(t, handle+".pub"); got != k.Text+" ssh:\n" {
		t.Errorf("the %s public key is %q", label, got)
	}
	checkMode(t, handle, 0o600)
	checkMode(t, handle+".pub", 0o644)
	checkMode(t, filepath.Dir(handle), 0o700)
}

// installOld installs a handle under label whose public key is k's.
func (f fixture) installOld(t *testing.T, label string, k fakeKey) {
	t.Helper()

	handle := f.keyFor(label).handle
	if err := os.MkdirAll(filepath.Dir(handle), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, handle, "old handle")
	write(t, handle+".pub", k.Text+" a comment\n")
}

// checkNothingInstalled checks that home has no .ssh.
func (f fixture) checkNothingInstalled(t *testing.T) {
	t.Helper()

	if _, err := os.Lstat(filepath.Join(f.home, ".ssh")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("~/.ssh was created: %v", err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Errorf("%s has mode %v; want %v", path, info.Mode().Perm(), want)
	}
}

// both is a Mac on macOS 27 or later that has both identities.
var both = fakeMac{Identities: []fakeIdentity{gitIdentity, hostsIdentity}}

func TestCommandLine(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		args           []string
		status         int
		stdout, stderr string
	}{
		"help":       {[]string{"--help"}, 0, usage, ""},
		"short help": {[]string{"-h", "more"}, 0, usage, ""},
		"unknown option": {
			[]string{"--name", "Personal Laptop"},
			1, "",
			"secure-enclave-keys: unknown argument --name; see bootstrap/secure-enclave-keys.sh --help\n",
		},
		"unknown words": {
			[]string{"it's me", "--help"},
			1, "",
			`secure-enclave-keys: unknown argument 'it'"'"'s me'; see bootstrap/secure-enclave-keys.sh --help` + "\n",
		},
		"empty argument": {
			[]string{""},
			1, "",
			"secure-enclave-keys: unknown argument ''; see bootstrap/secure-enclave-keys.sh --help\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, fakeMac{})
			status, stdout, stderr := f.run(t.Context(), t, tt.args...)
			if status != tt.status || stdout != tt.stdout || stderr != tt.stderr {
				t.Errorf("got %d, %q, %q; want %d, %q, %q", status, stdout, stderr, tt.status, tt.stdout, tt.stderr)
			}
			if log := read(t, filepath.Join(f.fakeDir, "log")); log != "" {
				t.Errorf("ran %q", log)
			}
		})
	}
}

func TestGivesAFreshMacBothKeys(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeMac{})
	stdout := f.give(t)

	if want := []string{
		"sw_vers -productVersion",
		"sc_auth list-ctk-identities",
		"sc_auth create-ctk-identity -l git -k p-256-ne -t none",
		"sc_auth create-ctk-identity -l hosts -k p-256-ne -t none",
		"sc_auth list-ctk-identities",
		"sc_auth list-ctk-identities -t ssh",
		"ssh-keygen -w " + f.provider + " -K -N ",
	}; !slices.Equal(f.ran(t), want) {
		t.Errorf("ran %q; want %q", f.ran(t), want)
	}
	f.checkInstalled(t, "git", gitKey)
	f.checkInstalled(t, "hosts", hostsKey)

	want := `This Mac's Secure Enclave git key, for GitHub:

  ` + gitKey.Text + `

Add it on GitHub at https://github.com/settings/ssh/new twice, once as an
Authentication Key and once as a Signing Key, each with a title you choose
for this Mac.

This Mac's Secure Enclave hosts key, for SSH logins to every other host:

  ` + hostsKey.Text + `

Add it to ~/.ssh/authorized_keys on each machine this Mac should log in to,
as one line ending in a comment that names this Mac, such as
hosts@personal-laptop.

Until Home Manager configures SSH, run this in the shell used for the install:

  export GIT_SSH_COMMAND="ssh -i ` + f.home + `/.ssh/id_ecdsa_sk_rk_git -o IdentitiesOnly=yes -o IdentityAgent=none -o SecurityKeyProvider=/usr/lib/ssh-keychain.dylib"
`
	if stdout != want {
		t.Errorf("got\n%s\nwant\n%s", stdout, want)
	}

	// A rerun only prints, so it works with the screen locked too.
	locked := both
	locked.ExportIsLocked = true
	f.set(t, locked)
	if again := f.give(t); again != stdout || f.hasExported(t) {
		t.Errorf("a rerun ran %q and printed\n%s", f.ran(t), again)
	}
}

func TestFailedExportKeepsTheIdentitiesForARerun(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeMac{ExportIsLocked: true})
	f.refuse(t, "cannot export the git key's handle; unlock the screen and rerun. If it fails with the screen unlocked, "+
		"delete the identity (sc_auth delete-ctk-identity -h "+gitIdentity.Hash+") and rerun")
	f.checkNothingInstalled(t)

	if got := f.identities(t); !slices.Equal(got, []string{"git", "hosts"}) {
		t.Fatalf("the identities are %q", got)
	}

	f.set(t, both)
	f.give(t)
	if slices.ContainsFunc(f.ran(t), func(line string) bool { return strings.Contains(line, "create-") }) {
		t.Errorf("the rerun ran %q", f.ran(t))
	}
	f.checkInstalled(t, "git", gitKey)
	f.checkInstalled(t, "hosts", hostsKey)
}

func TestReplacesOnlyAStaleHandle(t *testing.T) {
	t.Parallel()

	for name, spoil := range map[string]func(t *testing.T, handle string){
		"another key's":       func(t *testing.T, handle string) { t.Helper(); write(t, handle+".pub", otherKey.Text+"\n") },
		"no public key":       func(t *testing.T, handle string) { t.Helper(); remove(t, handle+".pub") },
		"no handle":           func(t *testing.T, handle string) { t.Helper(); remove(t, handle) },
		"an empty public key": func(t *testing.T, handle string) { t.Helper(); write(t, handle+".pub", "") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, both)
			f.installOld(t, "git", gitKey)
			f.installOld(t, "hosts", hostsKey)
			spoil(t, f.keyFor("git").handle)

			f.give(t)
			f.checkInstalled(t, "git", gitKey)
			if got := read(t, f.keyFor("hosts").handle); got != "old handle" {
				t.Errorf("the current hosts handle was replaced by %q", got)
			}
		})
	}
}

func remove(t *testing.T, path string) {
	t.Helper()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestInstallsOverWhatAnEarlierRunLeft(t *testing.T) {
	t.Parallel()

	f := newFixture(t, both)
	f.installOld(t, "git", otherKey)
	f.installOld(t, "hosts", hostsKey)
	write(t, f.keyFor("git").handle+".new", strings.Repeat("left behind\n", 100))

	f.give(t)
	f.checkInstalled(t, "git", gitKey)
}

// A public key that is installed without its handle would make the handle look current
// to the next run.
func TestReplacesAHandleAnEarlierRunCouldNot(t *testing.T) {
	t.Parallel()

	f := newFixture(t, both)
	f.installOld(t, "git", otherKey)
	f.installOld(t, "hosts", hostsKey)
	handle := f.keyFor("git").handle

	// The handle can be read but not replaced.
	chflags(t, "uchg", handle)
	t.Cleanup(func() { chflags(t, "nouchg", handle) })
	f.refuse(t, "cannot install the handle at "+handle+" (")

	chflags(t, "nouchg", handle)
	f.give(t)
	f.checkInstalled(t, "git", gitKey)
}

// chflags changes the flags of the file at path, such as uchg, which locks it.
func chflags(t *testing.T, flags, path string) {
	t.Helper()

	if output, err := exec.Command("/usr/bin/chflags", flags, path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}

func TestWritesThroughNoSymlink(t *testing.T) {
	t.Parallel()

	f := newFixture(t, both)
	f.installOld(t, "git", otherKey)
	victim := filepath.Join(f.home, "victim")
	write(t, victim, "untouched")
	if err := os.Symlink(victim, f.keyFor("git").handle+".new"); err != nil {
		t.Fatal(err)
	}

	f.refuse(t, "cannot install the handle at "+f.keyFor("git").handle+" (")
	if got := read(t, victim); got != "untouched" {
		t.Errorf("the link's target holds %q", got)
	}
}

func TestExportThatFailsLeavesTheInstalledFiles(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		fake  fakeMac
		stale string
		want  string
	}{
		"another key": {
			fakeMac{Identities: both.Identities, ExportsOtherKey: true},
			"git",
			"the exported key does not match the git identity (" + gitKey.Fingerprint + "); left HANDLE unchanged. " +
				"Delete the identity (sc_auth delete-ctk-identity -h " + gitIdentity.Hash + ") and rerun",
		},
		"a locked screen": {
			fakeMac{Identities: both.Identities, ExportIsLocked: true},
			"hosts",
			"cannot export the hosts key's handle; unlock the screen and rerun. If it fails with the screen unlocked, " +
				"delete the identity (sc_auth delete-ctk-identity -h " + hostsIdentity.Hash + ") and rerun",
		},
		"no handle": {
			fakeMac{Identities: both.Identities, ExportsNoHandle: true},
			"git",
			"cannot export the git key's handle; unlock the screen and rerun.",
		},
		"one unnamed key on macOS 27": {
			fakeMac{Identities: both.Identities, ExportsOnlyOne: true},
			"git",
			"ssh-keygen -K exported only one Secure Enclave key, unnamed, as releases before macOS 27 do, though sw_vers " +
				"reports a later one; make sure /usr/bin/ssh-keygen is macOS's own, then rerun",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tt.fake)
			f.installOld(t, "git", gitKey)
			f.installOld(t, "hosts", hostsKey)
			f.installOld(t, tt.stale, otherKey)

			handle := f.keyFor(tt.stale).handle
			f.refuse(t, strings.ReplaceAll(tt.want, "HANDLE", handle))
			if got := read(t, handle) + read(t, handle+".pub"); got != "old handle"+otherKey.Text+" a comment\n" {
				t.Errorf("the installed files hold %q", got)
			}
		})
	}
}

func TestStopsAnExportThatHangs(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeMac{Identities: both.Identities, ExportHangs: true})
	f.exportLimit = 2 * time.Second
	f.refuse(t, "cannot export the git key's handle; unlock the screen and rerun")
	f.checkNothingInstalled(t)
	f.checkExportStopped(t)
}

func TestInterruptStopsTheToolAndPrintsNothing(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeMac{Identities: both.Identities, ExportHangs: true})

	// Only a process of its own can be sent the signal of Ctrl-C.
	var output strings.Builder
	cmd := exec.CommandContext(t.Context(), filepath.Join(f.tools, "secure-enclave-keys"))
	cmd.Env = f.environ
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	pid := filepath.Join(f.fakeDir, "pid")
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && !isFile(pid); {
		time.Sleep(10 * time.Millisecond)
	}
	interrupted := time.Now()
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	if status := cmd.ProcessState.ExitCode(); status != 130 || output.String() != "" {
		t.Errorf("got status %d and output %q; want 130 and none", status, output.String())
	}
	if waited := time.Since(interrupted); waited > f.exportLimit/2 {
		t.Errorf("stopped only after %v", waited)
	}
	f.checkNoTemporaryFiles(t)
	f.checkNothingInstalled(t)
	f.checkExportStopped(t)
}

// checkExportStopped checks that the export that hung no longer runs.
func (f fixture) checkExportStopped(t *testing.T) {
	t.Helper()

	pid, err := strconv.Atoi(read(t, filepath.Join(f.fakeDir, "pid")))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the export still runs: %v", err)
	}
}

func TestGivesOnlyTheGitKeyBeforeMacOS27(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeMac{Version: "26.7.1", ExportsOnlyOne: true})
	stdout := f.give(t)

	if got := f.identities(t); !slices.Equal(got, []string{"git"}) {
		t.Errorf("the identities are %q", got)
	}
	f.checkInstalled(t, "git", gitKey)
	if _, err := os.Lstat(f.keyFor("hosts").handle); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a hosts handle was installed: %v", err)
	}
	for _, want := range []string{"\n  " + gitKey.Text + "\n", `
This Mac runs macOS 26.7.1, which exposes only one Secure Enclave key to
SSH. The hosts key, for SSH logins to every other host, needs macOS 27 or
later; update macOS, then rerun this script to create it.

Until Home Manager configures SSH, `} {
		if !strings.Contains(stdout, want) {
			t.Errorf("got\n%s\nwithout\n%s", stdout, want)
		}
	}

	only := fakeMac{Version: "26.7.1", ExportsOnlyOne: true, Identities: []fakeIdentity{gitIdentity}}
	f.set(t, only)
	if again := f.give(t); again != stdout || f.hasExported(t) {
		t.Errorf("a rerun ran %q and printed\n%s", f.ran(t), again)
	}

	f.installOld(t, "git", otherKey)
	f.give(t)
	f.checkInstalled(t, "git", gitKey)
}

func TestKeepsAnIdentityTheMacHas(t *testing.T) {
	t.Parallel()

	// A Common Name with a character of several bytes is one column wide.
	git := gitIdentity
	git.CommonName = "Git - Café Mac - Secure Enclave"
	f := newFixture(t, fakeMac{Identities: []fakeIdentity{git}})
	f.give(t)

	if got := f.identities(t); !slices.Equal(got, []string{"git", "hosts"}) {
		t.Errorf("the identities are %q", got)
	}
	f.checkInstalled(t, "git", gitKey)
	f.checkInstalled(t, "hosts", hostsKey)
}

func TestRefusesAMacItCannotHandle(t *testing.T) {
	t.Parallel()

	const others = "this Mac has Secure Enclave identities other than one each labeled git and hosts, and this script " +
		`handles only those; list them with sc_auth list-ctk-identities and see docs/ssh.md, "Procedures"`
	another := func(label string) fakeIdentity { return fakeIdentity{label, "ABCDEF", "Another", otherKey} }

	for name, tt := range map[string]struct {
		fake fakeMac
		want string
	}{
		"another tool's identity":   {fakeMac{Identities: []fakeIdentity{another("other-tool")}}, others},
		"an earlier git identity":   {fakeMac{Identities: []fakeIdentity{another("git-personal")}}, others},
		"a second git identity":     {fakeMac{Identities: []fakeIdentity{gitIdentity, another("git")}}, others},
		"a label that begins alike": {fakeMac{Identities: []fakeIdentity{gitIdentity, another("hosts 2")}}, others},
		"a hosts identity before macOS 27": {
			fakeMac{Version: "26.7.1", Identities: both.Identities},
			"this Mac has a Secure Enclave hosts identity, but macOS 26.7.1 exposes only one Secure Enclave key to SSH, so " +
				"the git key cannot work beside it; delete it (sc_auth delete-ctk-identity -h " + hostsIdentity.Hash +
				") or update to macOS 27 or later, then rerun",
		},
		"an unknown version": {
			fakeMac{Version: "a b"},
			"cannot read the macOS version from sw_vers -productVersion, which printed 'a b'; " +
				"make it print a version such as 27.2.1, then rerun",
		},
		"sc_auth that cannot list": {
			fakeMac{ListFails: true},
			"cannot list Secure Enclave identities (sc_auth: error -25300 (stand-in failure)); " +
				"make sc_auth list-ctk-identities work in this terminal, then rerun",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tt.fake)
			f.refuse(t, tt.want)
			f.checkNothingInstalled(t)
			for _, line := range f.ran(t) {
				if strings.Contains(line, "create-") || strings.Contains(line, "-K") {
					t.Errorf("ran %q", line)
				}
			}
		})
	}
}

func TestReportsAnIdentityItCannotUse(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		fake fakeMac
		want string // HANDLE stands for the git handle.
	}{
		"sc_auth that cannot create": {
			fakeMac{CreateFails: true},
			"cannot create the Secure Enclave git identity (sc_auth: error -25300 " +
				"(stand-in failure)); fix what sc_auth reports, then rerun",
		},
		"one that is not listed after it is created": {
			fakeMac{CreateIsLost: true},
			"created the Secure Enclave identities, but sc_auth does not list exactly git and hosts; " +
				"see what sc_auth list-ctk-identities lists, then rerun",
		},
		"one without a fingerprint": {
			fakeMac{Identities: both.Identities, HasNoFingerprints: true},
			"cannot read the SSH fingerprint of the git identity from sc_auth list-ctk-identities -t ssh; delete the " +
				"identity (sc_auth delete-ctk-identity -h " + gitIdentity.Hash + "), HANDLE, and HANDLE.pub, then rerun and " +
				"add the new key where the old one was",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tt.fake)
			f.refuse(t, strings.ReplaceAll(tt.want, "HANDLE", f.keyFor("git").handle))
			f.checkNothingInstalled(t)
			if f.hasExported(t) {
				t.Error("exported the handles")
			}
		})
	}
}

func TestReportsAPathItCannotUse(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}

	for name, tt := range map[string]struct {
		block func(t *testing.T, f *fixture)
		want  string // SSH stands for ~/.ssh and TEMP for the directory of temporary files.
	}{
		"a missing temporary directory": {
			func(t *testing.T, f *fixture) { t.Helper(); remove(t, f.tempRoot) },
			"cannot create a temporary directory (stat TEMP: no such file or directory); " +
				"set TMPDIR to a writable directory, then rerun",
		},
		"a file for ~/.ssh": {
			func(t *testing.T, f *fixture) { t.Helper(); write(t, filepath.Join(f.home, ".ssh"), "") },
			"cannot create SSH (mkdir SSH: file exists); make SSH a directory you can write to, then rerun",
		},
		"a ~/.ssh it cannot write": {
			blockSSH(0o500),
			"cannot install the handle at SSH/id_ecdsa_sk_rk_git (open SSH/id_ecdsa_sk_rk_git.pub.new: permission denied); " +
				"make SSH writable, then rerun",
		},
		"a ~/.ssh it cannot search": {
			blockSSH(0),
			"cannot install the handle at SSH/id_ecdsa_sk_rk_git (open SSH/id_ecdsa_sk_rk_git.pub.new: permission denied); " +
				"make SSH writable, then rerun",
		},
		"no home": {
			func(t *testing.T, f *fixture) { t.Helper(); f.home = "" },
			"HOME is not set; set it to your home directory, then rerun",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, both)
			ssh := filepath.Join(f.home, ".ssh")
			tt.block(t, &f)
			f.refuse(t, strings.NewReplacer("SSH/", ssh+"/", "SSH ", ssh+" ", "SSH:", ssh+":", "TEMP", f.tempRoot).Replace(tt.want))
		})
	}
}

// blockSSH returns the function that creates ~/.ssh with mode until the test ends.
func blockSSH(mode os.FileMode) func(t *testing.T, f *fixture) {
	return func(t *testing.T, f *fixture) {
		t.Helper()

		ssh := filepath.Join(f.home, ".ssh")
		if err := os.Mkdir(ssh, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(ssh, 0o700) })
	}
}
