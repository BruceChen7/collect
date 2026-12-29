package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/model"
	"collect/internal/sources/rss"
	"collect/internal/store"
)

func TestRSSEnrichmentSkipsVideoPagesAndMarksEmptyExtractionChecked(t *testing.T) {
	orig := fetchRSSArticle
	var mu sync.Mutex
	var fetched []string
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		mu.Lock()
		fetched = append(fetched, raw)
		mu.Unlock()
		return rss.ExtractedArticle{}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	items := []model.Item{
		{
			Source: model.SourceRSS, ExternalID: "yt-1", Kind: model.KindArticle, Title: "Video",
			URL: "https://www.youtube.com/watch?v=vid-1", FeedURL: "https://example.com/feed.xml",
			Unread: true, SavedAt: base,
		},
		{
			Source: model.SourceRSS, ExternalID: "empty-1", Kind: model.KindArticle, Title: "Empty Story",
			Body: "short feed summary", URL: "https://example.com/empty", FeedURL: "https://example.com/feed.xml",
			Unread: true, SavedAt: base.Add(-time.Minute),
		},
	}
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		st, _ := store.Open(filepath.Join(dataDir, "items.json"))
		st.Upsert(items)
		_ = st.Close()
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	got := waitStoredItem(t, app, dataDir, "rss:empty-1", func(it model.Item) bool {
		return it.FullTextChecked && it.HTMLChecked
	})
	if !got.FullTextChecked || !got.HTMLChecked || got.FullText {
		t.Fatalf("empty extraction item = %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fetched) != 1 || fetched[0] != "https://example.com/empty" {
		t.Fatalf("article fetches = %v, want only the empty article", fetched)
	}
}

func TestRSSEnrichmentRunsConcurrentWorkersWithBound(t *testing.T) {
	orig := fetchRSSArticle
	total := rssEnrichWorkers + 4
	entered := make(chan struct{}, total)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAll()
	var active, peak atomic.Int32
	fetchRSSArticle = func(ctx context.Context, raw string) (rss.ExtractedArticle, error) {
		n := active.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		active.Add(-1)
		text := fmt.Sprintf("Full text for %s with enough linked article detail to replace the short feed summary.%sSecond paragraph with additional detail.", raw, "\n\n")
		return rss.ExtractedArticle{Text: text, HTML: "<p>" + text + "</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			items := make([]model.Item, 0, total)
			base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
			for i := 0; i < total; i++ {
				items = append(items, model.Item{
					Source: model.SourceRSS, ExternalID: fmt.Sprintf("worker-%02d", i),
					Kind: model.KindArticle, Title: fmt.Sprintf("Worker Story %02d", i),
					Body: "short feed summary", URL: fmt.Sprintf("https://example.com/worker-%02d", i),
					FeedURL: "https://example.com/feed.xml", Unread: true, SavedAt: base.Add(-time.Duration(i) * time.Minute),
				})
			}
			st.Upsert(items)
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	for i := 0; i < rssEnrichWorkers; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			releaseAll()
			t.Fatalf("enrichment started %d workers, want %d", i, rssEnrichWorkers)
		}
	}
	if got := peak.Load(); got != int32(rssEnrichWorkers) {
		releaseAll()
		t.Fatalf("enrichment peak concurrency = %d, want %d", got, rssEnrichWorkers)
	}
	releaseAll()
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	app.WaitUntil(5*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		full := 0
		for _, it := range st.Items() {
			if it.FullText && it.FullTextChecked && it.HTMLChecked {
				full++
			}
		}
		return full == total
	})
	if got := peak.Load(); got > int32(rssEnrichWorkers) {
		t.Fatalf("enrichment exceeded worker bound: peak %d > %d", got, rssEnrichWorkers)
	}
}
