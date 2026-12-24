package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The parts the expressions below share. RE2's \s knows only ASCII, so Unicode's
// spaces are added to it.
const (
	space      = `[\s\pZ]`
	letter     = `[^\s\pZ]`
	inlineCode = "`[^`]+`"

	// Git ignores the case of its keys. Any other word before a colon, as in
	// "Records: hold the state", is prose.
	trailerKey = `(?:BREAKING CHANGE|(?i:[A-Z][A-Z0-9]*(?:-[A-Z0-9]+)+|Reverts|Cc|Link))`

	// A repository is not called . or .. on GitHub.
	repository = `[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?/(?:[\w.-]*[\w-][\w.-]*|\.{3,})`
)

// What a line of a description is. A line that is only like a footer must have been
// meant as one, so format leaves it where it is and validate reports it.
var (
	listItem   = regexp.MustCompile(`^([ \t]*(?:[-+*]|\p{Nd}+[.)])[ \t]+)(` + letter + `.*)$`)
	trailer    = regexp.MustCompile(`^(` + trailerKey + `:[ \t]+)(` + letter + `.*)$`)
	indented   = regexp.MustCompile(`^` + space)
	proseStart = regexp.MustCompile("^[A-Za-z0-9`(\"']")

	// One - or + may start a line of a diff, while -- starts an option.
	diffMarker = regexp.MustCompile(`^[-+](?:[^-+]|$)`)

	canonicalTrailer = regexp.MustCompile(`^` + trailerKey + `: ` + letter)
	trailerLike      = regexp.MustCompile(`^` + trailerKey + `[ \t]*:`)
	canonicalIssue   = regexp.MustCompile(`^(?:Closes|Fixes|Resolves|Refs) (?:(?:` + repository + `)?#\d+|[A-Z][A-Z0-9]*-\d+)$`)
	issueLike        = regexp.MustCompile(`^(?i:Closes|Fixes|Resolves|Refs)(?:[ \t:]|$)`)

	preformatted = regexp.MustCompile(strings.Join([]string{
		`^[>|#{[]`,                 // A quote, table, heading, or JSON.
		`^(?:\$ |\./)`,             // A command.
		`\t| \| `,                  // Columns.
		`(?: \\|  )$`,              // A hard line break.
		`^(?:={3,}|-{3,}|\*{3,})$`, // A rule.
		`^(?:old|new|deleted file|new file) mode [0-7]{6}$`,
		`^(?:dis)?similarity index \d+%$`,
		`^(?:rename|copy) (?:from|to) .`,
		`^index [0-9a-f]+\.\.[0-9a-f]+(?: [0-7]{6})?$`,
		`^(?:---|\+\+\+) ` + letter,
		`^@@ -\d+(?:,\d+)? \+\d+(?:,\d+)? @@`,
		`^Binary files .+ differ$`,
	}, "|"))
)

// A line breaks between words, and never within a URL or inline code, which stop
// working then.
var (
	word        = regexp.MustCompile(`(?:` + inlineCode + `|` + letter + `)+`)
	unbreakable = regexp.MustCompile(inlineCode + `|https?://(?:` + inlineCode + `|` + letter + `)+`)
)

func isFooterLike(line string) bool {
	return issueLike.MatchString(line) || trailerLike.MatchString(line)
}

// isPreformatted reports whether line has a structure that reflowing would destroy,
// outside its URLs and inline code. It rather takes prose for such a line than the
// reverse, because prose is only left as it is.
func isPreformatted(line string) bool {
	return preformatted.MatchString(unbreakable.ReplaceAllString(line, "x"))
}

// continuesProse reports whether line may be the next line of a paragraph. Any word
// may come first there, because the author broke the line anywhere.
func continuesProse(line string) bool {
	return line != "" &&
		!indented.MatchString(line) &&
		!diffMarker.MatchString(line) &&
		!listItem.MatchString(line) &&
		!isFooterLike(line) &&
		!isPreformatted(line)
}

// lineBreak is every line break that Unicode names.
var lineBreak = regexp.MustCompile(`\r\n|[\n\v\f\r\x{85}\x{2028}\x{2029}]`)

// splitLines returns the lines of text without their line breaks.
func splitLines(text string) []string {
	lines := lineBreak.Split(text, -1)
	if last := len(lines) - 1; lines[last] == "" {
		return lines[:last]
	}

	return lines
}

// length returns the number of characters in text.
func length(text string) int {
	return utf8.RuneCountInString(text)
}

// codeFence follows the lines of a description in and out of fenced code.
type codeFence struct {
	marker string // The opening fence, or "" outside of code.
}

var openingFence = regexp.MustCompile("^[ \t]*(`{3,}|~{3,})")

// advance moves past line, the next one, and reports whether it belongs to fenced
// code, fences included.
func (f *codeFence) advance(line string) bool {
	if f.marker == "" {
		if m := openingFence.FindStringSubmatch(line); m != nil {
			f.marker = m[1]
		}

		return f.marker != ""
	}

	line = strings.TrimSpace(line)
	if len(line) >= len(f.marker) && strings.Trim(line, f.marker[:1]) == "" {
		f.marker = ""
	}

	return true
}
