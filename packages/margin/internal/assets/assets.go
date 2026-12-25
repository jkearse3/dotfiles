// Package assets holds the pages that margin serves and what they load.
package assets

import (
	"embed"
	"html/template"
)

// Files are the pages, scripts, and style sheets of this folder.
//
//go:embed *.css *.html *.js
var Files embed.FS

// Templates are the pages, each named after its file.
var Templates = template.Must(template.ParseFS(Files, "*.html"))
