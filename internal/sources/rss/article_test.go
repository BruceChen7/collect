package rss

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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
		{"marked full text", func(x *model.Item) { x.FullText = true }},
		{"checked extraction", func(x *model.Item) { x.FullTextChecked = true }},
		{"non-http url", func(x *model.Item) { x.Body = ""; x.URL = "file:///tmp/a.html" }},
		{"other source", func(x *model.Item) { x.Source = model.SourceRaindrop }},
		{"not article", func(x *model.Item) { x.Kind = model.KindLink }},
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

	if got, changed := ApplyFullText(it, "  "); changed || got.FullTextChecked {
		t.Fatalf("empty extraction changed item: %+v changed=%v", got, changed)
	}
	got, changed := ApplyFullText(it, "tiny")
	if !changed || got.Body != summary || got.FullText || !got.FullTextChecked {
		t.Fatalf("shorter extraction = %+v changed=%v", got, changed)
	}
	if NeedsFullText(got) {
		t.Fatal("checked extraction still needs full text")
	}
	extracted := "First extracted paragraph with substantial linked article text.\n\nSecond extracted paragraph with more detail."
	got, changed = ApplyFullText(it, "  "+extracted+"\n")
	if !changed || got.Body != extracted || !got.FullText || !got.FullTextChecked {
		t.Fatalf("apply full text = %+v changed=%v", got, changed)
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
	page.WriteString("<ul><li>First item</li><li>Second item</li></ul></article></body></html>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page.String())
	}))
	defer srv.Close()

	extractor := &ArticleExtractor{HTTP: srv.Client(), AllowPrivateHosts: true}
	text, err := extractor.Extract(context.Background(), srv.URL+"/post")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Story Heading", "substantial article paragraph", "First item", "Second item"} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted text missing %q: %q", want, text)
		}
	}
	if !strings.Contains(text, "\n\n") {
		t.Fatalf("extracted text lacks paragraph breaks: %q", text)
	}
	if strings.Contains(text, "<p>") || strings.Contains(text, "<li>") {
		t.Fatalf("extracted text kept HTML markup: %q", text)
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
