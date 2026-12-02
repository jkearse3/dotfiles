package cli

import (
	"fmt"
	"strings"
)

// helpWidth is the column help text wraps at.
const helpWidth = 80

// longHelp returns a command's help text above cobra's usage: DESCRIPTION,
// then, for a command taking positional arguments, an Arguments: section
// listing each of ARGUMENTS with its help, aligned like cobra's Flags:
// section. Both wrap at helpWidth.
func longHelp(description string, arguments []argument) string {
	sections := []string{strings.Join(wrap(description, helpWidth), "\n")}
	if len(arguments) > 0 {
		nameWidth := 0
		for _, listed := range arguments {
			nameWidth = max(nameWidth, len(listed.name))
		}
		helpColumn := len("  ") + nameWidth + len("   ")

		lines := []string{"Arguments:"}
		for _, listed := range arguments {
			wrapped := wrap(listed.help, helpWidth-helpColumn)
			lines = append(lines, fmt.Sprintf("  %-*s   %s", nameWidth, listed.name, wrapped[0]))
			for _, line := range wrapped[1:] {
				lines = append(lines, strings.Repeat(" ", helpColumn)+line)
			}
		}
		sections = append(sections, strings.Join(lines, "\n"))
	}
	return strings.Join(sections, "\n\n")
}

// wrap breaks TEXT into lines of at most WIDTH characters at spaces only, so
// no hyphenated word is split; a word longer than WIDTH gets a line of its
// own.
func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}
