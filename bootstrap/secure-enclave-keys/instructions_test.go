package main

import (
	"os/exec"
	"strings"
	"testing"
)

// awkward is text that a shell reads as something else unless it is quoted well.
var awkward = []string{
	"", "plain", "/Users/me/.ssh/key", "two words", "it's", `"double"`, "$HOME", "`id`", `back\slash`, `\\`, "a;b", "*",
	"~", "é", "-n", "!x", "new\nline", `'"'`, "#x", "a=b", "$(id)", "tab\there",
}

func TestShellReadsQuotedTextBack(t *testing.T) {
	t.Parallel()

	for _, text := range awkward {
		for name, quote := range map[string]func(string) string{"shellQuote": shellQuote, "doubleQuote": doubleQuote} {
			if got := shell(t, "printf %s "+quote(text)); got != text {
				t.Errorf("%s(%q) is %s, which the shell reads as %q", name, text, quote(text), got)
			}
		}
	}
}

func TestShellQuoteLeavesAPlainWord(t *testing.T) {
	t.Parallel()

	const word = "/Users/me/.ssh/id_ecdsa-sk+1,2:3@4%5=6"
	if got := shellQuote(word); got != word {
		t.Errorf("got %s", got)
	}
}

// Git runs GIT_SSH_COMMAND with a shell, after the user's shell read the export line.
func TestInstructionsNameAHandleWithAnyPath(t *testing.T) {
	t.Parallel()

	for _, text := range awkward {
		handle := "/Users/" + text + "/.ssh/id_ecdsa_sk_rk_git"
		output := instructions(handle, gitKey.Text, hostsKey.Text, macosVersion{"27.2.1", 27})

		_, export, _ := strings.Cut(output, "\n  export ")
		got := shell(t, "export "+export+`eval "set -- $GIT_SSH_COMMAND"; printf '<%s>' "$@"`)

		want := "<ssh><-i><" + handle + "><-o><IdentitiesOnly=yes><-o><IdentityAgent=none>" +
			"<-o><SecurityKeyProvider=/usr/lib/ssh-keychain.dylib>"
		if got != want {
			t.Errorf("%q: Git would run %s; want %s", handle, got, want)
		}
	}
}

// shell returns what script prints.
func shell(t *testing.T, script string) string {
	t.Helper()

	output, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v: %s", script, err, output)
	}

	return string(output)
}
