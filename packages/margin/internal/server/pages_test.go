package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/margin/internal/comment"
)

// startPages serves the pages of a new server.
func startPages(t *testing.T) *server {
	t.Helper()

	s := newServer("", t.TempDir(), "")
	pages := httptest.NewServer(s.handler())
	t.Cleanup(pages.Close)
	s.origin = pages.URL

	return s
}

// response is what a page answers with.
type response struct {
	*http.Response
	body string
}

// send sends a request and returns the response, to which a redirect leads.
func send(t *testing.T, method, url, body string) response {
	t.Helper()

	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()

	content, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}

	return response{answer, string(content)}
}

func TestServeFiles(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	dir := t.TempDir()
	root := filepath.Join(dir, "repository")
	for path, content := range map[string]string{
		"docs/plan.md":     "# Plan\n",
		"docs/dot.svg":     "<svg/>",
		"docs/evil.html":   "<script>alert(1)</script>",
		"docs/default.nix": "{ }\n",
		"docs/run.sh":      "#!/bin/sh\n",
		"docs/view.ts":     "<A>(a: A) => a\n",
		"docs/table.csv":   "a,b\n",
		"docs/print.pdf":   "%PDF-1.7\n",
		"docs/data.json":   "{}",
		"docs/data":        "\x00\x01",
		"top.md":           "# Top\n",
		".git":             "",
		"../secret.txt":    "secret",
	} {
		clitest.WriteFile(t, filepath.Join(root, path), content)
	}
	for link, target := range map[string]string{
		"inside.md":   "docs/plan.md",
		"outside.txt": filepath.Join(dir, "secret.txt"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	link := s.origin + "/" + s.documents.Register(filepath.Join(root, "docs", "plan.md")).Token

	const page, text = "text/html; charset=utf-8", "text/plain; charset=utf-8"
	for path, want := range map[string]struct{ kind, body string }{
		"/docs/plan.md":     {page, "<title>Plan</title>"},
		"/top.md":           {page, "<title>Top</title>"},
		"/inside.md":        {page, "docs/plan.md</header>"},
		"/docs/evil.html":   {page, "<script>alert(1)</script>"},
		"/docs/dot.svg":     {"image/svg+xml", "<svg/>"},
		"/docs/data.json":   {"application/json", "{}"},
		"/docs/default.nix": {text, "{ }\n"},
		"/docs/run.sh":      {text, "#!/bin/sh\n"},
		"/docs/view.ts":     {text, "<A>(a: A) => a\n"},
		"/docs/table.csv":   {text, "a,b\n"},
		"/docs/print.pdf":   {"application/pdf", "%PDF"},
		"/docs/data":        {"application/octet-stream", "\x00\x01"},
	} {
		got := send(t, "GET", link+path, "")
		if got.StatusCode != http.StatusOK || got.Header.Get("Content-Type") != want.kind || !strings.Contains(got.body, want.body) {
			t.Errorf("%s: got %s, %s, %s", path, got.Status, got.Header.Get("Content-Type"), got.body)
		}

		// Only the pages that margin makes may run scripts.
		policy := "sandbox"
		if strings.HasSuffix(path, ".md") {
			policy = ""
		}
		if got.Header.Get("Content-Security-Policy") != policy {
			t.Errorf("%s: got the policy %q; want %q", path, got.Header.Get("Content-Security-Policy"), policy)
		}
		for name, value := range map[string]string{
			"Cache-Control":          "no-store",
			"Referrer-Policy":        "no-referrer",
			"X-Content-Type-Options": "nosniff",
		} {
			if got.Header.Get(name) != value {
				t.Errorf("%s: got %s: %q", path, name, got.Header.Get(name))
			}
		}
	}

	for _, url := range []string{
		link + "/../secret.txt",
		link + "/%2E%2E/secret.txt",
		link + "/docs/%2E%2E%2F%2E%2E%2Fsecret.txt",
		link + "/outside.txt",
		link + "/docs",
		link + "/",
		link + "/gone.md",
		link + "/a%00.md",
		s.origin + "/docs/plan.md",
		s.origin + "/WRONG/docs/plan.md",
		s.origin + "/",
	} {
		if got := send(t, "GET", url, ""); got.StatusCode != http.StatusNotFound || strings.Contains(got.body, "secret") {
			t.Errorf("%s: got %s, %s; want it not found", url, got.Status, got.body)
		}
	}
}

// The machine decides which type a file's name stands for.
func TestIsShown(t *testing.T) {
	t.Parallel()

	for contentType, want := range map[string]bool{
		"text/html; charset=utf-8": true,
		"text/css":                 true,
		"text/javascript":          true,
		"application/json":         true,
		"text/xml; charset=utf-8":  true,
		"application/xhtml+xml":    true,
		"image/svg+xml":            true,
		"text/csv; charset=utf-8":  false,
		"text/calendar":            false,
		"application/x-sh":         false,
		"application/gpx+xml":      false,
		"image/x-xpixmap":          false,
		"video/mp2t":               false,
		"":                         false,
	} {
		if got := isShown(contentType); got != want {
			t.Errorf("%q: got %t; want %t", contentType, got, want)
		}
	}
}

func TestServeAFileAsItIsNow(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "# Before\n")
	url := s.documents.Register(path).URL(s.origin)
	send(t, "GET", url, "")

	clitest.WriteFile(t, path, "# After\n")

	if got := send(t, "GET", url, ""); !strings.Contains(got.body, "<title>After</title>") {
		t.Errorf("got %s", got.body)
	}
}

// The browser loads each of these for a page.
func TestPagesLoadWhatTheyNeed(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	s.mermaidPath = filepath.Join(t.TempDir(), "mermaid.min.js")
	clitest.WriteFile(t, s.mermaidPath, "mermaid")
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "text\n")

	pages := send(t, "GET", s.documents.Register(path).URL(s.origin), "").body +
		send(t, "GET", s.origin+s.indexPath, "").body
	loaded := 0
	for _, attribute := range []string{` src="`, `<link rel="stylesheet" href="`} {
		for _, rest := range strings.Split(pages, attribute)[1:] {
			address, _, _ := strings.Cut(rest, `"`)
			want := "text/css; charset=utf-8"
			if strings.HasSuffix(address, ".js") {
				want = "text/javascript; charset=utf-8"
			}

			got := send(t, "GET", s.origin+address, "")
			if got.StatusCode != http.StatusOK || got.Header.Get("Content-Type") != want || got.body == "" {
				t.Errorf("%s: got %s, %s", address, got.Status, got.Header.Get("Content-Type"))
			}
			loaded++
		}
	}
	if loaded != 5 {
		t.Errorf("the pages load %d files; want 5", loaded)
	}
}

func TestIndex(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	index := s.origin + s.indexPath
	if got := send(t, "GET", index, ""); !strings.Contains(got.body, "No active documents") {
		t.Errorf("without documents: got %s", got.body)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "two & three", "plan.md")
	clitest.WriteFile(t, path, "# <script>bad()</script>\n")
	kept := s.documents.Register(path)
	gone := s.documents.Register(filepath.Join(dir, "gone.md"))

	got := send(t, "GET", index, "")
	for _, want := range []string{
		"Active documents <span>2</span>",
		`<a href="` + kept.URL("") + `">&lt;script&gt;bad()&lt;/script&gt;</a>`,
		"<code>" + dir + "/two &amp; three/plan.md</code>",
		">Unavailable</span>",
		`action="` + s.indexPath + "/dismiss/" + gone.Token + `"`,
	} {
		if !strings.Contains(got.body, want) {
			t.Errorf("no %s in\n%s", want, got.body)
		}
	}
	if policy := got.Header.Get("Content-Security-Policy"); !strings.HasPrefix(policy, "default-src 'none';") {
		t.Errorf("got the policy %q", policy)
	}
	if strings.Contains(send(t, "GET", kept.URL(s.origin), "").body, s.indexPath) {
		t.Error("a document's page gives the list away")
	}

	// The second time is from an old list, which leads back to a new one.
	for range 2 {
		got = send(t, "POST", index+"/dismiss/"+gone.Token, "")
		if got.StatusCode != http.StatusOK || got.Request.URL.Path != s.indexPath || strings.Contains(got.body, "gone.md") {
			t.Errorf("after dismissing: got %s at %s: %s", got.Status, got.Request.URL, got.body)
		}
	}
	if len(s.documents.List()) != 1 {
		t.Errorf("got the documents %+v; want only the other one", s.documents.List())
	}
}

// Who has a document's link must not get at the other documents.
func TestDocumentLinkDoesNotOpenTheIndex(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "")
	token := s.documents.Register(path).Token

	if got := send(t, "GET", s.origin+"/-/documents/"+token, ""); got.StatusCode != http.StatusNotFound {
		t.Errorf("the list: got %s", got.Status)
	}
	if got := send(t, "POST", s.origin+"/-/documents/"+token+"/dismiss/"+token, ""); got.StatusCode != http.StatusNotFound {
		t.Errorf("dismissing: got %s", got.Status)
	}
	if len(s.documents.List()) != 1 {
		t.Error("the document was dismissed")
	}
}

func TestCommentsOfAPage(t *testing.T) {
	t.Parallel()

	s := startPages(t)
	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "plan.md"), "# Plan\n\nThis is the plan.\n")
	clitest.WriteFile(t, filepath.Join(dir, "notes.txt"), "the plan")
	link := s.documents.Register(filepath.Join(dir, "plan.md")).URL(s.origin)
	comments := link + "?margin=comments"

	if got := send(t, "GET", comments, ""); got.StatusCode != http.StatusOK || got.body != `{"comments":[]}`+"\n" {
		t.Errorf("before the first: got %s, %s", got.Status, got.body)
	}

	// change sends a change and returns the comments it leaves.
	change := func(t *testing.T, content string) []comment.Comment {
		t.Helper()

		got := send(t, "POST", comments, content)
		var answer struct{ Comments []comment.Comment }
		if err := json.Unmarshal([]byte(got.body), &answer); err != nil || got.StatusCode != http.StatusOK {
			t.Fatalf("%s: got %s, %s", content, got.Status, got.body)
		}

		return answer.Comments
	}

	added := change(t, `{"action": "add", "comment":
		{"quote": "the plan", "prefix": "This is ", "suffix": ".", "line_hint": 3, "body": "Which one?"}}`)
	if len(added) != 1 || added[0].Body != "Which one?" || *added[0].LineHint != 3 || added[0].Status != comment.StatusOpen {
		t.Fatalf("got %+v", added)
	}
	id := added[0].ID

	message := "Review comments on `" + filepath.Join(dir, "plan.md") + "`, each quoting the passage it is about:\n\n" +
		"1. Line 3:\n   > the plan\n   Which one?\n"
	if got := send(t, "GET", link+"?margin=prompt", ""); got.body != message || got.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("got the message %s, %s", got.Header.Get("Content-Type"), got.body)
	}

	resolved := change(t, `{"action": "set-status", "id": "`+id+`", "status": "resolved"}`)
	if len(resolved) != 1 || resolved[0].Status != comment.StatusResolved {
		t.Errorf("got %+v", resolved)
	}
	if got := send(t, "GET", link+"?margin=prompt", ""); got.StatusCode != http.StatusOK || got.body != "" {
		t.Errorf("without an open comment: got the message %s, %q", got.Status, got.body)
	}

	for _, tt := range []struct {
		url, content string
		status       int
	}{
		{comments, `{"action": "rename"}`, http.StatusBadRequest},
		{comments, `{"action": "delete", "id": "` + strings.Repeat("a", maxChangeSize) + `"}`, http.StatusBadRequest},
		{comments, `{"action": "delete", "id": "gone"}`, http.StatusNotFound},
		{link, `{"action": "delete", "id": "` + id + `"}`, http.StatusNotFound},
		{strings.Replace(comments, "plan.md", "notes.txt", 1), `{}`, http.StatusNotFound},
	} {
		got := send(t, "POST", tt.url, tt.content)
		if got.StatusCode != tt.status {
			t.Errorf("%s of %.40q: got %s, %s", tt.url, tt.content, got.Status, got.body)
		}
		if tt.url == comments && !strings.HasPrefix(got.body, `{"error":"`) {
			t.Errorf("%.40q: got %s; want the error for the page to show", tt.content, got.body)
		}
	}

	if left := change(t, `{"action": "delete", "id": "`+id+`"}`); left == nil || len(left) != 0 {
		t.Errorf("got %#v; want an empty list", left)
	}

	clitest.WriteFile(t, filepath.Join(s.comments.StateHome, "margin", dir, "plan.md.json"), "{ not json")
	for _, query := range []string{"comments", "prompt"} {
		got := send(t, "GET", link+"?margin="+query, "")
		if got.StatusCode != http.StatusInternalServerError || !strings.Contains(got.body, "is not a margin comment file") {
			t.Errorf("%s of a broken file: got %s, %s", query, got.Status, got.body)
		}
	}
}
