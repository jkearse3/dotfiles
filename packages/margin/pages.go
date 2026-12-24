package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// handler serves these addresses. A document's token and the index path are secrets,
// and neither leads to the other.
//
//	/TOKEN/PATH                      a file below the document's root, Markdown as a page
//	/TOKEN/PATH.md?margin=comments   the comments on it as JSON; POST changes them
//	/TOKEN/PATH.md?margin=prompt     the message that `margin prompt` prints
//	INDEX                            the list of documents
//	INDEX/dismiss/TOKEN              POST retires the document's link
//	/-/                              what the pages load
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{token}/{path...}", s.serveFile)
	mux.HandleFunc("POST /{token}/{path...}", s.changeComments)
	mux.HandleFunc("GET "+s.indexPath, s.serveIndex)
	mux.HandleFunc("POST "+s.indexPath+"/dismiss/{token}", s.dismiss)
	mux.Handle("GET /-/assets/", http.StripPrefix("/-/", http.FileServerFS(assets)))
	mux.HandleFunc("GET /-/mermaid.min.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, s.mermaidPath)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Cache-Control", "no-store") // Reloading shows the file as it is now.
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Content-Type-Options", "nosniff")
		// A file must not run scripts here, where they could read the other files and
		// change comments. margin's own pages replace this.
		header.Set("Content-Security-Policy", "sandbox")
		mux.ServeHTTP(w, r)
	})
}

func (s *server) serveFile(w http.ResponseWriter, r *http.Request) {
	d, path, ok := s.findFile(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	if isMarkdown(path) {
		switch r.URL.Query().Get("margin") {
		case "comments":
			comments, err := s.comments.read(path)
			sendComments(w, comments, err)
		case "prompt":
			s.servePrompt(w, path)
		default:
			servePage(w, r, d.root, path)
		}

		return
	}

	serveAttachment(w, r, path)
}

// findFile returns the file that a request is for, and the document whose link leads
// to it. Neither ".." nor a symbolic link leads out of the document's root.
func (s *server) findFile(r *http.Request) (d document, path string, ok bool) {
	d, ok = s.documents.find(hasToken(r.PathValue("token")))
	if !ok {
		return document{}, "", false
	}

	path, err := filepath.EvalSymlinks(filepath.Join(d.root, r.PathValue("path")))
	if err != nil {
		return document{}, "", false
	}

	name, err := filepath.Rel(d.root, path)

	return d, path, err == nil && filepath.IsLocal(name) && isFile(path)
}

func servePage(w http.ResponseWriter, r *http.Request, root, path string) {
	source, err := readMarkdown(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	var page bytes.Buffer
	if err := renderPage(&page, source, pathBelow(root, path)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Del("Content-Security-Policy")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = page.WriteTo(w)
}

// serveAttachment serves the file at path as it is.
func serveAttachment(w http.ResponseWriter, r *http.Request, path string) {
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()

	start := make([]byte, 512) // As much as contentType looks at.
	size, _ := io.ReadFull(file, start)
	w.Header().Set("Content-Type", contentType(path, start[:size]))
	http.ServeContent(w, r, "", time.Time{}, file)
}

// contentType returns the type of the file at path, which begins with start. Text
// that browsers would download, such as a script or a CSV file, is plain text.
func contentType(path string, start []byte) string {
	byName := mime.TypeByExtension(filepath.Ext(path))
	byContent := http.DetectContentType(start)
	switch {
	case strings.HasPrefix(byContent, "text/") && !isShown(byName):
		return "text/plain; charset=utf-8"
	case byName != "":
		return byName
	default:
		return byContent
	}
}

// isShown reports whether browsers show text of the type contentType, other than
// plain text, instead of downloading it.
func isShown(contentType string) bool {
	kind, _, _ := strings.Cut(contentType, ";")
	switch kind {
	case "text/html", "text/css", "text/javascript", "application/json",
		"text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml":
		return true
	default:
		return false
	}
}

func (s *server) servePrompt(w http.ResponseWriter, path string) {
	message, err := s.comments.prompt(path)
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, failure{err.Error()})
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, message)
}

// maxChangeSize is far above any comment that a person types.
const maxChangeSize = 1_000_000

func (s *server) changeComments(w http.ResponseWriter, r *http.Request) {
	_, path, ok := s.findFile(r)
	if !ok || !isMarkdown(path) || r.URL.Query().Get("margin") != "comments" {
		http.NotFound(w, r)
		return
	}

	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChangeSize))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, failure{err.Error()})
		return
	}

	change, err := parseCommentChange(content)
	if err != nil {
		sendJSON(w, http.StatusBadRequest, failure{err.Error()})
		return
	}

	comments, err := s.comments.change(path, change.apply)
	sendComments(w, comments, err)
}

// failure is what page.js shows of a request that failed.
type failure struct {
	Error string `json:"error"`
}

// sendComments sends all comments on a document, or err when that is set.
func sendComments(w http.ResponseWriter, comments []comment, err error) {
	switch {
	case errors.Is(err, errNoComment):
		sendJSON(w, http.StatusNotFound, failure{err.Error()})
	case err != nil:
		sendJSON(w, http.StatusInternalServerError, failure{err.Error()})
	default:
		sendJSON(w, http.StatusOK, struct {
			Comments []comment `json:"comments"`
		}{comments})
	}
}

func sendJSON(w http.ResponseWriter, status int, content any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(content)
}

func (s *server) serveIndex(w http.ResponseWriter, _ *http.Request) {
	type row struct {
		Title, Path, Token string
		URL                string // "" when the file is gone
	}
	var rows []row
	for _, d := range s.documents.list() {
		shown := row{
			Title: d.title(),
			Path:  d.path,
			Token: d.token,
		}
		if d.isAvailable() {
			shown.URL = d.url("")
		}

		rows = append(rows, shown)
	}

	var page bytes.Buffer
	if err := templates.ExecuteTemplate(&page, "index.html", struct {
		IndexPath string
		Rows      []row
	}{s.indexPath, rows}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = page.WriteTo(w)
}

// dismiss retires a document's link. An old list may still offer one that is gone.
func (s *server) dismiss(w http.ResponseWriter, r *http.Request) {
	s.documents.remove(hasToken(r.PathValue("token")))
	http.Redirect(w, r, s.indexPath, http.StatusSeeOther)
}
