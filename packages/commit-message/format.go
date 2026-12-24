package main

import "strings"

// format wraps the prose, list items, and trailers of a commit description to width
// characters, and ends it with one line break. A paragraph wraps the same however
// its author broke it into lines.
//
// The subject and everything whose lines have a meaning of their own, such as code,
// tables, and issue references, stay as they are. They may be longer than width, so
// the result is not always valid.
func format(message string, width int) string {
	lines := splitLines(message)
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}

	out := lines[:1:1]
	for _, p := range splitParagraphs(lines[1:]) {
		out = append(out, p.wrap(width)...)
	}

	return strings.Join(out, "\n") + "\n"
}

// paragraph is one or more lines that are wrapped as one.
type paragraph struct {
	// The marker of a list item or the key of a trailer.
	prefix string
	// What each line after the first starts with.
	indent string
	// The text of its lines, without the prefix and indent.
	lines []string
	// Whether the line below may belong to it.
	open bool
	// Whether it stays as it is, however long.
	fixed bool
}

func splitParagraphs(lines []string) []*paragraph {
	var all []*paragraph
	var code codeFence
	last := &paragraph{}

	for _, line := range lines {
		if code.advance(line) {
			last = &paragraph{lines: []string{line}, fixed: true}
		} else if text, ok := last.continuation(line); ok {
			last.lines = append(last.lines, text)
			continue
		} else {
			last = newParagraph(line)
		}

		all = append(all, last)
	}

	return all
}

// newParagraph returns the paragraph that line starts.
func newParagraph(line string) *paragraph {
	if m := listItem.FindStringSubmatch(line); m != nil {
		return &paragraph{
			prefix: m[1],
			indent: strings.Repeat(" ", length(m[1])),
			lines:  m[2:],
			open:   true,
		}
	}

	if m := trailer.FindStringSubmatch(line); m != nil {
		p := &paragraph{
			prefix: m[1],
			lines:  m[2:],
			open:   true,
		}
		// Git drops the next line of a trailer when it is not indented. A breaking
		// change is no trailer to Git.
		if !isBreakingChange(line) {
			p.indent = "  "
		}

		return p
	}

	return &paragraph{
		lines: []string{line},
		open:  proseStart.MatchString(line) && continuesProse(line),
		fixed: indented.MatchString(line) || isFooterLike(line) || isPreformatted(line),
	}
}

// continuation returns the text that line, the one below p, adds to it, or false
// when line starts a paragraph of its own.
func (p *paragraph) continuation(line string) (string, bool) {
	if !p.open {
		return "", false
	}

	// Below an indented list item, or one whose marker may as well be a diff's, only
	// an indented line surely belongs to it.
	if strings.IndexAny(p.prefix, " \t-+") != 0 && continuesProse(line) {
		return line, true
	}

	text, ok := strings.CutPrefix(line, p.indent)

	return text, ok && p.indent != "" && continuesProse(text)
}

// wrap returns the lines of p. One that already fits on a line keeps its spacing.
func (p *paragraph) wrap(width int) []string {
	if first := p.prefix + p.lines[0]; p.fixed || len(p.lines) == 1 && length(first) <= width {
		return []string{first}
	}

	var out []string
	line := p.prefix
	for i, word := range word.FindAllString(strings.Join(p.lines, " "), -1) {
		switch {
		case i == 0:
			line += word
		case length(line)+1+length(word) <= width:
			line += " " + word
		default:
			out = append(out, line)
			line = p.indent + word
		}
	}

	return append(out, line)
}
