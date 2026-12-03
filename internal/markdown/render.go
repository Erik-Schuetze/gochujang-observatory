// Package markdown renders untrusted research prose. Raw HTML is escaped by
// goldmark and the result is sanitized again before it is exposed as
// template.HTML. No other package should construct trusted HTML from records.
package markdown

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type Renderer struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

func New() *Renderer {
	r := &Renderer{}
	r.md = goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote, &codeExtender{}),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithHardWraps()),
	)
	r.policy = newPolicy()
	return r
}

// codeExtender adds highlighting without replacing the renderer that the GFM
// and footnote extensions registered. Replacing the renderer would leave their
// node kinds unregistered and panic during rendering.
type codeExtender struct{}

func (e *codeExtender) Extend(m goldmark.Markdown) {
	m.Renderer().AddOptions(renderer.WithNodeRenderers(
		util.Prioritized(&codeRenderer{}, 100),
		util.Prioritized(&rawHTMLRenderer{}, 100),
	))
}

// rawHTMLRenderer shows raw HTML as inert text. It does not execute or pass it
// through; bluemonday remains the second pass.
type rawHTMLRenderer struct{}

func (r *rawHTMLRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHTMLBlock, r.renderBlock)
	reg.Register(ast.KindRawHTML, r.renderRaw)
}

func (r *rawHTMLRenderer) renderBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	text := strings.TrimSpace(linesText(source, node.Lines()))
	if text == "" {
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString(`<pre class="raw-html">`)
	_, _ = w.WriteString(template.HTMLEscapeString(text))
	_, _ = w.WriteString(`</pre>`)
	return ast.WalkContinue, nil
}

func (r *rawHTMLRenderer) renderRaw(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	raw, ok := node.(*ast.RawHTML)
	if !ok || raw == nil {
		return ast.WalkContinue, nil
	}
	text := strings.TrimSpace(linesText(source, raw.Segments))
	if text == "" {
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString(`<span class="raw-html">`)
	_, _ = w.WriteString(template.HTMLEscapeString(text))
	_, _ = w.WriteString(`</span>`)
	return ast.WalkContinue, nil
}

func (r *Renderer) Render(source string) template.HTML {
	source = strings.TrimSpace(source)
	if source == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := r.md.Convert([]byte(source), &buf); err != nil {
		return template.HTML("<p>" + template.HTMLEscapeString(source) + "</p>")
	}
	return template.HTML(r.policy.SanitizeBytes(buf.Bytes()))
}

// Snippet renders an FTS snippet. The API uses bracketed terms, not HTML. We
// escape everything and mark exact bracketed spans.
func Snippet(source string) template.HTML {
	source = strings.TrimSpace(source)
	if source == "" {
		return ""
	}
	var b strings.Builder
	for len(source) > 0 {
		open := strings.IndexByte(source, '[')
		if open < 0 {
			b.WriteString(template.HTMLEscapeString(source))
			break
		}
		close := strings.IndexByte(source[open:], ']')
		if close < 0 {
			b.WriteString(template.HTMLEscapeString(source))
			break
		}
		close += open
		b.WriteString(template.HTMLEscapeString(source[:open]))
		inner := source[open+1 : close]
		if inner != "" {
			b.WriteString("<mark>")
			b.WriteString(template.HTMLEscapeString(inner))
			b.WriteString("</mark>")
		}
		source = source[close+1:]
	}
	return template.HTML(b.String())
}

func newPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements(
		"p", "br", "hr",
		"h1", "h2", "h3", "h4", "h5", "h6",
		"ul", "ol", "li",
		"blockquote", "pre", "code", "em", "strong", "del", "ins",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td",
		"sup", "sub", "section", "div", "span",
	)
	p.AllowAttrs("href", "title").OnElements("a")
	p.AllowAttrs("class").OnElements("code", "pre", "span")
	p.AllowAttrs("id").OnElements("sup", "li", "section", "div")
	p.AllowAttrs("role").OnElements("div", "section")
	p.AllowAttrs("align").OnElements("th", "td")
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowRelativeURLs(true)
	p.RequireParseableURLs(true)
	p.RequireNoFollowOnFullyQualifiedLinks(true)
	p.RequireNoFollowOnLinks(true)
	p.SkipElementsContent("script", "style", "iframe", "object", "embed")
	return p
}

type codeRenderer struct{}

func (r *codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.renderFenced)
	reg.Register(ast.KindCodeBlock, r.renderIndented)
}

func (r *codeRenderer) renderFenced(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	lang := strings.TrimSpace(string(n.Language(source)))
	if lang != "" {
		if i := strings.IndexAny(lang, " \t{"); i >= 0 {
			lang = lang[:i]
		}
	}
	return writeHighlighted(w, source, n, lang)
}

func (r *codeRenderer) renderIndented(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	return writeHighlighted(w, source, node, "")
}

func linesText(source []byte, lines *text.Segments) string {
	if lines == nil {
		return ""
	}
	var b strings.Builder
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(source))
	}
	return b.String()
}

func writeHighlighted(w util.BufWriter, source []byte, node ast.Node, lang string) (ast.WalkStatus, error) {
	code := linesText(source, node.Lines())
	lexer := lexers.Get(lang)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)
	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		_, _ = w.WriteString("<pre><code>")
		_, _ = w.WriteString(template.HTMLEscapeString(code))
		_, _ = w.WriteString("</code></pre>")
		return ast.WalkContinue, nil
	}
	style := styles.Get("github")
	if style == nil {
		style = styles.Fallback
	}
	formatter := chromahtml.New(chromahtml.WithClasses(true))
	var buf bytes.Buffer
	if err := formatter.Format(&buf, style, iterator); err != nil {
		_, _ = w.WriteString("<pre><code>")
		_, _ = w.WriteString(template.HTMLEscapeString(code))
		_, _ = w.WriteString("</code></pre>")
		return ast.WalkContinue, nil
	}
	_, err = w.Write(buf.Bytes())
	if err != nil {
		return ast.WalkContinue, fmt.Errorf("markdown: write highlighted code: %w", err)
	}
	return ast.WalkContinue, nil
}
