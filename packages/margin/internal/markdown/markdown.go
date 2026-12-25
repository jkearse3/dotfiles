// Package markdown reads Markdown files and renders them as pages.
package markdown

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"html/template"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/jkearse3/dotfiles/packages/margin/internal/assets"
)

// RenderPage writes the page that shows the Markdown source under label, such as its
// path. Relative links in it start from the page's own address.
func RenderPage(w io.Writer, source []byte, label string) error {
	root := parse(source)

	var body bytes.Buffer
	if err := dialect.Renderer().Render(&body, source, root); err != nil {
		return err
	}

	return assets.Templates.ExecuteTemplate(w, "page.html", struct {
		Title, Label string
		Body         template.HTML
	}{
		Title: cmp.Or(firstHeading(root, source, 1), label),
		Label: label,
		Body:  template.HTML(body.String()),
	})
}

// frontMatter is the YAML that a document may start with.
var frontMatter = regexp.MustCompile(`\A---[ \t]*\n(?:.*\n)*?---[ \t]*(?:\n|\z)`)

// Read returns the text of the Markdown file at path, with "\n" at the end of each
// line. Front matter becomes empty lines, so it does not show and the lines after it
// keep their numbers.
func Read(path string) ([]byte, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	source = bytes.ToValidUTF8(source, []byte("\uFFFD"))
	source = bytes.ReplaceAll(source, []byte("\r\n"), []byte("\n"))
	source = bytes.ReplaceAll(source, []byte("\r"), []byte("\n"))

	return frontMatter.ReplaceAllFunc(source, func(lines []byte) []byte {
		return bytes.Repeat([]byte("\n"), bytes.Count(lines, []byte("\n")))
	}), nil
}

// lineAttribute gives each outermost block the line of the source it starts on, so
// that a comment can note about where its passage was.
const lineAttribute = "data-source-line"

// parse returns the root of source's blocks, with their line numbers.
func parse(source []byte) ast.Node {
	root := dialect.Parser().Parse(text.NewReader(source))

	line, counted := 1, 0
	for block := root.FirstChild(); block != nil; block = block.NextSibling() {
		start := block.Pos()
		if start < counted {
			continue // The list of footnotes has no place of its own.
		}

		line += bytes.Count(source[counted:start], []byte("\n"))
		counted = start
		block.SetAttributeString(lineAttribute, []byte(strconv.Itoa(line)))
	}

	return root
}

// Title returns the source of the first heading in source, a text that Read returned,
// of any level, or "" when it has none.
func Title(source []byte) string {
	return firstHeading(parse(source), source, 6)
}

// firstHeading returns the source of the first heading under root that is of level
// maxLevel or above it, or "" when there is none.
func firstHeading(root ast.Node, source []byte, maxLevel int) string {
	var heading []byte
	// Only the function it calls could fail.
	_ = ast.Walk(root, func(node ast.Node, _ bool) (ast.WalkStatus, error) {
		if h, ok := node.(*ast.Heading); ok && h.Level <= maxLevel {
			heading = h.Lines().Value(source)

			return ast.WalkStop, nil
		}

		return ast.WalkContinue, nil
	})

	return string(bytes.TrimSpace(heading))
}

// dialect reads CommonMark, and tables, ~~deleted~~ text, task lists, and
// footnotes. It has no parser of HTML, so a document's HTML shows as text and cannot
// run scripts in the page.
var dialect = newDialect()

func newDialect() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(without(parser.DefaultBlockParsers(), parser.NewHTMLBlockParser())...),
			parser.WithInlineParsers(without(parser.DefaultInlineParsers(), parser.NewRawHTMLParser())...),
			parser.WithInlineParsers(
				util.Prioritized(onlyAt{
					InlineParser: extension.NewTaskCheckBoxParser(),
					start:        regexp.MustCompile(`^\[[ xX]\]\s`), // [x](page.md) is a link.
				}, 0),
				util.Prioritized(onlyAt{
					InlineParser: extension.NewStrikethroughParser(),
					start:        regexp.MustCompile(`^~~`), // ~/one and ~/two are paths.
				}, 500),
			),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		)),
		goldmark.WithExtensions(extension.Table, extension.Footnote),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(codeRenderer{}, 100),
			util.Prioritized(extension.NewTaskCheckBoxHTMLRenderer(), 500),
			util.Prioritized(extension.NewStrikethroughHTMLRenderer(), 500),
		)),
	)
}

func without(parsers []util.PrioritizedValue, unwanted any) []util.PrioritizedValue {
	return slices.DeleteFunc(parsers, func(p util.PrioritizedValue) bool { return p.Value == unwanted })
}

// onlyAt is an inline parser that reads only text beginning with start.
type onlyAt struct {
	parser.InlineParser
	start *regexp.Regexp
}

func (p onlyAt) Parse(parent ast.Node, block text.Reader, context parser.Context) ast.Node {
	if line, _ := block.PeekLine(); !p.start.Match(line) {
		return nil
	}

	return p.InlineParser.Parse(parent, block, context)
}

// codeRenderer writes code blocks with their line, which goldmark's own renderer
// leaves out, and those of Mermaid as page.js expects them.
type codeRenderer struct{}

func (codeRenderer) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(ast.KindCodeBlock, renderCode)
	r.Register(ast.KindFencedCodeBlock, renderCode)
}

func renderCode(w util.BufWriter, source []byte, block ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}

	var line, language string
	if value, ok := block.AttributeString(lineAttribute); ok {
		line = fmt.Sprintf(" %s=%q", lineAttribute, value)
	}
	if fenced, ok := block.(*ast.FencedCodeBlock); ok {
		language = string(fenced.Language(source))
	}

	code := html.EscapeString(string(block.Lines().Value(source)))
	var err error
	if language == "mermaid" {
		_, err = fmt.Fprintf(w, "<pre class=\"mermaid\"%s>%s</pre>\n", line, code)
	} else {
		_, err = fmt.Fprintf(w, "<pre%s><code>%s</code></pre>\n", line, code)
	}

	return ast.WalkSkipChildren, err
}
