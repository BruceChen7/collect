package rss

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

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
	if items[1].Body != "Full body here" || !items[1].FullText {
		t.Fatalf("encoded body = %q full_text=%v", items[1].Body, items[1].FullText)
	}
	if items[0].FullText {
		t.Fatal("description-only item marked full text")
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
	if atom[0].FullText {
		t.Fatal("summary-only atom entry marked full text")
	}
}

type countingReadCloser struct {
	io.Reader
	read *atomic.Int64
}

func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func (c *countingReadCloser) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRSSFetchIncrementalStopsAfterKnownItems(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>Big</title>`)
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&feed, `<item><title>Item %d</title><link>https://example.com/%d</link><guid>id-%d</guid><description>%s</description></item>`, i, i, i, strings.Repeat("x", 100<<10))
	}
	feed.WriteString(`</channel></rss>`)
	total := int64(feed.Len())
	var read atomic.Int64
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       &countingReadCloser{Reader: strings.NewReader(feed.String()), read: &read},
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	known := func(id string) bool { return strings.HasPrefix(id, "id-") }
	items, err := (&RSS{HTTP: client}).FetchIncremental(context.Background(), &Feed{URL: "https://example.com/feed"}, known)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != rssKnownStopRun {
		t.Fatalf("items = %d, want %d after known-item early stop", len(items), rssKnownStopRun)
	}
	if got := read.Load(); got >= total/2 {
		t.Fatalf("read %d of %d bytes, early stop did not cut download", got, total)
	}
}

func TestRSSFetchIncrementalStopsBeforeKnownContent(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>Heavy</title>`)
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&feed, `<item><title>Item %d</title><link>https://example.com/%d</link><description>small</description><content:encoded><![CDATA[<p>%s</p>]]></content:encoded></item>`, i, i, strings.Repeat("x", 100<<10))
	}
	feed.WriteString(`</channel></rss>`)
	total := int64(feed.Len())
	var read atomic.Int64
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       &countingReadCloser{Reader: strings.NewReader(feed.String()), read: &read},
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	known := func(id string) bool { return true }
	items, err := (&RSS{HTTP: client}).FetchIncremental(context.Background(), &Feed{URL: "https://example.com/feed"}, known)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d, want 0 when head item is already known", len(items))
	}
	if got := read.Load(); got >= total/10 {
		t.Fatalf("read %d of %d bytes, known item content was still downloaded", got, total)
	}
}

func TestAtomFetchIncrementalStopsBeforeKnownContent(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Heavy</title>`)
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&feed, `<entry><title>Item %d</title><link href="https://example.com/%d"/><id>urn:%d</id><content type="html"><![CDATA[<p>%s</p>]]></content></entry>`, i, i, i, strings.Repeat("x", 100<<10))
	}
	feed.WriteString(`</feed>`)
	total := int64(feed.Len())
	var read atomic.Int64
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       &countingReadCloser{Reader: strings.NewReader(feed.String()), read: &read},
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	known := func(id string) bool { return true }
	items, err := (&RSS{HTTP: client}).FetchIncremental(context.Background(), &Feed{URL: "https://example.com/feed"}, known)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d, want 0 when head entry is already known", len(items))
	}
	if got := read.Load(); got >= total/10 {
		t.Fatalf("read %d of %d bytes, known entry content was still downloaded", got, total)
	}
}

func TestRSSFetchIncrementalKeepsNewHeadItems(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>Mixed</title>`)
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&feed, `<item><title>Item %d</title><link>https://example.com/%d</link><guid>id-%d</guid><description>body</description></item>`, i, i, i)
	}
	feed.WriteString(`</channel></rss>`)
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(feed.String())),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}
	known := func(id string) bool { return id != "id-0" }
	items, err := (&RSS{HTTP: client}).FetchIncremental(context.Background(), &Feed{URL: "https://example.com/feed"}, known)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != rssKnownStopRun+1 || items[0].ExternalID != "id-0" {
		t.Fatalf("items = %+v, want new head item plus %d known items", items, rssKnownStopRun)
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

func TestParseFeedCapsItemsPerFeed(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>Many</title>`)
	for i := 0; i < rssMaxItemsPerFeed+20; i++ {
		fmt.Fprintf(&feed, `<item><title>Item %d</title><link>https://example.com/%d</link><description>body</description></item>`, i, i)
	}
	feed.WriteString(`</channel></rss>`)
	items, err := ParseFeed([]byte(feed.String()), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != rssMaxItemsPerFeed {
		t.Fatalf("items = %d, want capped at %d", len(items), rssMaxItemsPerFeed)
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

func TestParseFeedResolvesLinksAndJSONSummary(t *testing.T) {
	rss := `<rss version="2.0"><channel><title>F</title>` +
		`<item><title>Rel</title><link>/posts/one</link><guid>g1</guid><description>summary</description></item>` +
		`<item><title>Long</title><link>https://example.com/posts/two</link><guid>g2</guid><description>` + strings.Repeat("long summary ", 80) + `</description></item>` +
		`</channel></rss>`
	items, err := ParseFeed([]byte(rss), "", "https://example.com/blog/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].URL != "https://example.com/posts/one" || items[0].FullText || !NeedsFullText(items[0]) {
		t.Fatalf("relative rss item wrong: %+v", items)
	}
	if items[0].FeedURL != "https://example.com/blog/feed.xml" {
		t.Fatalf("rss feed url = %q", items[0].FeedURL)
	}
	if items[1].FullText || !NeedsFullText(items[1]) {
		t.Fatalf("long description summary should need full text: %+v", items[1])
	}

	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><title>A</title><entry><title>Rel</title><id>urn:2</id><link rel="alternate" href="posts/atom"/><summary>short</summary></entry></feed>`
	atomItems, err := ParseFeed([]byte(atom), "", "https://example.com/blog/feed.xml")
	if err != nil || len(atomItems) != 1 || atomItems[0].URL != "https://example.com/blog/posts/atom" || atomItems[0].FullText || atomItems[0].FeedURL != "https://example.com/blog/feed.xml" {
		t.Fatalf("relative atom item = %+v err=%v", atomItems, err)
	}

	jsonFeed := `{"title":"J","items":[{"id":"1","url":"/j/1","title":"Summary Item","summary":"<p>Short JSON <b>summary</b></p>"},{"id":"2","url":"/j/2","title":"Full Item","content_html":"<p>Full JSON body</p>"}]}`
	jsonItems, err := ParseFeed([]byte(jsonFeed), "", "https://example.com/blog/feed.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(jsonItems) != 2 || jsonItems[0].URL != "https://example.com/j/1" || jsonItems[0].Body != "Short JSON summary" || jsonItems[0].FullText || !NeedsFullText(jsonItems[0]) || jsonItems[0].FeedURL != "https://example.com/blog/feed.json" {
		t.Fatalf("json summary item wrong: %+v", jsonItems)
	}
	if jsonItems[1].URL != "https://example.com/j/2" || jsonItems[1].Body != "Full JSON body" || !jsonItems[1].FullText || NeedsFullText(jsonItems[1]) {
		t.Fatalf("json content item wrong: %+v", jsonItems)
	}
}

func TestParseFeedEmptyContentMarkupFallsBackToSummary(t *testing.T) {
	rssDoc := `<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>F</title>` +
		`<item><title>R</title><link>https://example.com/r</link><guid>r1</guid>` +
		`<description>rss fallback summary</description><content:encoded><![CDATA[<p><img src="x.png"/></p>]]></content:encoded></item></channel></rss>`
	items, err := ParseFeed([]byte(rssDoc), "", "")
	if err != nil || len(items) != 1 {
		t.Fatalf("rss parse items=%+v err=%v", items, err)
	}
	if items[0].Body != "rss fallback summary" || items[0].FullText || !NeedsFullText(items[0]) {
		t.Fatalf("rss image-only content item = %+v", items[0])
	}

	atomDoc := `<feed xmlns="http://www.w3.org/2005/Atom"><title>A</title><entry><title>Atom</title><id>urn:3</id>` +
		`<link rel="alternate" href="https://example.com/atom"/><summary>atom fallback summary</summary>` +
		`<content type="html">&lt;p&gt;&lt;img src="x.png"/&gt;&lt;/p&gt;</content></entry></feed>`
	atom, err := ParseFeed([]byte(atomDoc), "", "")
	if err != nil || len(atom) != 1 {
		t.Fatalf("atom parse items=%+v err=%v", atom, err)
	}
	if atom[0].Body != "atom fallback summary" || atom[0].FullText || !NeedsFullText(atom[0]) {
		t.Fatalf("atom image-only content entry = %+v", atom[0])
	}

	jsonDoc := `{"title":"J","items":[{"id":"1","url":"https://example.com/j","title":"J1",` +
		`"summary":"json fallback summary","content_html":"<p><img src=\"x.png\"/></p>"}]}`
	js, err := ParseFeed([]byte(jsonDoc), "", "")
	if err != nil || len(js) != 1 {
		t.Fatalf("json parse items=%+v err=%v", js, err)
	}
	if js[0].Body != "json fallback summary" || js[0].FullText || !NeedsFullText(js[0]) {
		t.Fatalf("json image-only content item = %+v", js[0])
	}
}

func TestParseFeedStoresSanitizedContentHTML(t *testing.T) {
	rssDoc := `<rss version="2.0"><channel><title>F</title><item>` +
		`<title>Item</title><link>/post</link><guid>g1</guid>` +
		`<description><![CDATA[<p onclick="x">Summary <a href="/more">more</a></p><img data-src="/pic.png" onerror="x"><script>evil()</script>]]></description>` +
		`</item></channel></rss>`
	items, err := ParseFeed([]byte(rssDoc), "", "https://example.com/feed.xml")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	it := items[0]
	if it.URL != "https://example.com/post" || it.Body != "Summary more" || it.FullText {
		t.Fatalf("item text fields = %+v", it)
	}
	for _, want := range []string{
		`href="https://example.com/more"`,
		`src="https://example.com/pic.png"`,
		`referrerpolicy="no-referrer"`,
	} {
		if !strings.Contains(it.ContentHTML, want) {
			t.Errorf("ContentHTML missing %q: %s", want, it.ContentHTML)
		}
	}
	for _, bad := range []string{"script", "evil()", "onclick", "onerror"} {
		if strings.Contains(it.ContentHTML, bad) {
			t.Errorf("ContentHTML kept %q: %s", bad, it.ContentHTML)
		}
	}

	jsonFeed := `{"title":"J","items":[{"id":"1","url":"https://example.com/j","title":"J","content_text":"Plain <text> body"}]}`
	jsonItems, err := ParseFeed([]byte(jsonFeed), "", "")
	if err != nil || len(jsonItems) != 1 {
		t.Fatalf("json items=%+v err=%v", jsonItems, err)
	}
	if jsonItems[0].Body != "Plain <text> body" || !jsonItems[0].FullText || jsonItems[0].ContentHTML != "<p>Plain &lt;text&gt; body</p>" {
		t.Fatalf("json content text item = %+v", jsonItems[0])
	}
}

func TestParseFeedRSSChannelTitleAfterItems(t *testing.T) {
	doc := `<rss version="2.0"><channel><item><title>Late</title><link>/late</link><guid>late-1</guid><description>body</description></item><title>Late Feed</title></channel></rss>`
	items, err := ParseFeed([]byte(doc), "", "https://example.com/feed.xml")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if items[0].Container != "Late Feed" || items[0].URL != "https://example.com/late" {
		t.Fatalf("item = %+v, want container from trailing channel title", items[0])
	}
}
