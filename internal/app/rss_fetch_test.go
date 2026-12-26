package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"collect/internal/sources/rss"
)

func TestFetchRSSFeedsFetchesConcurrently(t *testing.T) {
	var active, peak atomic.Int32
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	go func() {
		select {
		case <-started:
			<-started
		case <-time.After(500 * time.Millisecond):
		}
		close(release)
	}()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
		case <-time.After(300 * time.Millisecond):
		}
		active.Add(-1)
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Probe</title><item><title>Item</title><link>https://example.com/a</link><guid>g1</guid><description>Hello</description></item></channel></rss>`)
	}))
	defer srv.Close()
	snapshot := make([]feedSettings, 4)
	for i := range snapshot {
		snapshot[i] = feedSettings{URL: fmt.Sprintf("%s/feed/%d", srv.URL, i), Title: "Probe"}
	}
	adapter := &rss.RSS{HTTP: &http.Client{Timeout: 5 * time.Second}}
	all, outcomes, err := fetchRSSFeeds(adapter, snapshot)
	if err != nil || len(outcomes) != 4 {
		t.Fatalf("fetchRSSFeeds err=%v outcomes=%v", err, outcomes)
	}
	for url, outcome := range outcomes {
		if outcome.failed {
			t.Fatalf("feed %s failed", url)
		}
	}
	if len(all) != 4 {
		t.Fatalf("items=%d, want 4", len(all))
	}
	if peak.Load() < 2 {
		t.Fatalf("peak concurrent fetches = %d, want >= 2", peak.Load())
	}
}

func TestFetchRSSFeedsAggregatesInFeedOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a", "/c":
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Header().Set("ETag", `"`+r.URL.Path+`"`)
			name := r.URL.Path[1:]
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>%s</title><item><title>%s</title><link>https://example.com/%s</link><guid>%s</guid><description>Hello</description></item></channel></rss>`, name, name, name, name)
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	snapshot := []feedSettings{
		{URL: srv.URL + "/a", Title: "A"},
		{URL: srv.URL + "/b", Title: "B"},
		{URL: srv.URL + "/c", Title: "C"},
	}
	adapter := &rss.RSS{HTTP: &http.Client{Timeout: 5 * time.Second}}
	all, outcomes, firstErr := fetchRSSFeeds(adapter, snapshot)
	if len(outcomes) != 3 || !outcomes[snapshot[1].URL].failed || firstErr == nil {
		t.Fatalf("outcomes=%v firstErr=%v, want b failed/non-nil", outcomes, firstErr)
	}
	if len(all) != 2 || all[0].ExternalID != "a" || all[1].ExternalID != "c" {
		t.Fatalf("items = %+v, want a then c", all)
	}
	if outcomes[snapshot[0].URL].failed || outcomes[snapshot[2].URL].failed {
		t.Fatalf("healthy feeds marked failed: %v", outcomes)
	}
	if outcomes[snapshot[0].URL].validator.etag != `"/a"` || outcomes[snapshot[2].URL].validator.etag != `"/c"` {
		t.Fatalf("outcomes = %+v, want validators for a and c", outcomes)
	}
	if outcomes[snapshot[1].URL].validator != (feedValidators{}) {
		t.Fatalf("failed feed recorded validator: %+v", outcomes[snapshot[1].URL])
	}
}

func TestRSSFeedHTTPClientReusesBoundedConnections(t *testing.T) {
	tr, ok := rssFeedHTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("feed transport = %T, want *http.Transport", rssFeedHTTPClient.Transport)
	}
	if tr.DisableKeepAlives || tr.MaxIdleConns <= 0 || tr.MaxIdleConnsPerHost <= 0 || tr.MaxConnsPerHost <= 0 || tr.IdleConnTimeout <= 0 {
		t.Fatalf("feed transport is not a bounded keep-alive pool: %+v", tr)
	}

	var mu sync.Mutex
	var peers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		peers = append(peers, r.RemoteAddr)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Pool</title><item><title>One</title><link>https://example.com/one</link><guid>one</guid><description>hello</description></item></channel></rss>`)
	}))
	defer srv.Close()

	client := newRSSFeedHTTPClient()
	adapter := &rss.RSS{HTTP: client}
	for i := 0; i < 2; i++ {
		feed := &rss.Feed{URL: srv.URL + "/feed", Title: "Pool"}
		if items, err := adapter.Fetch(context.Background(), feed); err != nil || len(items) != 1 {
			t.Fatalf("fetch %d: items=%d err=%v", i, len(items), err)
		}
	}
	mu.Lock()
	got := append([]string(nil), peers...)
	mu.Unlock()
	if len(got) != 2 || got[0] != got[1] {
		t.Fatalf("feed requests used peers %v, want one reused connection", got)
	}
}
