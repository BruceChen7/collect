package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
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
	all, validators, failed, err := fetchRSSFeeds(adapter, snapshot)
	if err != nil || len(failed) != 0 {
		t.Fatalf("fetchRSSFeeds err=%v failed=%v", err, failed)
	}
	if len(all) != 4 || len(validators) != 4 {
		t.Fatalf("items=%d validators=%d, want 4/4", len(all), len(validators))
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
	all, validators, failed, firstErr := fetchRSSFeeds(adapter, snapshot)
	if len(failed) != 1 || !failed[snapshot[1].URL] || firstErr == nil {
		t.Fatalf("failed=%v firstErr=%v, want b/non-nil", failed, firstErr)
	}
	if len(all) != 2 || all[0].ExternalID != "a" || all[1].ExternalID != "c" {
		t.Fatalf("items = %+v, want a then c", all)
	}
	if len(validators) != 2 || validators[snapshot[0].URL].etag != `"/a"` || validators[snapshot[2].URL].etag != `"/c"` {
		t.Fatalf("validators = %+v", validators)
	}
	if _, ok := validators[snapshot[1].URL]; ok {
		t.Fatal("failed feed should not record a validator")
	}
}
