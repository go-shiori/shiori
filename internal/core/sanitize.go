package core

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// allowedTags is the set of elements readability output may contain. Anything
// else (script, iframe, object, embed, form controls, svg/math, ...) is
// unwrapped so its text content survives but the element itself is dropped.
var allowedTags = map[string]bool{
	"a": true, "abbr": true, "article": true, "b": true, "bdi": true,
	"blockquote": true, "br": true, "caption": true, "cite": true,
	"code": true, "dd": true, "del": true, "details": true, "dfn": true,
	"div": true, "dl": true, "dt": true, "em": true, "figcaption": true,
	"figure": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "hr": true, "i": true, "img": true,
	"ins": true, "kbd": true, "li": true, "mark": true, "ol": true,
	"p": true, "pre": true, "q": true, "s": true, "samp": true,
	"section": true, "small": true, "span": true, "strong": true,
	"sub": true, "summary": true, "sup": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true,
	"time": true, "tr": true, "u": true, "ul": true, "var": true,
	"wbr": true,
}

// dropSubtreeTags carry executable or active content; unlike merely
// disallowed tags, their children must not survive either.
var dropSubtreeTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true,
	"embed": true, "form": true, "button": true, "input": true,
	"select": true, "textarea": true, "svg": true, "math": true,
	"link": true, "meta": true, "base": true, "template": true,
	"noscript": true, "title": true, "head": true, "frame": true,
	"frameset": true, "applet": true, "video": true, "audio": true,
	"source": true, "track": true,
}

// urlAttrsForTag lists attributes whose values are URLs and must use a safe
// scheme (http, https, mailto, fragment, or relative).
var urlAttrsForTag = map[string][]string{
	"a":   {"href"},
	"img": {"src"},
	"blockquote": {"cite"},
	"q":   {"cite"},
	"del": {"cite"},
	"ins": {"cite"},
}

// blockedGlobalAttrs are dropped from every element. Event handlers (on*),
// inline styles, srcdoc, and formaction-style vectors must never survive into
// template.HTML rendering.
var blockedGlobalAttrs = map[string]bool{
	"srcdoc": true, "style": true, "formaction": true, "xlink:href": true,
}

// SanitizeArticleHTML parses readability-extracted HTML and re-renders only
// an allowlist of benign elements/attributes. Shiori stores the result and
// later renders it via template.HTML (bookmark content template), while
// go-readability leaves on* event handlers, javascript: URIs, and svg/math
// payloads intact — all of which would execute in the viewer's browser.
// Parsing (rather than regex) makes this robust against malformed markup,
// comments, and quoted-attribute tricks.
func SanitizeArticleHTML(input string) string {
	doc, err := html.Parse(strings.NewReader(input))
	if err != nil {
		// html.Parse only fails on IO errors; fall back to empty rather than
		// storing unsanitized markup.
		return ""
	}

	body := findBody(doc)
	if body == nil {
		return ""
	}

	var buf bytes.Buffer
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		renderSanitized(&buf, c)
	}
	return buf.String()
}

func findBody(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Data == "body" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b := findBody(c); b != nil {
			return b
		}
	}
	return nil
}

func renderSanitized(buf *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		_ = html.Render(buf, n)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	}

	if n.Type != html.ElementNode {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderSanitized(buf, c)
		}
		return
	}

	tag := strings.ToLower(n.Data)
	if dropSubtreeTags[tag] {
		return
	}
	if !allowedTags[tag] {
		// Unwrap: keep children, drop the element itself.
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderSanitized(buf, c)
		}
		return
	}

	buf.WriteString("<")
	buf.WriteString(tag)
	for _, a := range n.Attr {
		if keepAttr := sanitizeAttr(buf, tag, a); keepAttr {
			// sanitizeAttr already wrote the attribute.
		}
	}
	buf.WriteString(">")
	if isVoidElement(tag) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		renderSanitized(buf, c)
	}
	buf.WriteString("</")
	buf.WriteString(tag)
	buf.WriteString(">")
}

// sanitizeAttr writes " key=\"value\"" to buf when the attribute survives.
func sanitizeAttr(buf *bytes.Buffer, tag string, a html.Attribute) bool {
	key := strings.ToLower(a.Key)
	if strings.HasPrefix(key, "on") || blockedGlobalAttrs[key] {
		return false
	}
	if isURLAttr(tag, key) && !isSafeURL(a.Val) {
		return false
	}
	if key == "href" || key == "src" || key == "cite" || key == "action" {
		if !isSafeURL(a.Val) {
			return false
		}
	}
	buf.WriteString(" ")
	buf.WriteString(key)
	buf.WriteString("=\"")
	buf.WriteString(html.EscapeString(a.Val))
	buf.WriteString("\"")
	return true
}

func isURLAttr(tag, key string) bool {
	for _, k := range urlAttrsForTag[tag] {
		if k == key {
			return true
		}
	}
	return false
}

// isSafeURL allows http/https/mailto, fragments, and relative URLs. It
// rejects javascript:, vbscript:, data:text/html, and control-char smuggled
// schemes (browsers strip tabs/newlines inside URLs before navigating).
func isSafeURL(raw string) bool {
	v := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, strings.TrimSpace(raw))
	if v == "" || strings.HasPrefix(v, "#") || strings.HasPrefix(v, "/") ||
		strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") ||
		strings.HasPrefix(v, "?") {
		return true
	}
	lower := strings.ToLower(v)
	if !strings.Contains(lower, ":") {
		return true // relative reference without scheme
	}
	for _, scheme := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return false
}

func isVoidElement(tag string) bool {
	switch tag {
	case "br", "hr", "img", "wbr":
		return true
	}
	return false
}
