package main

import (
	"fmt"
	"regexp"
	"strings"
)

// instructions tells the user where to add each public key, and how to reach GitHub
// with gitHandle before Home Manager configures SSH.
//
// hostsKey is empty before macOS 27, and the text then says which release it needs.
func instructions(gitHandle, gitKey, hostsKey string, version macosVersion) string {
	hosts := fmt.Sprintf(`This Mac's Secure Enclave hosts key, for SSH logins to every other host:

  %s

Add it to ~/.ssh/authorized_keys on each machine this Mac should log in to,
as one line ending in a comment that names this Mac, such as
hosts@personal-laptop.
`, hostsKey)
	if hostsKey == "" {
		hosts = fmt.Sprintf(`This Mac runs macOS %s, which exposes only one Secure Enclave key to
SSH. The hosts key, for SSH logins to every other host, needs macOS 27 or
later; update macOS, then rerun this script to create it.
`, version.text)
	}

	sshCommand := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes -o IdentityAgent=none -o SecurityKeyProvider=%s",
		shellQuote(gitHandle), provider)

	return fmt.Sprintf(`This Mac's Secure Enclave git key, for GitHub:

  %s

Add it on GitHub at https://github.com/settings/ssh/new twice, once as an
Authentication Key and once as a Signing Key, each with a title you choose
for this Mac.

%s
Until Home Manager configures SSH, run this in the shell used for the install:

  export GIT_SSH_COMMAND=%s
`, gitKey, hosts, doubleQuote(sshCommand))
}

// plainWord matches a word that means itself to a POSIX shell.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote quotes text as one word for a POSIX shell, unless it needs no quotes.
func shellQuote(text string) string {
	if plainWord.MatchString(text) {
		return text
	}

	return "'" + strings.ReplaceAll(text, "'", `'"'"'`) + "'"
}

// doubleQuote quotes text as one word for a POSIX shell, in double quotes.
func doubleQuote(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(text) + `"`
}
