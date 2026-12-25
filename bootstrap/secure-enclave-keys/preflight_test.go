package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// files returns the path and mode of everything in the home directory of f.
func (f fixture) files(t *testing.T) []string {
	t.Helper()

	var files []string
	if err := filepath.WalkDir(f.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()
		files = append(files, path+" "+info.Mode().String())

		return err
	}); err != nil {
		t.Fatal(err)
	}

	return files
}

// hasCreated reports whether the last run tried to create an identity.
func (f fixture) hasCreated(t *testing.T) bool {
	t.Helper()

	return slices.ContainsFunc(f.ran(t), func(line string) bool { return strings.Contains(line, "create-") })
}

func TestCreatesNothingOnAMacItCannotFinish(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}

	gitOnly := []fakeIdentity{gitIdentity}
	sshDir := func(block func(t *testing.T, ssh string)) func(t *testing.T, f *fixture) {
		return func(t *testing.T, f *fixture) {
			t.Helper()

			blockSSH(0o700)(t, f)
			block(t, filepath.Join(f.home, ".ssh"))
		}
	}

	for name, tt := range map[string]struct {
		fake  fakeMac
		block func(t *testing.T, f *fixture)
		want  string // DIR stands for ~/.ssh.
	}{
		"no ssh-keygen": {
			fakeMac{},
			func(_ *testing.T, f *fixture) { f.sshKeygen = "/missing/ssh-keygen" },
			"cannot export a key without /missing/ssh-keygen, which is part of macOS (stat /missing/ssh-keygen: no such " +
				"file or directory); update macOS, then rerun",
		},
		"no provider": {
			fakeMac{},
			func(_ *testing.T, f *fixture) { f.provider = "/missing/ssh-keychain.dylib" },
			"cannot export a key without /missing/ssh-keychain.dylib, which is part of macOS (",
		},
		"no fingerprint of the identity it has": {
			fakeMac{Identities: gitOnly, HasNoFingerprints: true},
			func(*testing.T, *fixture) {},
			"cannot read the SSH fingerprint of the git identity",
		},
		"no temporary directory": {
			fakeMac{},
			func(t *testing.T, f *fixture) { t.Helper(); remove(t, f.tempRoot) },
			"cannot create a temporary directory (",
		},
		"a home it cannot write": {
			fakeMac{},
			func(t *testing.T, f *fixture) { t.Helper(); lock(t, f.home) },
			"cannot create DIR (mkdir DIR: permission denied); make DIR a directory you can write to, then rerun",
		},
		"a file for ~/.ssh": {
			fakeMac{},
			func(t *testing.T, f *fixture) { t.Helper(); write(t, filepath.Join(f.home, ".ssh"), "") },
			"cannot create DIR (mkdir DIR: file exists)",
		},
		"a ~/.ssh it cannot write": {
			fakeMac{},
			sshDir(lock),
			"cannot install the handle at DIR/id_ecdsa_sk_rk_git (open DIR/id_ecdsa_sk_rk_git.pub.new: permission denied); " +
				"make DIR writable, then rerun",
		},
		"a directory for the handle": {
			fakeMac{Identities: gitOnly},
			sshDir(func(t *testing.T, ssh string) { t.Helper(); mkdir(t, filepath.Join(ssh, "id_ecdsa_sk_rk_hosts")) }),
			"cannot install the handle at DIR/id_ecdsa_sk_rk_hosts (DIR/id_ecdsa_sk_rk_hosts is a directory)",
		},
		"a directory for the public key": {
			fakeMac{},
			sshDir(func(t *testing.T, ssh string) { t.Helper(); mkdir(t, filepath.Join(ssh, "id_ecdsa_sk_rk_hosts.pub")) }),
			"cannot install the handle at DIR/id_ecdsa_sk_rk_hosts (DIR/id_ecdsa_sk_rk_hosts.pub is a directory)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tt.fake)
			tt.block(t, &f)
			before := f.files(t)

			f.refuse(t, strings.ReplaceAll(tt.want, "DIR", filepath.Join(f.home, ".ssh")))
			if f.hasCreated(t) {
				t.Errorf("ran %q", f.ran(t))
			}
			if after := f.files(t); !slices.Equal(after, before) {
				t.Errorf("home holds %q; it held %q", after, before)
			}
		})
	}
}

// lock makes the directory at path read-only until the test ends.
func lock(t *testing.T, path string) {
	t.Helper()

	if err := os.Chmod(path, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
}

func mkdir(t *testing.T, path string) {
	t.Helper()

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestPreflightLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(t *testing.T, f *fixture){
		"without ~/.ssh": func(*testing.T, *fixture) {},
		"with ~/.ssh":    blockSSH(0o755),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The step right after it fails, so what it left would still be there.
			f := newFixture(t, fakeMac{CreateFails: true})
			prepare(t, &f)
			before := f.files(t)

			f.refuse(t, "cannot create the Secure Enclave git identity")
			if after := f.files(t); !slices.Equal(after, before) {
				t.Errorf("home holds %q; it held %q", after, before)
			}
		})
	}
}

func TestPreflightPassesAMacThatWorks(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(t *testing.T, f *fixture){
		"before macOS 27, whose library may be only in the shared cache": func(t *testing.T, f *fixture) {
			t.Helper()

			f.set(t, fakeMac{Version: "26.7.1", ExportsOnlyOne: true})
			f.provider = "/missing/ssh-keychain.dylib"
		},
		"no identities, and no list of their fingerprints": func(t *testing.T, f *fixture) {
			t.Helper()

			f.set(t, fakeMac{HasNoFingerprintsYet: true})
		},
		"files that an earlier run left": func(t *testing.T, f *fixture) {
			t.Helper()

			f.installOld(t, "git", otherKey)
			write(t, f.keyFor("git").handle+".new", "left behind")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, fakeMac{})
			prepare(t, &f)
			f.give(t)
			f.checkInstalled(t, "git", gitKey)
		})
	}
}

// A rerun prints the keys however little else works.
func TestPrintsCurrentKeysWithoutPreflight(t *testing.T) {
	t.Parallel()

	f := newFixture(t, both)
	f.installOld(t, "git", gitKey)
	f.installOld(t, "hosts", hostsKey)
	lock(t, filepath.Join(f.home, ".ssh"))
	remove(t, f.tempRoot)
	f.sshKeygen, f.provider = "/missing/ssh-keygen", "/missing/ssh-keychain.dylib"

	if stdout := f.give(t); !strings.Contains(stdout, gitKey.Text) || !strings.Contains(stdout, hostsKey.Text) {
		t.Errorf("got %s", stdout)
	}
}
