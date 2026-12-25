package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPublicKey(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "key.pub")

	for _, k := range []fakeKey{gitKey, hostsKey, otherKey} {
		for _, content := range []string{k.Text, k.Text + "\n", k.Text + " a comment\nanother line\n", k.Text + "\r\n"} {
			write(t, path, content)
			if got, err := readPublicKey(path); err != nil || got != (publicKey{k.Text, k.Fingerprint}) {
				t.Errorf("%q: got %+v, %v", content, got, err)
			}
		}
	}

	for _, content := range []string{
		"",
		"\n" + gitKey.Text,
		"ecdsa-sha2-nistp256",
		"ecdsa-sha2-nistp256 not-base64!",
		"ecdsa-sha2-nistp256 AAAA",
		"ssh-ed25519 " + hostsKey.Text[len("ecdsa-sha2-nistp256 "):], // Another type than the key's.
	} {
		write(t, path, content)
		if got, err := readPublicKey(path); err == nil {
			t.Errorf("%q: got %+v", content, got)
		}
	}
}

// The flake check sets these to the handles that Home Manager configures SSH with, so
// the program installs them there.
func TestInstallsWhereSSHIsConfigured(t *testing.T) {
	t.Parallel()

	for label, variable := range map[string]string{
		gitLabel:   "CONFIGURED_GIT_HANDLE",
		hostsLabel: "CONFIGURED_HOSTS_HANDLE",
	} {
		configured, ok := os.LookupEnv(variable)
		if !ok {
			t.Skipf("%s is set only by the flake check", variable)
		}

		if got := (mac{home: os.Getenv("CONFIGURED_HOME")}).keyFor(label).handle; got != configured {
			t.Errorf("the %s handle is installed at %s, but SSH uses %s", label, got, configured)
		}
	}
}
