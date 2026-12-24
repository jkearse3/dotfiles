package main

import (
	"slices"
	"strings"
	"testing"
)

// The pieces are the ones tiktoken's own expression finds.
func TestSplit(t *testing.T) {
	t.Parallel()

	for text, want := range map[string][]string{
		"":                       nil,
		"Hello world":            {"Hello", " world"},
		"HTTPServer isOK":        {"HTTPServer", " is", "OK"},
		"aBc 中Aa":                {"a", "Bc", " 中Aa"},
		"1a 1A":                  {"1", "a", " ", "1", "A"},
		"we're I've I'm":         {"we're", " I've", " I'm"},
		"it's IT'S don't":        {"it's", " IT'S", " don't"},
		"we'll 'round":           {"we'll", " '", "round"},
		"ǅ ʰ É'D":                {"ǅ", " ʰ", " É'D"},
		"中文字 हिन्दी e\u0301a":    {"中文字", " हिन्दी", " e\u0301a"},
		"1234567 ٣٤٥٦":           {"123", "456", "7", " ", "٣٤٥", "٦"},
		"x := {}\r\n/ // a":      {"x", " :=", " {}\r\n/", " //", " a"},
		"$a\n$b":                 {"$a", "\n", "$b"},
		"<|endoftext|>":          {"<|", "endoftext", "|>"},
		"a  \n\n b":              {"a", "  \n\n", " b"},
		"\r\n\t\r\n!":            {"\r\n\t\r\n", "!"},
		"  indented":             {" ", " indented"},
		"a \t b   ":              {"a", " \t", " b", "   "},
		"\v\va":                  {"\v", "\va"},
		"\u0085\u2003\u2028a \v": {"\u0085\u2003", "\u2028a", " \v"},
	} {
		if got := split(text); !slices.Equal(got, want) {
			t.Errorf("split(%q) = %q; want %q", text, got, want)
		}
	}
}

func FuzzSplit(f *testing.F) {
	f.Add("Some words,  and\n\n 1234 more.")
	f.Add("\xff\u2003 \x00")
	f.Fuzz(func(t *testing.T, text string) {
		pieces := split(text)

		if slices.Contains(pieces, "") || strings.Join(pieces, "") != text {
			t.Errorf("split(%q) = %q, which leaves something out", text, pieces)
		}
	})
}
