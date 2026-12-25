// Package shell writes commands for the user to run in a POSIX shell.
package shell

import (
	"regexp"
	"strings"
)

// Command returns the command line that runs the program args[0] with the others.
func Command(args ...string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = Quote(arg)
	}

	return strings.Join(quoted, " ")
}

// Quote returns word as the shell has to read it, in quotes only where it needs them.
func Quote(word string) string {
	if plain.MatchString(word) {
		return word
	}

	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

var plain = regexp.MustCompile(`^[\w@%+=:,./-]+$`)
