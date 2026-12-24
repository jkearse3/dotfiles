package main

import (
	"fmt"
	"strings"
	"unicode"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// prompt returns the message about the open comments on document, or "" when none is
// open.
func (s *commentStore) prompt(document string) (string, error) {
	comments, err := s.read(document)
	if err != nil {
		return "", err
	}

	source, err := readMarkdown(document)
	if err != nil {
		return "", err
	}

	return composePrompt(realpath.Resolve(document), string(source), comments), nil
}

// composePrompt returns a message for a coding agent that lists the open comments on
// the document at path, whose text is source: the line of each passage, the passage,
// and the comment. It is "" when no comment is open.
//
// The passages are stored as the page showed them, and are looked for in the
// source. One with Markdown markup in it or beside it may not be there, and then the
// message gives the stored line as a rough one.
func composePrompt(path, source string, comments []comment) string {
	var message strings.Builder
	count := 0
	for _, c := range comments {
		if c.Status != statusOpen {
			continue
		}

		if count == 0 {
			fmt.Fprintf(&message, "Review comments on `%s`, each quoting the passage it is about:\n", path)
		}
		count++

		fmt.Fprintf(&message, "\n%d. %s:\n", count, describePlace(source, c.passage))
		writeIndented(&message, "   > ", c.Quote)
		writeIndented(&message, "   ", c.Body)
	}

	return message.String()
}

// describePlace says where p is in source.
func describePlace(source string, p passage) string {
	if start := p.find(source); start >= 0 {
		return fmt.Sprintf("Line %d", 1+strings.Count(source[:start], "\n"))
	}

	if p.LineHint != nil {
		return fmt.Sprintf("Near line %d", *p.LineHint)
	}

	return "Location unknown"
}

// writeIndented writes the lines of text, each after indent.
func writeIndented(out *strings.Builder, indent, text string) {
	for line := range strings.Lines(strings.TrimSpace(text)) {
		out.WriteString(strings.TrimRightFunc(indent+line, unicode.IsSpace) + "\n")
	}
}
