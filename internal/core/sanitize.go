package core

import (
	"regexp"
	"strings"
)

// eventHandlerAttrRe matches HTML event-handler attributes (onclick, onerror,
// ontoggle, ...) that go-readability leaves intact in extracted article HTML.
// Shiori renders the stored HTML via template.HTML (bookmark content template),
// so any surviving handler executes in the viewer's browser.
var eventHandlerAttrRe = regexp.MustCompile(`(?i)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

// javascriptURIRe matches javascript: URIs in href/src/action attributes.
var javascriptURIRe = regexp.MustCompile(`(?i)\s+(href|src|action)\s*=\s*("|\')?\s*javascript:`)

// SanitizeArticleHTML strips event-handler attributes and javascript: URIs
// from readability-extracted HTML before it is stored and later rendered
// with template.HTML. This is defense-in-depth at the storage boundary:
// readability already removes <script>/<iframe>, but not on* attributes.
func SanitizeArticleHTML(html string) string {
	html = eventHandlerAttrRe.ReplaceAllString(html, "")
	// Neutralize any remaining javascript: URI by dropping the attribute value.
	html = javascriptURIRe.ReplaceAllString(html, " $1=$2about:blank")
	// Trim any double spaces introduced by attribute removal (cosmetic only).
	return strings.TrimSpace(html)
}
