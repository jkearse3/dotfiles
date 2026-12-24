package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// render returns the page of a file with the given source, labeled plan.md.
func render(t *testing.T, source string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, source)
	text, err := readMarkdown(path)
	if err != nil {
		t.Fatal(err)
	}

	var page strings.Builder
	if err := renderPage(&page, text, "plan.md"); err != nil {
		t.Fatal(err)
	}

	return page.String()
}

// between returns the part of text after start and before end.
func between(t *testing.T, text, start, end string) string {
	t.Helper()

	_, rest, ok := strings.Cut(text, start)
	part, _, closed := strings.Cut(rest, end)
	if !ok || !closed {
		t.Fatalf("no %s…%s in %s", start, end, text)
	}

	return part
}

func TestPageBody(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct{ source, want string }{
		"lines of the outermost blocks": {
			"# Plan\n\nOne\ntwo.\n\n> quoted\n\n    code\n",
			`<h1 data-source-line="1">Plan</h1>
<p data-source-line="3">One
two.</p>
<blockquote data-source-line="6"><p>quoted</p>
</blockquote>
<pre data-source-line="8"><code>code
</code></pre>
`,
		},
		"lines after front matter, which does not show": {
			"---\ntitle: a\n---\nText\n",
			"<p data-source-line=\"4\">Text</p>\n",
		},
		"empty front matter": {
			"---\n---\nText\n",
			"<p data-source-line=\"3\">Text</p>\n",
		},
		"a rule is not front matter": {
			"---\n\nText\n",
			"<hr data-source-line=\"1\">\n<p data-source-line=\"3\">Text</p>\n",
		},
		"lines that end as on Windows": {
			"One\r\n\r\n```\r\na\r\nb\r\n```\r\n",
			"<p data-source-line=\"1\">One</p>\n<pre data-source-line=\"3\"><code>a\nb\n</code></pre>\n",
		},
		"diagrams and other code": {
			"```mermaid\na --> b\n```\n\n- ```mermaid\n  c\n  ```\n\n```go\na < b\n```\n",
			`<pre class="mermaid" data-source-line="1">a --&gt; b
</pre>
<ul data-source-line="5">
<li>
<pre class="mermaid">c
</pre>
</li>
</ul>
<pre data-source-line="9"><code>a &lt; b
</code></pre>
`,
		},
		"HTML is text": {
			"<script>alert(1)</script>\n\nan <img src=x onerror=alert(1)>\n",
			`<p data-source-line="1">&lt;script&gt;alert(1)&lt;/script&gt;</p>
<p data-source-line="3">an &lt;img src=x onerror=alert(1)&gt;</p>
`,
		},
		"a link cannot run a script": {
			"[a](javascript:alert(1)) [b](JavaScript:alert(1)) [c](data:text/html,x) [d](other.md#e)\n",
			`<p data-source-line="1"><a href="">a</a> <a href="">b</a> <a href="">c</a> <a href="other.md#e">d</a></p>
`,
		},
		"two tildes delete, one is a tilde": {
			"~~gone~~ ~kept~ ~/one:~/two\n",
			"<p data-source-line=\"1\"><del>gone</del> ~kept~ ~/one:~/two</p>\n",
		},
		"tasks, and a link that looks like one": {
			"- [ ] open\n- [X] done\n- [x](page.md)\n",
			`<ul data-source-line="1">
<li><input disabled="" type="checkbox"> open</li>
<li><input checked="" disabled="" type="checkbox"> done</li>
<li><a href="page.md">x</a></li>
</ul>
`,
		},
		"a table": {
			"Text\n\n| a |\n| - |\n| b |\n",
			`<p data-source-line="1">Text</p>
<table data-source-line="3">
<thead>
<tr>
<th>a</th>
</tr>
</thead>
<tbody>
<tr>
<td>b</td>
</tr>
</tbody>
</table>
`,
		},
		"bytes that are not UTF-8": {
			"a\xffb\n",
			"<p data-source-line=\"1\">a\uFFFDb</p>\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			body := between(t, render(t, tt.source), `<main class="margin-document">`, "</main>")
			if body != tt.want {
				t.Errorf("got\n%s\nwant\n%s", body, tt.want)
			}
		})
	}
}

// page.css and the reader rely on where these are.
func TestPageFootnotes(t *testing.T) {
	t.Parallel()

	body := between(t, render(t, "Claim[^why].\n\n[^why]: Reason.\n\nMore.\n"), `<main class="margin-document">`, "</main>")
	text, notes, ok := strings.Cut(body, "<div class=\"footnotes\" role=\"doc-endnotes\">\n<hr>\n")
	if !ok || !strings.Contains(text, `<p data-source-line="5">More.</p>`) || !strings.Contains(notes, "Reason.") {
		t.Errorf("got\n%s\nwant the note below the text", body)
	}
}

func TestPageTitle(t *testing.T) {
	t.Parallel()

	for source, want := range map[string]string{
		"## Part\n\n# The `plan` & <b>\n\n# Other\n": "The `plan` &amp; &lt;b&gt;",
		"Setext\n===\n":            "Setext",
		"```\n# code\n```\n":       "plan.md",
		"## No first-level one\n":  "plan.md",
		"---\n# comment\n---\nx\n": "plan.md",
		"":                         "plan.md",
	} {
		page := render(t, source)
		if got := between(t, page, "<title>", "</title>"); got != want {
			t.Errorf("%q: got the title %q; want %q", source, got, want)
		}
		if got := between(t, page, `<header class="margin-header">`, "</header>"); got != "plan.md" {
			t.Errorf("%q: got the label %q", source, got)
		}
	}
}
