package main

import (
	"slices"
	"strings"
	"testing"
)

// What the tests ask of a description, unless they ask for more.
var defaults = rules{
	subjectWidth: 72,
	bodyWidth:    72,
}

func TestValidateConventionalSubject(t *testing.T) {
	t.Parallel()

	const (
		types       = " (expected one of feat, fix, refactor, perf, style, chore, docs, test, ci, build)"
		scope       = "line 1: subject scope must be non-empty without whitespace"
		description = `line 1: subject description is required after ": "`
		lowercase   = "line 1: subject description must start lowercase"
		period      = "line 1: subject must not end with a period"
		form        = "line 1: subject must use the form type(scope)!: description"
	)

	r := defaults
	r.conventional = true
	for subject, want := range map[string][]string{
		"feat(vcs)!: add x":      nil,
		"feat!: drop y":          nil,
		"fix(diff-review): z":    nil,
		"docs: `README` wording": nil,
		"test: 2 more cases":     nil,
		"api: add x":             {"line 1: subject type is not a default type: api" + types},
		"feat(): add x":          {scope},
		"feat(a b): add x":       {scope},
		"feat: ":                 {description},
		"feat:  add x":           {description},
		"feat: Add x":            {lowercase},
		"feat: Über x":           {lowercase},
		"feat: add x.":           {period},
		"feat:add x":             {form},
		"add a thing":            {form},
		"":                       {"line 1: subject is required"},
		"Feat(a b): Add x.": {
			"line 1: subject type is not a default type: Feat" + types,
			scope,
			lowercase,
			period,
		},
	} {
		if got := validate(subject, r); !slices.Equal(got, want) {
			t.Errorf("%q: got %q; want %q", subject, got, want)
		}
	}
}

func TestValidateAcceptsAnySubject(t *testing.T) {
	t.Parallel()

	for _, subject := range []string{"add a thing", "Add a thing.", "api: x", "feat(): x", "feat:  X"} {
		if got := validate(subject, defaults); len(got) > 0 {
			t.Errorf("%q: got %q", subject, got)
		}
	}
}

func TestValidateWidths(t *testing.T) {
	t.Parallel()

	r := rules{
		subjectWidth: 10,
		bodyWidth:    20,
	}
	const url, code = "https://example.com/a/page", "`git log --all --graph`"
	for message, want := range map[string][]string{
		"ten chars.\n\ntwenty characters...":            nil,
		"zehn Töne!\n\nzwanzig schöne Töne.":            nil,
		"\n\nA body.":                                   {"line 1: subject is required"},
		"more than ten":                                 {"line 1: subject is 13 characters (max 10)"},
		"subject\n\n" + strings.Repeat(" ", 30):         nil,
		"subject\n\nmore than twenty chars":             {"line 3: body/footer line is 22 characters (max 20)"},
		"subject\n    more than twenty":                 nil,
		"subject\n     more than twenty":                {"line 2: body/footer line is 21 characters (max 20)"},
		"subject\n\n" + url + "\n(" + code + "),":       nil,
		"subject\n\n`twenty characters.`,":              nil,
		"subject\n\n(http://a.bc/c/d/ef).":              nil,
		"subject\n\nTwentyOneCharactersXY":              {"line 3: body/footer line is 21 characters (max 20)"},
		"subject\n\n" + url + " and quite a bit more":   {"line 3: body/footer line is 47 characters (max 20)"},
		"subject\n\nhttps://example.com. x":             {"line 3: body/footer line is 22 characters (max 20)"},
		"subject\n\nsee `code` and https://a.b, please": {"line 3: body/footer line is 34 characters (max 20)"},
	} {
		if got := validate(message, r); !slices.Equal(got, want) {
			t.Errorf("%q: got %q; want %q", message, got, want)
		}
	}
}

func TestValidateFooters(t *testing.T) {
	t.Parallel()

	const (
		separated = "footer block must be separated from the body by a blank line"
		final     = "footer entry must be in the final footer block"
		issue     = "malformed issue-reference footer; use one unpunctuated identifier after the keyword"
		trailer   = "malformed trailer; use `Token: value`"
		noFooter  = "footer block contains a non-footer line"
		noTrailer = "footer continuation has no preceding trailer"
	)

	// Each is below a subject and a blank line.
	for body, want := range map[string][]string{
		"Fixes #123":                    nil,
		"Closes owner/repo.name#456":    nil,
		"Closes owner/...#1":            nil,
		"Resolves PROJ-7\nRefs ENG-8":   nil,
		"Text.\n\nRefs ENG-8\n\n":       nil,
		"Records: this is prose.":       nil,
		"signed-off-by: A <a@b.c>\n  B": nil,

		"Refs PROJ-4.":             {"line 3: " + issue},
		"Refs  PROJ-4":             {"line 3: " + issue},
		"Refs PROJ-4, PROJ-5":      {"line 3: " + issue},
		"Refs: PROJ-4":             {"line 3: " + issue},
		"refs PROJ-4":              {"line 3: " + issue},
		"Refs":                     {"line 3: " + issue},
		"Closes ../..#1":           {"line 3: " + issue},
		"Closes owner/..#1":        {"line 3: " + issue},
		"Closes -owner/repo#1":     {"line 3: " + issue},
		"Signed-off-by : A":        {"line 3: " + trailer},
		"Signed-off-by:\n  A":      {"line 3: " + trailer},
		"Signed-off-by:  A":        {"line 3: " + trailer},
		"Signed-off-by: A\nB":      {"line 4: " + noFooter},
		"Signed-off-by :A\nB":      {"line 3: " + trailer, "line 4: " + noFooter},
		"Cc: A\nText.\n  B":        {"line 4: " + noFooter, "line 5: " + noTrailer},
		"Refs PROJ-4\n  PROJ-5":    {"line 4: " + noTrailer},
		"Cc: A\nRefs PROJ-4\n  B":  {"line 5: " + noTrailer},
		"Refs PROJ-4.\n  PROJ-5":   {"line 3: " + issue, "line 4: " + noTrailer},
		"Text.\nRefs PROJ-4":       {"line 4: " + separated},
		"Text.\nLink: https://a.b": {"line 4: " + separated},
		"Refs PROJ-4\n\nText.":     {"line 3: " + final},
		"Refs PROJ-4\n\nCc: A":     {"line 3: " + final},
		"Text.\n\nCc: A\nText.\nB": {"line 6: " + noFooter, "line 7: " + noFooter},

		"```\nRefs PROJ-4.\n```":                                  nil,
		"BREAKING CHANGE: it\nmoved.\n```\nRefs PROJ-4.\n```\nNo": nil,
		"BREAKING CHANGE: it\n```\nRefs PROJ-4.\n```\nCloses 1":   {"line 7: " + issue},
		"BREAKING CHANGE: it\nRefs PROJ-4\nNo":                    {"line 5: " + noFooter},
		"BREAKING CHANGE: it\nRefs PROJ-4.\nNo":                   {"line 4: " + issue, "line 5: " + noFooter},
		"BREAKING CHANGE: it\nCc: A\nNo":                          {"line 5: " + noFooter},
		"Cc: A\n```\nRefs PROJ-4\n```":                            {"line 4: " + noFooter, "line 6: " + noFooter},
	} {
		if got := validate("subject\n\n"+body, defaults); !slices.Equal(got, want) {
			t.Errorf("%q: got %q; want %q", body, got, want)
		}
	}

	if got, want := validate("subject\nRefs PROJ-4", defaults), []string{"line 2: " + separated}; !slices.Equal(got, want) {
		t.Errorf("a footer below the subject: got %q; want %q", got, want)
	}
}

func TestValidateRequiredFooters(t *testing.T) {
	t.Parallel()

	for footer, want := range map[string][]string{
		"Refs PROJ-4":  nil,
		"Cc: A":        nil,
		"Fixes PROJ-4": {"required footer is missing: Fixes PROJ-4"},
		"Closes #1":    {"required footer is missing: Closes #1"},
		"Cc: a":        {"required footer is missing: Cc: a"},
		"Refs: PROJ-4": {"required footer is not canonical: Refs: PROJ-4"},
	} {
		r := defaults
		r.footers = []string{footer}
		if got := validate("subject\n\n```\nCloses #1\n```\n\nRefs PROJ-4\nCc: A", r); !slices.Equal(got, want) {
			t.Errorf("%q: got %q; want %q", footer, got, want)
		}
	}
}

func TestValidateBody(t *testing.T) {
	t.Parallel()

	const missing = "body is required"
	r := defaults
	r.body = true
	for message, want := range map[string][]string{
		"subject\n\nText.":                       nil,
		"subject\nText.":                         nil,
		"subject\n\nText.\n\nCloses #1":          nil,
		"subject\n\n```\nCloses #1\n```":         nil,
		"subject":                                {missing},
		"subject\n\n  \n":                        {missing},
		"subject\n\nCloses #1":                   {missing},
		"subject\n\nBREAKING CHANGE: x\nmore":    {missing},
		"":                                       {"line 1: subject is required", missing},
		"subject\n\nText.\nCloses #1":            {"line 4: footer block must be separated from the body by a blank line"},
		"subject\n\nCloses #1\n\nCo-authored: A": {"line 3: footer entry must be in the final footer block"},
	} {
		if got := validate(message, r); !slices.Equal(got, want) {
			t.Errorf("%q: got %q; want %q", message, got, want)
		}
	}
}

// What format leaves too long or malformed, validate reports.
func TestValidateReportsWhatFormatKeeps(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 80)
	for body, want := range map[string]string{
		"    " + long:            "line 3: body/footer line is 84 characters (max 72)",
		"```\n" + long + "\n```": "line 4: body/footer line is 80 characters (max 72)",
		"Refs PROJ-4.":           "line 3: malformed issue-reference footer; use one unpunctuated identifier after the keyword",
		"Signed-off-by:\n  A":    "line 3: malformed trailer; use `Token: value`",
	} {
		if got := validate(format("subject\n\n"+body, 72), defaults); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: got %q; want %q", body, got, want)
		}
	}
}
