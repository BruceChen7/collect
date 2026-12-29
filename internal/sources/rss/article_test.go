package rss

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/html"

	"collect/internal/model"
)

func TestNeedsFullTextAndApply(t *testing.T) {
	summary := "Article URL: https://example.com/a Comments URL: https://example.com/b Points: 10"
	it := model.Item{
		Source: model.SourceRSS, Kind: model.KindArticle, URL: "https://example.com/a", Body: summary,
	}
	if !NeedsFullText(it) {
		t.Fatal("short RSS article should need full text")
	}
	cases := []struct {
		name string
		edit func(*model.Item)
	}{
		{"checked HTML", func(x *model.Item) { x.HTMLChecked = true }},
		{"extracted HTML", func(x *model.Item) { x.ExtractedHTML = "<p>full</p>" }},
		{"non-http url", func(x *model.Item) { x.Body = ""; x.URL = "file:///tmp/a.html" }},
		{"other source", func(x *model.Item) { x.Source = model.SourceRaindrop }},
		{"not article", func(x *model.Item) { x.Kind = model.KindLink }},
		{"youtube watch", func(x *model.Item) {
			x.Body = ""
			x.URL = "https://www.youtube.com/watch?v=vid-1"
		}},
		{"youtube short link", func(x *model.Item) {
			x.Body = ""
			x.URL = "https://youtu.be/vid-1"
		}},
		{"youtube article url in body", func(x *model.Item) {
			x.URL = "https://news.ycombinator.com/item?id=1"
			x.Body = "Article URL: https://www.youtube.com/watch?v=vid-1 Comments URL: https://news.ycombinator.com/item?id=1"
		}},
		{"youtube music", func(x *model.Item) {
			x.Body = ""
			x.URL = "https://music.youtube.com/watch?v=vid-1"
		}},
	}
	for _, c := range cases {
		x := it
		c.edit(&x)
		if NeedsFullText(x) {
			t.Errorf("%s: NeedsFullText = true, want false", c.name)
		}
	}
	longSummary := it
	longSummary.Body = strings.Repeat("summary text ", 100)
	if !NeedsFullText(longSummary) {
		t.Fatal("long feed summary should still need linked full text")
	}
	legacyFullText := it
	legacyFullText.FullText = true
	legacyFullText.FullTextChecked = true
	if !NeedsFullText(legacyFullText) {
		t.Fatal("legacy extracted text without HTML should backfill rich HTML")
	}

	got, changed := ApplyExtracted(it, ExtractedArticle{})
	if !changed || got.Body != summary || got.FullText || !got.FullTextChecked || !got.HTMLChecked || got.ExtractedHTML != "" {
		t.Fatalf("empty extraction = %+v changed=%v", got, changed)
	}
	if NeedsFullText(got) {
		t.Fatal("empty extraction still needs full text")
	}
	got, changed = ApplyExtracted(it, ExtractedArticle{Text: "tiny", HTML: "<p>tiny</p>"})
	if !changed || got.Body != summary || got.FullText || !got.FullTextChecked || !got.HTMLChecked || got.ExtractedHTML != "" {
		t.Fatalf("shorter extraction = %+v changed=%v", got, changed)
	}
	if NeedsFullText(got) {
		t.Fatal("checked extraction still needs full text")
	}
	extracted := "First extracted paragraph with substantial linked article text.\n\nSecond extracted paragraph with more detail."
	articleHTML := "<p>First extracted paragraph with substantial linked article text.</p><p>Second extracted paragraph with more detail.</p>"
	got, changed = ApplyExtracted(it, ExtractedArticle{Text: "  " + extracted + "\n", HTML: articleHTML})
	if !changed || got.Body != extracted || got.ExtractedHTML != articleHTML || !got.FullText || !got.FullTextChecked || !got.HTMLChecked {
		t.Fatalf("apply extracted article = %+v changed=%v", got, changed)
	}
	if NeedsFullText(got) {
		t.Fatal("applied full-text item still needs extraction")
	}
}

func TestFullTextURL(t *testing.T) {
	cases := []struct {
		name string
		item model.Item
		want string
	}{
		{
			"hn article field",
			model.Item{
				URL:  "https://news.ycombinator.com/item?id=50918356",
				Body: "Article URL: https://blog.ui.com/article/introducing-unifi-remote Comments URL: https://news.ycombinator.com/item?id=50918356 Points: 73",
			},
			"https://blog.ui.com/article/introducing-unifi-remote",
		},
		{
			"item url fallback",
			model.Item{URL: "https://example.com/post", Body: "short summary"},
			"https://example.com/post",
		},
		{
			"missing url",
			model.Item{URL: "file:///tmp/a", Body: "short summary"},
			"",
		},
	}
	for _, c := range cases {
		if got := FullTextURL(c.item); got != c.want {
			t.Errorf("%s: FullTextURL = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLineTextBlocks(t *testing.T) {
	got := lineTextBlocks("First line.\r\n\r\n  Second   line. \nThird line.")
	want := "First line.\n\nSecond line.\n\nThird line."
	if got != want {
		t.Fatalf("lineTextBlocks = %q, want %q", got, want)
	}
}

func TestArticleExtractorExtractsParagraphs(t *testing.T) {
	para := "This is a substantial article paragraph with enough words for readability to keep it in the main body. "
	var page strings.Builder
	page.WriteString("<html><head><title>Story</title></head><body><article><h1>Story Heading</h1>")
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&page, "<p>%s%d</p>", para, i)
	}
	page.WriteString(`<img src="/hero.png" alt="Hero"><img data-src="/lazy.png" alt="Lazy"><script>evil()</script>`)
	page.WriteString("<ul><li>First item</li><li>Second item</li></ul></article></body></html>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page.String())
	}))
	defer srv.Close()

	extractor := &ArticleExtractor{HTTP: srv.Client(), AllowPrivateHosts: true}
	article, err := extractor.ExtractArticle(context.Background(), srv.URL+"/post")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Story Heading", "substantial article paragraph", "First item", "Second item"} {
		if !strings.Contains(article.Text, want) {
			t.Errorf("extracted text missing %q: %q", want, article.Text)
		}
	}
	if !strings.Contains(article.Text, "\n\n") {
		t.Fatalf("extracted text lacks paragraph breaks: %q", article.Text)
	}
	if strings.Contains(article.Text, "<p>") || strings.Contains(article.Text, "<li>") {
		t.Fatalf("extracted text kept HTML markup: %q", article.Text)
	}
	for _, want := range []string{srv.URL + "/hero.png", srv.URL + "/lazy.png", `alt="Story Heading"`} {
		if want == `alt="Story Heading"` {
			continue
		}
		if !strings.Contains(article.HTML, want) {
			t.Errorf("extracted HTML missing %q: %q", want, article.HTML)
		}
	}
	if strings.Contains(article.HTML, "<script") || strings.Contains(article.HTML, "evil()") {
		t.Fatalf("extracted HTML kept script: %q", article.HTML)
	}
	if !strings.Contains(article.HTML, `referrerpolicy="no-referrer"`) {
		t.Fatalf("extracted HTML missing image referrer policy: %q", article.HTML)
	}
}

func TestPruneHiddenElements(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(
		`<div><p>keep root</p>` +
			`<div style="display: none"><p>drop display</p></div>` +
			`<div style="visibility: hidden"><p>drop visibility hidden</p></div>` +
			`<div style="visibility: collapse"><p>drop visibility collapse</p></div>` +
			`<div hidden><p>drop hidden attr</p></div>` +
			`<div style="width: 0px; height: 0; overflow: hidden !important"><p>drop zero box</p></div>` +
			`<div style="width: 0em; height: 0%; overflow: clip"><p>drop unit zero</p></div>` +
			`<div style="width: 0; height: 0; overflow-x: hidden; overflow-y: clip"><p>drop zero axes</p></div>` +
			`<div style="DISPLAY: NONE; background: url(&quot;a;b&quot;)"><p>drop uppercase display</p></div>` +
			`<span style="width: 0; height: 0; overflow: hidden">keep inline span</span>` +
			`<span style="display: block; width: 0; height: 0; overflow: hidden"><p>drop block span</p></span>` +
			`<div style="width: 0; height: 12px; overflow: hidden"><p>keep tall box</p></div>` +
			`<div style="width: 12px; height: 0; overflow: hidden"><p>keep wide box</p></div>` +
			`<div style="overflow: hidden"><p>keep sized box</p></div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	pruneHiddenElements(doc)
	want := "keep root\n\nkeep inline span\n\nkeep tall box\n\nkeep wide box\n\nkeep sized box"
	if got := nodeTextBlocks(doc); got != want {
		t.Fatalf("pruned text = %q, want %q", got, want)
	}
}

func TestArticleExtractorDropsHiddenElements(t *testing.T) {
	para := "This is a substantial article paragraph with enough words for readability to keep it in the main body. "
	var page strings.Builder
	page.WriteString(`<html><head><title>Story</title></head><body><div class="article"><h1>Story Heading</h1>`)
	page.WriteString(`<div class="wx_img" style="width: 0; height: 0; overflow: hidden; font-size: 0; line-height: 0px;"> < img id="wx_img" src="https://example.com/logo.png" width="400" height="400"> </div>`)
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&page, "<p>%s%d</p>", para, i)
	}
	page.WriteString(`<img src="/hero.png" alt="Hero"></div></body></html>`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page.String())
	}))
	defer srv.Close()

	extractor := &ArticleExtractor{HTTP: srv.Client(), AllowPrivateHosts: true}
	article, err := extractor.ExtractArticle(context.Background(), srv.URL+"/post")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"wx_img", "< img", "logo.png"} {
		if strings.Contains(article.Text, bad) {
			t.Errorf("extraction text kept hidden %q: %q", bad, article.Text)
		}
	}
	for _, bad := range []string{"wx_img", "logo.png"} {
		if strings.Contains(article.HTML, bad) {
			t.Errorf("extraction HTML kept hidden %q: %q", bad, article.HTML)
		}
	}
	for _, want := range []string{"Story Heading", "substantial article paragraph"} {
		if !strings.Contains(article.Text, want) {
			t.Errorf("extraction text missing visible %q: %q", want, article.Text)
		}
		if !strings.Contains(article.HTML, want) {
			t.Errorf("extraction HTML missing visible %q: %q", want, article.HTML)
		}
	}
	if !strings.Contains(article.HTML, `src="`+srv.URL+`/hero.png"`) {
		t.Errorf("extraction HTML missing visible image: %q", article.HTML)
	}
}

func TestArticleExtractorBlocksPrivateHosts(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, longArticleHTML())
	}))
	defer srv.Close()

	_, err := (&ArticleExtractor{HTTP: srv.Client()}).Extract(context.Background(), srv.URL+"/post")
	if err == nil {
		t.Fatal("private host extracted without AllowPrivateHosts")
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked host reached server %d times", hits.Load())
	}
	localURL := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/post"
	_, err = (&ArticleExtractor{HTTP: srv.Client()}).Extract(context.Background(), localURL)
	if err == nil || !strings.Contains(err.Error(), "blocked non-public address") {
		t.Fatalf("hostname extraction error = %v, want blocked non-public address", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked hostname reached server %d times", hits.Load())
	}
	text, err := (&ArticleExtractor{HTTP: srv.Client(), AllowPrivateHosts: true}).Extract(context.Background(), srv.URL+"/post")
	if err != nil || !strings.Contains(text, "long article paragraph") || hits.Load() != 1 {
		t.Fatalf("allowed private host text=%q err=%v hits=%d", text, err, hits.Load())
	}
}

func TestArticleExtractorRejectsFailures(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, strings.Repeat("plain text body. ", 60))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	extractor := &ArticleExtractor{HTTP: srv.Client(), AllowPrivateHosts: true}
	for _, rawURL := range []string{srv.URL + "/status", srv.URL + "/plain", "ftp://example.com/a"} {
		if text, err := extractor.Extract(context.Background(), rawURL); err == nil {
			t.Errorf("Extract(%s) = %q, want error", rawURL, text)
		}
	}
}

func longArticleHTML() string {
	para := "This is a long article paragraph with enough substantial body text for readability extraction to keep. "
	var sb strings.Builder
	for i := 0; i < 8; i++ {
		sb.WriteString("<p>" + para + "</p>")
	}
	return "<html><head><title>Story</title></head><body><article><h1>Story</h1>" + sb.String() + "</article></body></html>"
}

func TestArticleHTTPClientUsesBoundedKeepAlive(t *testing.T) {
	client := clientForArticle(&http.Client{Timeout: 20 * time.Second}, false)
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("article transport = %T, want *http.Transport", client.Transport)
	}
	if tr.DisableKeepAlives || tr.MaxIdleConns <= 0 || tr.MaxIdleConnsPerHost <= 0 || tr.MaxConnsPerHost <= 0 || tr.IdleConnTimeout <= 0 {
		t.Fatalf("article transport is not a bounded keep-alive pool: %+v", tr)
	}
}
