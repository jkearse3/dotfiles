package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// rules is what validate asks of a commit description.
type rules struct {
	subjectWidth int
	bodyWidth    int

	// The subject is a Conventional Commits one: "type(scope)!: description".
	conventional bool
	// There is text between the subject and the footers.
	body bool
	// These footers are present, exactly as they are here.
	footers []string
}

// validate returns what is wrong with message, or nothing when it follows r.
//
// Issue references and trailers are footers: they make up the last block of the
// description, below a blank line, and each has its canonical form.
func validate(message string, r rules) []string {
	lines := splitLines(message)
	if len(lines) == 0 {
		lines = []string{""}
	}

	p := findParts(lines)
	problems := checkSubject(lines[0], r)
	problems = append(problems, checkWidths(lines, r.bodyWidth)...)
	malformed, footers := checkFooters(lines, p)
	problems = append(problems, malformed...)
	problems = append(problems, checkRequired(r.footers, footers)...)
	if r.body && !slices.ContainsFunc(lines[1:p.footers], hasText) {
		problems = append(problems, "body is required")
	}

	return problems
}

// conventionalTypes are the types a Conventional Commits subject may have.
var conventionalTypes = []string{"feat", "fix", "refactor", "perf", "style", "chore", "docs", "test", "ci", "build"}

var conventionalSubject = regexp.MustCompile(`^([^\s\pZ():!]+)(\([^()]*\))?!?: (.*)$`)

func checkSubject(subject string, r rules) []string {
	if subject == "" {
		return []string{"line 1: subject is required"}
	}

	var problems []string
	if n := length(subject); n > r.subjectWidth {
		problems = append(problems, fmt.Sprintf("line 1: subject is %d characters (max %d)", n, r.subjectWidth))
	}
	if !r.conventional {
		return problems
	}

	m := conventionalSubject.FindStringSubmatch(subject)
	if m == nil {
		return append(problems, "line 1: subject must use the form type(scope)!: description")
	}
	kind, scope, description := m[1], m[2], m[3]

	if !slices.Contains(conventionalTypes, kind) {
		problems = append(problems, fmt.Sprintf("line 1: subject type is not a default type: %s (expected one of %s)",
			kind, strings.Join(conventionalTypes, ", ")))
	}
	if scope == "()" || strings.ContainsFunc(scope, unicode.IsSpace) {
		problems = append(problems, "line 1: subject scope must be non-empty without whitespace")
	}
	if first, _ := utf8.DecodeRuneInString(description); description == "" || unicode.IsSpace(first) {
		problems = append(problems, `line 1: subject description is required after ": "`)
	} else if unicode.IsUpper(first) {
		problems = append(problems, "line 1: subject description must start lowercase")
	}
	if strings.HasSuffix(subject, ".") {
		problems = append(problems, "line 1: subject must not end with a period")
	}

	return problems
}

func checkWidths(lines []string, width int) []string {
	var problems []string
	for i, line := range lines[1:] {
		if hasText(line) && !fits(line, width) {
			problems = append(problems, fmt.Sprintf("line %d: body/footer line is %d characters (max %d)",
				i+2, length(line), width))
		}
	}

	return problems
}

// fits reports whether line is at most width characters long, where a longer word
// with a URL or inline code in it, which format cannot break, counts as one.
func fits(line string, width int) bool {
	line = word.ReplaceAllStringFunc(line, func(w string) string {
		if length(w) > width && unbreakable.MatchString(w) {
			return "x"
		}

		return w
	})

	return length(line) <= width
}

// parts is where the parts of a description are, as indexes of its lines.
type parts struct {
	// The first line of the last block, which has no blank line in it.
	block int
	// The first footer in the last block, or end when it has none.
	footers int
	// The line after the last block.
	end int
	// The footers above the last block.
	stray []int
}

// findParts returns the parts of a description with at least one line.
func findParts(lines []string) parts {
	end := len(lines)
	for end > 1 && !hasText(lines[end-1]) {
		end--
	}

	p := parts{
		block:   end,
		footers: end,
		end:     end,
	}
	for p.block > 0 && hasText(lines[p.block-1]) {
		p.block--
	}

	var code codeFence
	for i, line := range lines[1:end] {
		switch {
		case code.advance(line) || !isFooterLike(line):
		case i+1 < p.block:
			p.stray = append(p.stray, i+1)
		case p.footers == end:
			p.footers = i + 1
		}
	}

	return p
}

// checkFooters returns what is wrong with the footers in lines, and the lines of
// the canonical ones.
func checkFooters(lines []string, p parts) (problems, found []string) {
	report := func(i int, problem string) {
		problems = append(problems, fmt.Sprintf("line %d: %s", i+1, problem))
	}

	for _, i := range p.stray {
		report(i, "footer entry must be in the final footer block")
	}
	if p.footers < p.end && (p.footers != p.block || p.footers == 1) {
		report(p.footers, "footer block must be separated from the body by a blank line")
	}

	// What a line that is no footer may be, after the footer above it.
	const (
		nothing = iota
		indentedLine
		anyLine // Of a breaking change, which may hold code too.
	)
	next := nothing
	var code codeFence
	for i := p.footers; i < p.end; i++ {
		line := lines[i]
		switch {
		case next == anyLine && code.advance(line):
		case canonicalIssue.MatchString(line):
			found = append(found, line)
			next = nothing
		case canonicalTrailer.MatchString(line):
			found = append(found, line)
			next = indentedLine
			if isBreakingChange(line) {
				next = anyLine
			}
		case issueLike.MatchString(line):
			report(i, "malformed issue-reference footer; use one unpunctuated identifier after the keyword")
			next = nothing
		case trailerLike.MatchString(line):
			report(i, "malformed trailer; use `Token: value`")
			next = indentedLine
		case next == anyLine || next == indentedLine && indented.MatchString(line):
		case indented.MatchString(line):
			report(i, "footer continuation has no preceding trailer")
		default:
			report(i, "footer block contains a non-footer line")
			next = nothing
		}
	}

	return problems, found
}

// checkRequired returns which of the required footers are not among the ones found.
func checkRequired(required, found []string) []string {
	var problems []string
	for _, footer := range required {
		if !canonicalIssue.MatchString(footer) && !canonicalTrailer.MatchString(footer) {
			problems = append(problems, "required footer is not canonical: "+footer)
		} else if !slices.Contains(found, footer) {
			problems = append(problems, "required footer is missing: "+footer)
		}
	}

	return problems
}

func isBreakingChange(line string) bool {
	return strings.HasPrefix(line, "BREAKING CHANGE:")
}

func hasText(line string) bool {
	return strings.TrimSpace(line) != ""
}
