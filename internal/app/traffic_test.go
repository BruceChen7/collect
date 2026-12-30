package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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

const singleItemFeed = `<?xml version="1.0"?><rss version="2.0"><channel><title>Feed</title><item><title>New Story</title><link>https://example.com/new</link><guid>new-1</guid><description>body</description></item></channel></rss>`

func TestRSSAutoLaunchRespectsCooldownAndManualSyncRuns(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, singleItemFeed)
	}))
	defer srv.Close()

	savedAt := time.Now()
	autoRSSOnLaunch = true
	defer func() { autoRSSOnLaunch = false }()

	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:         []feedSettings{{URL: srv.URL, Title: "Feed"}},
			FeedsSeeded:   true,
			RSSLastSyncAt: savedAt,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Settle()
	if got := requests.Load(); got != 0 {
		t.Fatalf("auto launch requests within cooldown = %d, want 0", got)
	}
	app.Press("id:syncRSSBtn")
	waitText(t, app, "New Story")
	if got := requests.Load(); got != 1 {
		t.Fatalf("manual sync requests = %d, want 1", got)
	}
}

func TestMeteredNetworkSkipsAutoRSSAndResumesOnUnmetered(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, singleItemFeed)
	}))
	defer srv.Close()

	autoRSSOnLaunch = true
	defer func() { autoRSSOnLaunch = false }()

	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	metered := core.Network{Online: true, Expensive: true}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{Network: &metered}),
	)
	waitText(t, app, "COLLECT")
	app.Settle()
	if got := requests.Load(); got != 0 {
		t.Fatalf("metered auto launch requests = %d, want 0", got)
	}

	unmetered := core.Network{Online: true}
	app.SetEnvironment(core.Environment{Network: &unmetered})
	waitText(t, app, "New Story")
	if got := requests.Load(); got != 1 {
		t.Fatalf("unmetered auto requests = %d, want 1", got)
	}
}

func TestMeteredNetworkSkipsBulkRSSEnrichmentAndResumesOnUnmetered(t *testing.T) {
	orig := fetchRSSArticle
	var calls atomic.Int32
	extracted := "Full article body with enough text to replace the feed summary.\n\nSecond paragraph of the full article."
	fetchRSSArticle = func(context.Context, string) (rss.ExtractedArticle, error) {
		calls.Add(1)
		return rss.ExtractedArticle{Text: extracted, HTML: "<p>" + extracted + "</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindText,
					Title: "头条目", Body: "x", Unread: true,
					SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				},
				{
					Source: model.SourceRSS, ExternalID: "https://example.com/a",
					Kind: model.KindArticle, Title: "待补全文文章", Body: "short summary",
					URL:      "https://example.com/a",
					Unread:   true,
					Starred:  true,
					SavedAt:  time.Unix(1700000000, 0),
					SyncedAt: time.Unix(1700000000, 0),
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	metered := core.Network{Online: true, Expensive: true}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{Network: &metered}),
	)
	waitText(t, app, "COLLECT")
	app.Settle()
	if got := calls.Load(); got != 0 {
		t.Fatalf("metered bulk enrichment calls = %d, want 0", got)
	}

	unmetered := core.Network{Online: true}
	app.SetEnvironment(core.Environment{Network: &unmetered})
	waitStoredItem(t, app, dataDir, "rss:https://example.com/a", func(it model.Item) bool {
		return it.FullText && it.Body == extracted
	})
	if got := calls.Load(); got == 0 {
		t.Fatal("unmetered bulk enrichment did not run")
	}
}

func TestRSSAutoSyncSnapshotRotatesOldestFeeds(t *testing.T) {
	feeds := make([]feedSettings, 120)
	for i := range feeds {
		feeds[i] = feedSettings{URL: fmt.Sprintf("https://example.com/%d", i)}
	}
	for i := 0; i < 50; i++ {
		feeds[i].LastSyncedAt = time.Unix(100, 0)
	}
	for i := 50; i < 100; i++ {
		feeds[i].LastSyncedAt = time.Unix(200, 0)
	}
	for i := 100; i < 120; i++ {
		feeds[i].LastSyncedAt = time.Unix(300, 0)
	}
	batch := rssAutoSyncSnapshot(feeds)
	if len(batch) != rssAutoSyncFeedBatch {
		t.Fatalf("batch = %d, want %d", len(batch), rssAutoSyncFeedBatch)
	}
	if batch[0].URL != feeds[0].URL || batch[len(batch)-1].URL != feeds[49].URL {
		t.Fatalf("batch should start with the oldest feeds, got %q..%q", batch[0].URL, batch[len(batch)-1].URL)
	}
	small := feeds[:10]
	if got := rssAutoSyncSnapshot(small); len(got) != len(small) {
		t.Fatalf("small feed list should be returned unchanged, got %d", len(got))
	}
}

func TestMobilePullToRefreshRotatesRSSBatch(t *testing.T) {
	var requests atomic.Int32
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		mu.Lock()
		seen[r.URL.Path]++
		mu.Unlock()
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Feed</title></channel></rss>`)
	}))
	defer srv.Close()

	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		feeds := make([]feedSettings, 120)
		for i := range feeds {
			feeds[i] = feedSettings{URL: fmt.Sprintf("%s/f%d", srv.URL, i), Title: fmt.Sprintf("Feed %d", i)}
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: feeds, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.PullToRefresh("id:items")
	app.WaitUntil(5*time.Second, func() bool {
		return requests.Load() >= 50 && !app.Find("id:items").Scroll.Refreshing
	})
	if got := requests.Load(); got != 50 {
		t.Fatalf("first pull refresh requests = %d, want 50", got)
	}
	app.PullToRefresh("id:items")
	app.WaitUntil(5*time.Second, func() bool {
		return requests.Load() >= 100 && !app.Find("id:items").Scroll.Refreshing
	})
	if got := requests.Load(); got != 100 {
		t.Fatalf("second pull refresh requests = %d, want 100", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 100 {
		t.Fatalf("unique feeds refreshed = %d, want 100 distinct feeds across two rotations", len(seen))
	}
	for path, n := range seen {
		if n != 1 {
			t.Fatalf("feed %s requested %d times, want 1", path, n)
		}
	}
}
