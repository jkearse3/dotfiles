package comment

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Passage is commented text as the page showed it, with what helps to find it again
// once the document has changed: up to 32 characters on each side of it, and the
// line of the source its block started on, if that is known.
type Passage struct {
	Quote    string `json:"quote"`
	Prefix   string `json:"prefix"`
	Suffix   string `json:"suffix"`
	LineHint *int   `json:"line_hint"`
}

// minContext is how many characters around a quote still have to be the same, white
// space aside, unless fewer were stored. A rewritten passage is then lost instead of
// found in unrelated text that reads the same.
const minContext = 8

// find returns where the passage is in text, or -1 when it is gone. Of several
// places that keep enough of the text around the quote, the one that keeps most of
// it wins, and then the one nearest to the line hint.
//
// White space neither has to match nor counts as text around the quote, since a page
// and its source break their lines in different places.
//
// This is locateQuote of internal/assets/anchor.js, which finds the passage in the
// page. Change both together.
func (p Passage) find(text string) int {
	quote, _ := withoutSpace(p.Quote)
	prefix, _ := withoutSpace(p.Prefix)
	suffix, _ := withoutSpace(p.Suffix)
	if quote == "" {
		return -1
	}

	chars, offsets := withoutSpace(text)
	needed := min(minContext, utf8.RuneCountInString(prefix+suffix))
	best, mostContext, leastDistance := -1, 0, 0
	line, counted := 1, 0
	for index := strings.Index(chars, quote); index >= 0; index = indexAfter(chars, quote, index) {
		start := offsets[index]
		line += strings.Count(text[counted:start], "\n")
		counted = start

		distance := 0
		if p.LineHint != nil {
			distance = max(line-*p.LineHint, *p.LineHint-line)
		}

		context := sharedSuffix(chars[:index], prefix) + sharedPrefix(chars[index+len(quote):], suffix)
		if context < needed {
			continue
		}

		if best < 0 || context > mostContext || context == mostContext && distance < leastDistance {
			best, mostContext, leastDistance = start, context, distance
		}
	}

	return best
}

// withoutSpace returns the characters of text that are not white space, and where in
// text each of their bytes is.
func withoutSpace(text string) (chars string, offsets []int) {
	var kept strings.Builder
	for offset, char := range text {
		if unicode.IsSpace(char) {
			continue
		}

		kept.WriteRune(char)
		for i := range utf8.RuneLen(char) {
			offsets = append(offsets, offset+i)
		}
	}

	return kept.String(), offsets
}

// indexAfter returns where s next is in text after start, or -1.
func indexAfter(text, s string, start int) int {
	next := strings.Index(text[start+1:], s)
	if next < 0 {
		return -1
	}

	return start + 1 + next
}

// sharedPrefix returns how many characters a and b both start with.
func sharedPrefix(a, b string) int {
	return shared(a, b, func(s string) (rune, string) {
		char, size := utf8.DecodeRuneInString(s)
		return char, s[size:]
	})
}

// sharedSuffix returns how many characters a and b both end with.
func sharedSuffix(a, b string) int {
	return shared(a, b, func(s string) (rune, string) {
		char, size := utf8.DecodeLastRuneInString(s)
		return char, s[:len(s)-size]
	})
}

// shared counts the characters that take takes from both a and b before they differ.
func shared(a, b string, take func(string) (rune, string)) int {
	for count := 0; ; count++ {
		if a == "" || b == "" {
			return count
		}

		var x, y rune
		x, a = take(a)
		y, b = take(b)
		if x != y {
			return count
		}
	}
}
