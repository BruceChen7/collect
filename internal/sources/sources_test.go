package sources

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collect/internal/model"
)

func TestRaindropSyncPages(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		pages++
		w.Header().Set("Content-Type", "application/json")
		if pages < 2 {
			items := make([]string, RaindropPerPage)
			for i := range items {
				items[i] = fmt.Sprintf(`{"_id":%d,"link":"https://example.com/%d","title":"Item %d","type":"article","tags":["go"],"collection":{"$id":7,"title":"Dev"},"created":"2026-12-15T10:00:00Z"}`, i, i, i)
			}
			fmt.Fprintf(w, `{"result":true,"items":[%s]}`, strings.Join(items, ","))
			return
		}
		fmt.Fprint(w, `{"result":true,"items":[{"_id":99,"link":"https://example.com/last","title":"Last","type":"video","collection":{"$id":7,"title":"Dev"},"created":"2026-12-10T10:00:00Z"}]}`)
	}))
	defer srv.Close()

	a := &Raindrop{Base: srv.URL, Token: "test-token"}
	items, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != RaindropPerPage+1 {
		t.Fatalf("got %d items, want %d", len(items), RaindropPerPage+1)
	}
	first := items[0]
	if first.Source != model.SourceRaindrop || first.ExternalID != "0" || first.Container != "Dev" || first.Kind != model.KindArticle {
		t.Fatalf("first item mapped wrong: %+v", first)
	}
	if items[len(items)-1].Kind != model.KindVideo {
		t.Fatalf("last item kind = %s, want video", items[len(items)-1].Kind)
	}
}

func TestRaindropSyncRequiresToken(t *testing.T) {
	a := &Raindrop{}
	if _, err := a.Sync(context.Background()); err == nil {
		t.Fatal("expected error for empty token")
	}
}

const rssSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
<title>Example Feed</title>
<item><title>First Post</title><link>https://example.com/first</link><guid>post-1</guid>
<pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate><category>Go</category>
<description>&lt;p&gt;Hello &lt;b&gt;world&lt;/b&gt;&lt;/p&gt;</description></item>
<item><title>Second</title><link>https://example.com/second</link>
<content:encoded><![CDATA[<p>Full body here</p>]]></content:encoded></item>
</channel></rss>`

const atomSample = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Atom Feed</title>
<entry><title>Atom Entry</title><id>urn:1</id>
<link rel="alternate" href="https://example.com/atom"/>
<published>2026-12-14T09:00:00Z</published><author><name>Ada</name></author>
<summary>Short</summary></entry></feed>`

func TestParseFeedRSSAndAtom(t *testing.T) {
	items, err := ParseFeed([]byte(rssSample), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Container != "Example Feed" || items[0].ExternalID != "post-1" {
		t.Fatalf("rss items wrong: %+v", items)
	}
	if items[0].Body != "Hello world" {
		t.Fatalf("body = %q, want stripped Hello world", items[0].Body)
	}
	if items[1].Body != "Full body here" {
		t.Fatalf("encoded body = %q", items[1].Body)
	}
	if items[0].SavedAt.Year() != 2026 || items[0].SavedAt.Month() != time.December {
		t.Fatalf("pubDate not parsed: %v", items[0].SavedAt)
	}

	atom, err := ParseFeed([]byte(atomSample), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(atom) != 1 || atom[0].URL != "https://example.com/atom" || atom[0].Author != "Ada" {
		t.Fatalf("atom items wrong: %+v", atom)
	}
}

func TestRSSFetchConditional304(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, rssSample)
	}))
	defer srv.Close()

	a := &RSS{}
	f := &Feed{URL: srv.URL, Title: "T"}
	items, err := a.Fetch(context.Background(), f)
	if err != nil || len(items) != 2 {
		t.Fatalf("first fetch: items=%d err=%v", len(items), err)
	}
	if f.ETag != `"v1"` {
		t.Fatalf("etag not stored: %q", f.ETag)
	}
	items, err = a.Fetch(context.Background(), f)
	if err != nil || len(items) != 0 {
		t.Fatalf("304 fetch: items=%d err=%v, want 0/nil", len(items), err)
	}
}

func TestParseOPML(t *testing.T) {
	opml := `<?xml version="1.0"?><opml version="2.0"><body>
	<outline text="Group"><outline text="HN" xmlUrl="https://hnrss.org/frontpage"/>
	<outline title="Go Blog" xmlUrl="https://go.dev/blog/index.xml"/></outline>
	</body></opml>`
	feeds, err := ParseOPML([]byte(opml))
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds) != 2 || feeds[1].Title != "Go Blog" {
		t.Fatalf("opml feeds wrong: %+v", feeds)
	}
}

func TestBuildOPMLRoundTrip(t *testing.T) {
	want := []Feed{
		{URL: "https://example.com/feed?a=1&b=2", Title: `Tom & "Jerry" <Blog>`},
		{URL: "https://hnrss.org/frontpage", Title: "Hacker News"},
		{URL: "https://example.com/plain.xml"},
	}
	data := BuildOPML(want)
	if !strings.HasPrefix(string(data), xml.Header) {
		t.Fatalf("opml missing xml header: %q", data[:min(60, len(data))])
	}
	got, err := ParseOPML(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("round trip feeds = %+v, want %d", got, len(want))
	}
	for i := range want {
		wantTitle := want[i].Title
		if wantTitle == "" {
			wantTitle = want[i].URL
		}
		if got[i].URL != want[i].URL || got[i].Title != wantTitle {
			t.Fatalf("feed %d = %+v, want url %q title %q", i, got[i], want[i].URL, wantTitle)
		}
	}
}

func TestTelegramImportRichText(t *testing.T) {
	data := []byte(`{"messages":[
	 {"id":4821,"date":"2026-12-16T09:12:00","from":"数据工坊","message":["本周必读：",{"type":"link","text":"RSS 死了很多年","href":"https://example.com/rss"}]},
	 {"id":4822,"date":"2026-12-16T10:00:00","photo":"photos/IMG_2041.jpg","message":"京都的清晨"},
	 {"id":4823,"type":"service","message":""}
	]}`)
	items, err := ParseTelegramExport(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2 (service message skipped)", len(items))
	}
	if items[0].Title != "RSS 死了很多年" || items[0].URL != "https://example.com/rss" || items[0].Kind != model.KindLink {
		t.Fatalf("link item wrong: %+v", items[0])
	}
	if !strings.Contains(items[0].Body, "本周必读") {
		t.Fatalf("body lost prefix text: %q", items[0].Body)
	}
	if items[1].Kind != model.KindImage || items[1].Media[0].URL != "photos/IMG_2041.jpg" {
		t.Fatalf("photo item wrong: %+v", items[1])
	}
}

func TestRSSFetchExtractsFullText(t *testing.T) {
	var article2Hits atomic.Int32
	para := "This is a long article paragraph with enough substantial body text for readability extraction to keep. "
	var sb strings.Builder
	for i := 0; i < 8; i++ {
		sb.WriteString("<p>" + para + "</p>")
	}
	articleHTML := "<html><head><title>Story One</title></head><body><article><h1>Story One</h1>" + sb.String() + "</article></body></html>"
	longBody := strings.Repeat("long encoded body text. ", 40)
	mux := http.NewServeMux()
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>F</title>`+
			`<item><title>Short One</title><link>http://`+r.Host+`/article-1</link><guid>one</guid><description>short summary</description></item>`+
			`<item><title>Long Two</title><link>http://`+r.Host+`/article-2</link><guid>two</guid><description>ignored</description><content:encoded><![CDATA[`+longBody+`]]></content:encoded></item>`+
			`</channel></rss>`)
	})
	mux.HandleFunc("/article-1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, articleHTML)
	})
	mux.HandleFunc("/article-2", func(w http.ResponseWriter, r *http.Request) {
		article2Hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, articleHTML)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	adapter := &RSS{ExtractFullText: true, AllowPrivateHosts: true}
	items, err := adapter.Fetch(context.Background(), &Feed{URL: srv.URL + "/feed.xml", Title: "F"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	if !strings.Contains(items[0].Body, "long article paragraph") {
		t.Fatalf("item0 body not extracted: %q", items[0].Body)
	}
	if !strings.HasPrefix(items[1].Body, "long encoded body text.") || len(items[1].Body) < 600 {
		t.Fatalf("item1 body changed: %q", items[1].Body)
	}
	if article2Hits.Load() != 0 {
		t.Fatal("article-2 fetched despite long body")
	}
}

func TestBlockedIPTable(t *testing.T) {
	cases := []struct {
		ip      string
		blocked bool
	}{
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"192.168.1.1", true},
		{"169.254.1.1", true},
		{"0.0.0.0", true},
		{"224.0.0.1", true},
		{"::1", true},
		{"fe80::1", true},
		{"ff02::1", true},
		{"2606:4700:4700::1111", false},
	}
	for _, c := range cases {
		ip := netip.MustParseAddr(c.ip)
		if got := isBlockedIP(ip); got != c.blocked {
			t.Errorf("isBlockedIP(%s) = %v, want %v", c.ip, got, c.blocked)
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

func fullTextServer(t *testing.T, n int, summary string, article http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>F</title>`)
		for i := 0; i < n; i++ {
			fmt.Fprintf(&sb, `<item><title>Item %d</title><link>http://%s/article-%d</link><guid>g%d</guid><description>%s</description></item>`, i, r.Host, i, i, summary)
		}
		sb.WriteString(`</channel></rss>`)
		fmt.Fprint(w, sb.String())
	})
	mux.HandleFunc("/article-", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		article(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		article(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &hits
}

func fetchFullText(t *testing.T, srv *httptest.Server, extract bool) []model.Item {
	t.Helper()
	adapter := &RSS{ExtractFullText: extract, AllowPrivateHosts: true}
	items, err := adapter.Fetch(context.Background(), &Feed{URL: srv.URL + "/feed.xml", Title: "F"})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestRSSFullTextCap10(t *testing.T) {
	srv, hits := fullTextServer(t, 12, "short summary", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, longArticleHTML())
	})
	items := fetchFullText(t, srv, true)
	if len(items) != 12 {
		t.Fatalf("items = %d, want 12", len(items))
	}
	if got := hits.Load(); got != 10 {
		t.Fatalf("article hits = %d, want cap 10", got)
	}
	if !strings.Contains(items[0].Body, "long article paragraph") {
		t.Fatalf("first item not extracted: %q", items[0].Body)
	}
	if items[11].Body != "short summary" {
		t.Fatalf("item beyond cap changed: %q", items[11].Body)
	}
}

func TestRSSFullTextFailureFallback(t *testing.T) {
	srv, hits := fullTextServer(t, 1, "short summary", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	items := fetchFullText(t, srv, true)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	if items[0].Body != "short summary" {
		t.Fatalf("body changed on failure: %q", items[0].Body)
	}
}

func TestRSSFullTextShorterExtractionNoReplace(t *testing.T) {
	summary := "this is the original summary text that is reasonably long"
	srv, _ := fullTextServer(t, 1, summary, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>T</title></head><body><article><p>tiny</p></article></body></html>")
	})
	items := fetchFullText(t, srv, true)
	if items[0].Body != summary {
		t.Fatalf("shorter extraction replaced body: %q", items[0].Body)
	}
}

func TestRSSFullTextDisabledNoHits(t *testing.T) {
	srv, hits := fullTextServer(t, 2, "short summary", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, longArticleHTML())
	})
	items := fetchFullText(t, srv, false)
	if hits.Load() != 0 {
		t.Fatalf("hits = %d, want 0 when ExtractFullText=false", hits.Load())
	}
	if items[0].Body != "short summary" {
		t.Fatalf("body changed while disabled: %q", items[0].Body)
	}
}

func TestRSSFullTextNonHTMLNoReplace(t *testing.T) {
	srv, hits := fullTextServer(t, 1, "short summary", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, strings.Repeat("plain text paragraph that is quite long. ", 20))
	})
	items := fetchFullText(t, srv, true)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	if items[0].Body != "short summary" {
		t.Fatalf("non-HTML response replaced body: %q", items[0].Body)
	}
}
