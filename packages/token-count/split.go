package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	upper = `\p{Lu}\p{Lt}`
	lower = `\p{Ll}`
	// Letters without a case, and marks such as accents.
	other = `\p{Lm}\p{Lo}\p{M}`
	// Go's \s knows only ASCII, and leaves out \v.
	space = `\s\v\x{85}\p{Z}`

	contraction = `(?i:'s|'t|'re|'ve|'m|'ll|'d)?`
)

// firstPiece matches the piece at the start of a text. Its alternatives and their
// order are those of o200k_base in tiktoken, but for the last, which there is
// \s+(?!\S)|\s+. Go cannot look ahead, so split shortens what the group matches.
var firstPiece = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`[^\r\n\p{L}\p{N}]?[` + upper + other + `]*[` + lower + other + `]+` + contraction,
	`[^\r\n\p{L}\p{N}]?[` + upper + other + `]+[` + lower + other + `]*` + contraction,
	`\p{N}{1,3}`,
	` ?[^` + space + `\p{L}\p{N}]+[\r\n/]*`,
	`[` + space + `]*[\r\n]+`,
	`([` + space + `]+)`,
}, "|") + `)`)

// split returns the pieces of text, which o200k_base encodes each by itself: words
// and symbols with the space before them, up to three digits, and white space.
func split(text string) []string {
	var pieces []string
	for text != "" {
		match := firstPiece.FindStringSubmatchIndex(text)
		end, isSpace := match[1], match[2] >= 0
		if isSpace && end < len(text) {
			// The last space belongs to what follows, unless it is the only one.
			if _, size := utf8.DecodeLastRuneInString(text[:end]); size < end {
				end -= size
			}
		}

		pieces = append(pieces, text[:end])
		text = text[end:]
	}

	return pieces
}
