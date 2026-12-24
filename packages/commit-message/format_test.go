package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const subject = "feat: add a thing"

// These wrap to 40 characters.
func TestFormat(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		body string
		want string // The body when it changes.
	}{
		"short prose": {
			body: "A line that fits.",
		},
		"long prose": {
			body: "This sentence has more words in it than one line can hold.",
			want: "This sentence has more words in it than\none line can hold.",
		},
		"prose broken anywhere": {
			body: "A sentence\nthat its author\n(for some reason) broke, `here`\ntoo.",
			want: "A sentence that its author (for some\nreason) broke, `here` too.",
		},
		"two paragraphs": {
			body: "One\nparagraph.\n\nAnother\none.",
			want: "One paragraph.\n\nAnother one.",
		},
		"prose with options": {
			body: "Pass\n--mime\nto name the type.",
			want: "Pass --mime to name the type.",
		},
		"prose with operators": {
			body: "It stores type || 'text', a && b, and\n=== for\nequality.",
			want: "It stores type || 'text', a && b, and\n=== for equality.",
		},
		"prose that starts like a trailer": {
			body: "Records: hold the state of a document, and are rewritten.",
			want: "Records: hold the state of a document,\nand are rewritten.",
		},
		"prose in another alphabet": {
			body: "Größere Änderungen brauchen für das Öl äöü.",
			want: "Größere Änderungen brauchen für das Öl\näöü.",
		},
		"prose that is not UTF-8": {
			body: "A line with a byte that is no character, \xff, is wrapped.",
			want: "A line with a byte that is no character,\n\xff, is wrapped.",
		},
		"inline code and URLs": {
			body: "Run `git log --oneline --graph --all | less` or see https://example.com/a/long/path/to/a/page today.",
			want: "Run\n`git log --oneline --graph --all | less`\nor see\nhttps://example.com/a/long/path/to/a/page\ntoday.",
		},
		"prose that starts with a quotation": {
			body: "\"Quoted\"\nprose.",
			want: "\"Quoted\" prose.",
		},
		"prose that starts with a number": {
			body: "2 more\ncases.",
			want: "2 more cases.",
		},
		"columns in the inline code of a URL": {
			body: "See https://example.com/`a | b`\ntoday.",
			want: "See https://example.com/`a | b` today.",
		},
		"prose after a line that ends with code": {
			body: "This line ends with `code`\nand goes on.",
			want: "This line ends with `code` and goes on.",
		},
		"list item": {
			body: "- An item with more words than fit on one line of it.\n- Another.",
			want: "- An item with more words than fit on\n  one line of it.\n- Another.",
		},
		"list item broken by its author": {
			body: "10. An item\n    in three\n    lines.",
			want: "10. An item in three lines.",
		},
		"list item with an unindented line": {
			body: "* An item\nin two lines.",
			want: "* An item in two lines.",
		},
		"list numbered with parentheses": {
			body: "1) One\n2) Two",
		},
		"list with the digits of another alphabet": {
			body: "١. One\n٢. An item with more words than fit on one line.",
			want: "١. One\n٢. An item with more words than fit on\n   one line.",
		},
		"nested list": {
			body: "- One\n  - An item with more words than fit on one line.",
			want: "- One\n  - An item with more words than fit on\n    one line.",
		},
		"indented code in a list item": {
			body: "- One\n      make all\n- Two",
		},
		"fenced code in a list item": {
			body: "- One\n  ```sh\n  make a\n  make b\n  ```\n\nMore\nprose.",
			want: "- One\n  ```sh\n  make a\n  make b\n  ```\n\nMore prose.",
		},
		"unindented line below a hyphen": {
			body: "- One\nand a line that may be of a diff.",
		},
		"unindented line below a plus": {
			body: "+ One\nand a line that may be of a diff.",
		},
		"unindented line below an indented item": {
			body: "Run:\n\n    - a\n    - b\nThen stop.",
		},
		"spacing of a line that fits": {
			body: "- name        and  a  value  of 40 long.\n\nReverts: A  B",
		},
		"trailer": {
			body: "Reverts: a value with more words than fit on a line.",
			want: "Reverts: a value with more words than\n  fit on a line.",
		},
		"trailers below each other": {
			body: "signed-off-by: A <a@example.com>\nCo-authored-by: B <b@example.com>",
		},
		"breaking change": {
			body: "BREAKING CHANGE: a value with more\nwords than fit on a line.",
			want: "BREAKING CHANGE: a value with more words\nthan fit on a line.",
		},
		"trailer without a value": {
			body: "Some prose.\nSigned-off-by:\nA name",
		},
		"issue references": {
			body: "Some prose.\nCloses #1\nRefs ABC-2, ABC-3, ABC-4, ABC-5, ABC-6, ABC-7.",
		},
		"code": {
			body: "Some prose.\n```sh\nmake   all\nmake install with more arguments than fit on it\n~~~\n``\n````\nMore\nprose.",
			want: "Some prose.\n```sh\nmake   all\nmake install with more arguments than fit on it\n~~~\n``\n````\nMore prose.",
		},
		"code between tildes": {
			body: "~~~\nmake a\nmake b\n~~~",
		},
		"markup": {
			body: "<a>\n<b/>\n</a>",
		},
		"diff": {
			body: "Some prose.\n--- a/file\n+++ b/file\n@@ -1,2 +1,2 @@ func main() { // which is long\n-old\n+new",
		},
		"indented text": {
			body: "    a command with more arguments than fit on one line",
		},
		"other line breaks": {
			body: "One\r\ntwo\rthree\u2028four.",
			want: "One two three four.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want := subject + "\n\n" + tt.want + "\n"
			if tt.want == "" {
				want = subject + "\n\n" + tt.body + "\n"
			}

			got := format(subject+"\n\n"+tt.body, 40)
			if got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if again := format(got, 40); again != got {
				t.Errorf("formatting it again gives:\n%s\nwant:\n%s", again, got)
			}
		})
	}
}

// Each has a structure of its own, also right below prose.
func TestFormatKeepsStructuredLines(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"State | Status", "| a |", "a\tb", "> a quote", "# a heading", "---", "===", "***",
		"$ make", "./run", "{", "[", "A hard break  ", "One after `code`  ", "Another \\",
		"old mode 100644", "new file mode 100755", "similarity index 90%", "dissimilarity index 9%",
		"rename from a", "copy to b", "index 12ab..34cd", "index 12ab..34cd 100644", "Binary files a and b differ",
		"--- a/file", "+++ b/file", "@@ -1 +1,2 @@ func", "-old", "+",
	} {
		message := subject + "\n\nSome prose.\n" + line + "\n"
		if got := format(message, 40); got != message {
			t.Errorf("format(%q) = %q", message, got)
		}
	}
}

func TestFormatKeepsTheSubject(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"":                       "",
		"\n\n":                   "",
		"Added.":                 "Added.\n",
		"feat: add\n\n\n":        "feat: add\n",
		"feat: add\n\f":          "feat: add\n",
		strings.Repeat("a ", 60): strings.Repeat("a ", 60) + "\n",
		"feat: add\r\nA body":    "feat: add\nA body\n",
	} {
		if got := format(in, 40); got != want {
			t.Errorf("format(%q) = %q; want %q", in, got, want)
		}
	}
}

// Git drops the lines of a trailer that are not indented.
func TestFormatKeepsTrailersWholeForGit(t *testing.T) {
	t.Parallel()

	const value = "Reverts: a value that its author broke across two lines, or that wraps\n"
	cmd := exec.Command("git", "interpret-trailers", "--parse", "--no-divider")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdin = strings.NewReader(format(subject+"\n\nA body.\n\n"+strings.Replace(value, "two ", "two\n", 1), 40))

	got, err := cmd.Output()
	if err != nil || string(got) != value {
		t.Errorf("Git reads %q, %v; want %q", got, err, value)
	}
}

// Whatever the description, format changes only white space.
func FuzzFormat(f *testing.F) {
	f.Add(subject+"\n\nSome prose\nin two lines.\n\n- An item\n\nCloses #1", 40)
	f.Add("\n```\ncode\n", 1)
	f.Fuzz(func(t *testing.T, message string, width int) {
		got := format(message, width)

		if !slices.Equal(strings.Fields(got), strings.Fields(message)) {
			t.Errorf("format(%q, %d) = %q, which has other words", message, width, got)
		}
		if got != "" && (!strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n")) {
			t.Errorf("format(%q, %d) = %q, which does not end with one line break", message, width, got)
		}
	})
}
