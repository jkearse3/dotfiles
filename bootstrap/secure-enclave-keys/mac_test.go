package main

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestThisMacRunsMacOSTools(t *testing.T) {
	t.Setenv("PATH", "/not/used")
	t.Setenv("HOME", "/Users/someone")

	m := thisMac()
	if m.home != "/Users/someone" {
		t.Errorf("home is %q", m.home)
	}

	// sc_auth is a script, so the programs it runs come from this PATH.
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `echo "$PATH"`)
	cmd.Env = m.environ
	if path, err := cmd.Output(); err != nil || string(path) != "/usr/bin:/bin:/usr/sbin:/sbin\n" {
		t.Errorf("the tools' PATH is %q, %v", path, err)
	}

	if m.provider != "/usr/lib/ssh-keychain.dylib" {
		t.Errorf("the provider is %s", m.provider)
	}
	for _, tool := range []string{m.scAuth, m.sshKeygen, m.swVers} {
		if info, err := os.Stat(tool); err != nil || info.Mode()&0o111 == 0 {
			t.Errorf("%s is not a program of this Mac: %v", tool, err)
		}
	}
}

func TestToolOutput(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct{ tool, script, want, wantErr string }{
		"output":           {"/bin/sh", "echo out; echo ignored >&2", "out\n", ""},
		"error":            {"/bin/sh", "echo out; printf 'a\\n  b\\n' >&2; exit 1", "", "cause (sh: a b); next"},
		"error of its own": {"/bin/sh", "echo 'sh: a' >&2; exit 1", "", "cause (sh: a); next"},
		"only a status":    {"/bin/sh", "exit 3", "", "cause (sh: exit status 3); next"},
		"no tool": {
			"/missing/tool", "", "",
			"cause (tool: fork/exec /missing/tool: no such file or directory); next",
		},
	} {
		got, err := mac{}.toolOutput(t.Context(), "cause", "next", tt.tool, "-c", tt.script)
		if err == nil {
			err = errors.New("")
		}
		if got != tt.want || err.Error() != tt.wantErr {
			t.Errorf("%s: got %q, %v; want %q, %s", name, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestParseVersion(t *testing.T) {
	t.Parallel()

	for text, exposesEveryKey := range map[string]bool{
		"15.6": false, "26": false, "26.7.1": false, "27": true, "27.0": true, "27.2.1": true, "100.1": true,
	} {
		version, err := parseVersion(text)
		if err != nil || version.text != text || version.exposesEveryKey() != exposesEveryKey {
			t.Errorf("%q: got %+v, %v; want exposesEveryKey %t", text, version, err, exposesEveryKey)
		}
	}

	for _, text := range []string{"", ".1", "unknown", "27beta", "-27", "+27", "2 7"} {
		if version, err := parseVersion(text); err == nil {
			t.Errorf("%q: got %+v", text, version)
		}
	}
}

func TestParseIdentities(t *testing.T) {
	t.Parallel()

	const header = "Key Type Public Key Hash Prot Label       Common Name Valid \n"

	for name, tt := range map[string]struct {
		table string
		want  []identity
	}{
		"none": {header, nil},
		"several, after other lines": {
			"a notice\n\n" + header +
				"p-256-ne AA11            none git         git         YES   \n" +
				"\n" +
				"p-256-ne BB22            bio  two  words  hosts       YES   \n",
			[]identity{{"git", "AA11"}, {"two  words", "BB22"}},
		},
		"characters of several bytes": {
			header + "p-256-ne AA11            none café 日本語    git         YES   \n",
			[]identity{{"café 日本語", "AA11"}},
		},
		"a short row": {header + "p-256-ne AA11            none git", []identity{{"git", "AA11"}}},
		"a cut row":   {header + "p-256-ne", []identity{{"", ""}}},
	} {
		if got, err := parseIdentities(tt.table); err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tt.want)
		}
	}
}

func TestParseIdentitiesNeedsTheHeader(t *testing.T) {
	t.Parallel()

	for _, table := range []string{
		"",
		"no identities\n",
		"p-256-ne AA11 none git git\n",
		"Key Type Public Key Hash Prot Label\n",
		"Key Type Label Common Name Public Key Hash Prot\n", // Columns in another order.
	} {
		identities, err := parseIdentities(table)
		if err == nil || !strings.Contains(err.Error(), "lacks its column headers") {
			t.Errorf("%q: got %q, %v", table, identities, err)
		}
	}
}
