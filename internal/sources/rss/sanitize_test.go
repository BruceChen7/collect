package rss

import (
	"strings"
	"testing"
)

func TestSanitizeHTMLRemovesUnsafeAndRewritesURLs(t *testing.T) {
	raw := `<div onclick="steal()">` +
		`<script>evil()</script>` +
		`<p><a href="/post">link</a> <a href="javascript:alert(1)">bad</a></p>` +
		`<img src="" data-src="/lazy.png" onerror="steal()">` +
		`<video src="https://ex.com/v.mp4" autoplay onerror="steal()"></video>` +
		`</div>`
	got := SanitizeHTML(raw, "https://example.com/blog/index.html")
	for _, bad := range []string{"script", "evil()", "onclick", "onerror", "javascript:", "autoplay", `src=""`} {
		if strings.Contains(got, bad) {
			t.Errorf("sanitized HTML kept %q: %s", bad, got)
		}
	}
	for _, want := range []string{
		`href="https://example.com/post"`,
		`rel="noopener noreferrer nofollow"`,
		`src="https://example.com/lazy.png"`,
		`referrerpolicy="no-referrer"`,
		`controls`,
		`src="https://ex.com/v.mp4"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("sanitized HTML missing %q: %s", want, got)
		}
	}
}

func TestSanitizeHTMLKeepsSafeMathAndDropsRelativeWithoutBase(t *testing.T) {
	math := SanitizeHTML(`<math display="block"><mrow><mi>x</mi><mo>=</mo><mn>1</mn></mrow></math>`, "")
	if !strings.Contains(math, `<math display="block">`) || !strings.Contains(math, "<mi>x</mi>") {
		t.Fatalf("math markup lost: %s", math)
	}
	rel := SanitizeHTML(`<p><a href="/post">link</a></p>`, "")
	if strings.Contains(rel, "href=") {
		t.Fatalf("relative link kept without base: %s", rel)
	}
	if got := SanitizeHTML(`<img src="data:image/png;base64,AAAA">`, "https://example.com"); !strings.Contains(got, "data:image/png") {
		t.Fatalf("safe inline image dropped: %s", got)
	}
	if got := SanitizeHTML(`<img src="data:image/svg+xml;base64,AAAA">`, "https://example.com"); strings.Contains(got, "data:image/svg") {
		t.Fatalf("inline SVG data image kept: %s", got)
	}
}

func TestHTMLToTextAndTextToHTML(t *testing.T) {
	if got := HTMLToText(`<h1>Title</h1><p>Tom &amp; Jerry</p><script>evil()</script>`); got != "Title\n\nTom & Jerry" {
		t.Fatalf("HTMLToText = %q", got)
	}
	want := "<p>a &amp; b</p><p>&lt;c&gt;</p>"
	if got := TextToHTML("a & b\n\n<c>"); got != want {
		t.Fatalf("TextToHTML = %q, want %q", got, want)
	}
}
