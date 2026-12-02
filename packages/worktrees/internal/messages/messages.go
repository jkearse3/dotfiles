// Package messages holds the wording the commands' messages share: the
// program name, English lists, counted nouns, and shell quoting.
package messages

import (
	"fmt"
	"regexp"
	"strings"
)

// Program is the name messages give the command line.
const Program = "worktrees"

// Joined joins WORDS as an English list ending in CONJUNCTION. With
// CONJUNCTION "or", one, two, and three words read "A", "A or B", and
// "A, B, or C".
func Joined(words []string, conjunction string) string {
	if len(words) <= 2 {
		return strings.Join(words, " "+conjunction+" ")
	}
	return strings.Join(words[:len(words)-1], ", ") + ", " + conjunction + " " + words[len(words)-1]
}

// CountedNoun puts NUMBER before NOUN, adding s unless NUMBER is 1, such as
// "1 program" and "2 programs".
func CountedNoun(number int, noun string) string {
	if number == 1 {
		return fmt.Sprintf("%d %s", number, noun)
	}
	return fmt.Sprintf("%d %ss", number, noun)
}

// shellSafe matches words a POSIX shell reads as themselves.
var shellSafe = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// ShellQuote returns WORD as one POSIX shell word, quoting it only when the
// shell would read it otherwise, as Python's shlex.quote does.
func ShellQuote(word string) string {
	if word == "" {
		return "''"
	}
	if shellSafe.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

// ShellJoin returns WORDS as one shell command line, each quoted by
// ShellQuote.
func ShellJoin(words ...string) string {
	quoted := make([]string, len(words))
	for index, word := range words {
		quoted[index] = ShellQuote(word)
	}
	return strings.Join(quoted, " ")
}
