package core

import (
	"net/url"
	"strings"
	"testing"

	"github.com/go-shiori/go-readability"
)

func TestSanitizeArticleHTMLStripsDangerousMarkup(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string // substrings that must NOT appear (case-insensitive)
	}{
		{"img onerror", `<p><img src="https://example.com/x" onerror="alert(1)"></p>`, []string{"onerror", "alert(1)"}},
		{"a onclick double", `<a href="https://example.com" onclick="alert(3)">x</a>`, []string{"onclick", "alert(3)"}},
		{"a onclick single", `<a href='https://example.com' onclick='alert(3)'>x</a>`, []string{"onclick", "alert(3)"}},
		{"details ontoggle", `<details open ontoggle="alert(5)"><summary>s</summary></details>`, []string{"ontoggle", "alert(5)"}},
		{"unquoted handler", `<img src=x onerror=alert(1)>`, []string{"onerror", "alert(1)"}},
		{"mixed case", `<div ONCLICK="alert(1)">x</div>`, []string{"onclick", "alert(1)"}},
		{"svg animate onbegin", `<svg><animate onbegin="alert(2)"></animate></svg>`, []string{"<svg", "onbegin", "alert(2)"}},
		{"math xlink", `<math><mi//xlink:href="data:x,<script>alert(4)</script>"></math>`, []string{"<math", "<script", "alert(4)"}},
		{"script tag", `<p>hi<script>alert(7)</script>bye</p>`, []string{"<script", "alert(7)"}},
		{"iframe", `<iframe src="https://evil.example"></iframe>`, []string{"<iframe", "evil.example"}},
		{"form button formaction", `<button formaction="javascript:alert(6)">b</button>`, []string{"<button", "formaction", "javascript:"}},
		{"javascript uri", `<a href="javascript:alert(1)">x</a>`, []string{"javascript:", "alert(1)"}},
		{"vbscript uri", `<a href="vbscript:msgbox(1)">x</a>`, []string{"vbscript:"}},
		{"data html uri", `<a href="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==">x</a>`, []string{"data:text/html"}},
		{"tab smuggled js", "<a href=\"java\tscript:alert(1)\">x</a>", []string{"javascript:", "alert(1)"}},
		{"style attr", `<p style="xss:expression(alert(1))">x</p>`, []string{"style=", "expression"}},
		{"comment handler", `<!-- <img src=x onerror=alert(1)> --><p>ok</p>`, []string{"onerror", "alert(1)"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := strings.ToLower(SanitizeArticleHTML(tc.in))
			for _, bad := range tc.want {
				if strings.Contains(out, strings.ToLower(bad)) {
					t.Fatalf("sanitized HTML still contains %q: %s", bad, out)
				}
			}
		})
	}
}

func TestSanitizeArticleHTMLPreservesSafeMarkup(t *testing.T) {
	in := `<p><img src="https://example.com/x" alt="pic"><a href="https://example.com">link text</a></p>`
	out := SanitizeArticleHTML(in)
	if !strings.Contains(out, `src="https://example.com/x"`) {
		t.Fatalf("safe img src lost: %s", out)
	}
	if !strings.Contains(out, `href="https://example.com"`) {
		t.Fatalf("safe href lost: %s", out)
	}
	if !strings.Contains(out, "link text") {
		t.Fatalf("link text lost: %s", out)
	}
	if !strings.Contains(out, "<p>") {
		t.Fatalf("paragraph wrapper lost: %s", out)
	}
}

func TestSanitizeArticleHTMLPreservesReadabilityShape(t *testing.T) {
	// Typical go-readability output: wrapper div kept, handlers gone.
	in := `<div id="readability-page-1" class="page"><p>Some article text with <strong>bold</strong> and <a href="/rel">a relative link</a>.</p></div>`
	out := SanitizeArticleHTML(in)
	if !strings.Contains(out, "<strong>bold</strong>") {
		t.Fatalf("strong markup lost: %s", out)
	}
	if !strings.Contains(out, `href="/rel"`) {
		t.Fatalf("relative href lost: %s", out)
	}
	if !strings.Contains(out, "Some article text") {
		t.Fatalf("article text lost: %s", out)
	}
}

// TestSanitizeReadabilityOutput is an end-to-end check of the exact
// readability -> sanitize chain used by ProcessBookmark.
func TestSanitizeReadabilityOutput(t *testing.T) {
	payload := `<!DOCTYPE html><html><head><title>Test Article</title></head><body><article>` +
		`<h1>Test Article</h1>` +
		`<p>This is a reasonably long paragraph of article text that should be picked up by the readability extractor as the main content candidate for this page.</p>` +
		`<p><img src="x" onerror="alert(1)"></p>` +
		`<p><svg><animate onbegin="alert(2)" attributeName="x" dur="1s"></animate></svg></p>` +
		`<p><a href="https://example.com" onclick="alert(3)">click me for more information about this topic today now please</a></p>` +
		`<p><details open ontoggle="alert(5)"><summary>details text here for scoring purposes</summary>more text</details></p>` +
		`<p>Final paragraph with plenty of ordinary article text so the extractor keeps this whole block as readable content.</p>` +
		`</article></body></html>`
	u, err := url.Parse("https://example.com/article")
	if err != nil {
		t.Fatal(err)
	}
	article, err := readability.FromReader(strings.NewReader(payload), u)
	if err != nil {
		t.Fatal(err)
	}
	out := strings.ToLower(SanitizeArticleHTML(article.Content))
	for _, bad := range []string{"onerror", "onbegin", "onclick", "ontoggle", "javascript:", "<script", "<svg", "alert("} {
		if strings.Contains(out, bad) {
			t.Fatalf("sanitized readability output still contains %q: %s", bad, out)
		}
	}
	if !strings.Contains(out, "reasonably long paragraph") {
		t.Fatalf("benign article text lost: %s", out)
	}
	if !strings.Contains(out, "https://example.com") {
		t.Fatalf("benign link lost: %s", out)
	}
}
