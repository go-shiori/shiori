package core

import (
	"strings"
	"testing"
)

func TestSanitizeArticleHTMLStripsEventHandlers(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"img onerror", `<p><img src="https://example.com/x" onerror="alert(1)"></p>`},
		{"a onclick double", `<a href="https://example.com" onclick="alert(3)">x</a>`},
		{"a onclick single", `<a href='https://example.com' onclick='alert(3)'>x</a>`},
		{"details ontoggle", `<details open ontoggle="alert(5)"><summary>s</summary></details>`},
		{"unquoted handler", `<img src=x onerror=alert(1)>`},
		{"mixed case", `<div ONCLICK="alert(1)">x</div>`},
		{"javascript uri", `<a href="javascript:alert(1)">x</a>`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := SanitizeArticleHTML(tc.in)
			low := strings.ToLower(out)
			for _, bad := range []string{"onerror", "onclick", "ontoggle", "javascript:"} {
				if strings.Contains(low, bad) {
					// javascript: href is rewritten to about:blank; handlers must be gone.
					if bad == "javascript:" && strings.Contains(low, "about:blank") {
						continue
					}
					t.Fatalf("sanitized HTML still contains %q: %s", bad, out)
				}
			}
		})
	}
}

func TestSanitizeArticleHTMLPreservesSafeMarkup(t *testing.T) {
	in := `<p><img src="https://example.com/x" alt="pic"><a href="https://example.com">link</a></p>`
	out := SanitizeArticleHTML(in)
	if !strings.Contains(out, `src="https://example.com/x"`) {
		t.Fatalf("safe img src lost: %s", out)
	}
	if !strings.Contains(out, `href="https://example.com"`) {
		t.Fatalf("safe href lost: %s", out)
	}
}
