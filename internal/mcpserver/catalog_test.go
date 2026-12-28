package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collect/internal/model"
	"collect/internal/store"
)

func TestCatalogSearchesOffloadedContentAndRefreshes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	body := strings.Repeat("padding ", 200) + "needleword appears only deep in the extracted article"
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "deep", Kind: model.KindArticle,
		Title: "Long article", Body: body, URL: "https://example.com/deep",
		SavedAt: base, SyncedAt: base,
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	cat := NewCatalog(dir)
	res, err := cat.Search(SearchQuery{Query: "needleword"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Items[0].Key != "rss:deep" || !strings.Contains(res.Items[0].Excerpt, "needleword") {
		t.Fatalf("full-text search = %+v", res)
	}
	got, ok, err := cat.Item("rss:deep")
	if err != nil || !ok {
		t.Fatalf("Item = %v, %v", ok, err)
	}
	if got.Body != body {
		t.Fatalf("Item body = %d chars, want %d", len(got.Body), len(body))
	}
	if _, ok, err := cat.Item("rss:missing"); err != nil || ok {
		t.Fatalf("missing Item = %v, %v", ok, err)
	}

	s2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s2.Upsert([]model.Item{{
		Source: model.SourceTelegram, ExternalID: "fresh", Kind: model.KindText,
		Title: "Freshword note", Body: "new item", SavedAt: base.Add(time.Minute), SyncedAt: base,
	}})
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}
	res, err = cat.Search(SearchQuery{Query: "freshword"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Items[0].Key != "telegram:fresh" {
		t.Fatalf("refreshed search = %+v", res)
	}
}

func TestCatalogReportsMissingDataFile(t *testing.T) {
	cat := NewCatalog(t.TempDir())
	if _, err := cat.Search(SearchQuery{}); err == nil || !strings.Contains(err.Error(), DataDirEnv) {
		t.Fatalf("missing file search err = %v", err)
	}
	if _, _, err := cat.Item("rss:1"); err == nil || !strings.Contains(err.Error(), DataDirEnv) {
		t.Fatalf("missing file item err = %v", err)
	}
}

func TestCatalogReloadsReplacedFileWithSameStamp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	stamp := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	write := func(body string) {
		raw, err := json.Marshal([]model.Item{{
			Source: model.SourceRSS, ExternalID: "same", Kind: model.KindText,
			Title: "Same title", Body: body, SavedAt: stamp, SyncedAt: stamp,
		}})
		if err != nil {
			t.Fatal(err)
		}
		tmp := path + ".next"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(tmp, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	write("alpha-0000")
	cat := NewCatalog(dir)
	if got, err := cat.Search(SearchQuery{Query: "alpha-0000"}); err != nil || got.Total != 1 {
		t.Fatalf("first search = %+v, %v", got, err)
	}
	write("bravo-0000")
	if got, err := cat.Search(SearchQuery{Query: "bravo-0000"}); err != nil || got.Total != 1 {
		t.Fatalf("replaced search = %+v, %v; cache kept old file", got, err)
	}
	if got, err := cat.Search(SearchQuery{Query: "alpha-0000"}); err != nil || got.Total != 0 {
		t.Fatalf("old content search = %+v, %v", got, err)
	}
}

func TestCatalogDoesNotCacheDegradedContentBody(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	body := strings.Repeat("padding ", 200) + "deepneedle"
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "deep", Kind: model.KindArticle,
		Title: "Long article", Body: body, SavedAt: time.Unix(1, 0), SyncedAt: time.Unix(1, 0),
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "content"))
	if err != nil || len(files) != 1 {
		t.Fatalf("content files = %v, %v", files, err)
	}
	contentPath := filepath.Join(dir, "content", files[0].Name())
	saved, err := os.ReadFile(contentPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(contentPath); err != nil {
		t.Fatal(err)
	}
	cat := NewCatalog(dir)
	if got, err := cat.Search(SearchQuery{Query: "deepneedle"}); err != nil || got.Total != 0 {
		t.Fatalf("degraded search = %+v, %v", got, err)
	}
	if err := os.WriteFile(contentPath, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := cat.Search(SearchQuery{Query: "deepneedle"}); err != nil || got.Total != 1 {
		t.Fatalf("retried search = %+v, %v; degraded body was cached", got, err)
	}
}

func TestCatalogSearchContextCanceled(t *testing.T) {
	cat := NewCatalog(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cat.SearchContext(ctx, SearchQuery{Query: "needleword"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("SearchContext err = %v, want context.Canceled", err)
	}
}

func TestCatalogRebuildsItemMetadataFromDataset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	body := strings.Repeat("padding ", 200) + "needleword"
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "meta", Kind: model.KindArticle,
		Title: "Meta item", Body: body, URL: "https://example.com/meta",
		Author: "Author", Container: "Feed", FeedURL: "https://example.com/feed.xml",
		Tags: []string{"go", "reading"}, FullText: true, Unread: true,
		Media:   []model.Media{{URL: "https://example.com/a.jpg", MIME: "image/jpeg", LocalPath: "/tmp/a.jpg", Width: 320, Height: 200}},
		SavedAt: base, SyncedAt: base,
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cat := NewCatalog(dir)
	got, ok, err := cat.Item("rss:meta")
	if err != nil || !ok {
		t.Fatalf("Item = %v, %v", ok, err)
	}
	if got.Body != body || got.Author != "Author" || got.Container != "Feed" || got.FeedURL != "https://example.com/feed.xml" ||
		!got.FullText || !got.Unread || got.Starred || len(got.Tags) != 2 || len(got.Media) != 1 ||
		got.Media[0].LocalPath != "/tmp/a.jpg" || got.Media[0].Width != 320 || !got.SavedAt.Equal(base) {
		t.Fatalf("item metadata = %+v", got)
	}
	if _, ok, _ := cat.Item("rss:missing"); ok {
		t.Fatal("missing item found")
	}
	res, err := cat.Search(SearchQuery{Tag: "READING", Unread: boolPtr(true)})
	if err != nil || res.Total != 1 || len(res.Items[0].Tags) != 2 || res.Items[0].Tags[1] != "reading" {
		t.Fatalf("tag search = %+v, %v", res, err)
	}
}

func TestCatalogReleasesSnapshotAfterIdle(t *testing.T) {
	cat := seedCatalog(t)
	cat.idleRelease = 20 * time.Millisecond
	if _, err := cat.Search(SearchQuery{}); err != nil {
		t.Fatal(err)
	}
	cat.mu.Lock()
	loaded := cat.current != nil
	cat.mu.Unlock()
	if !loaded {
		t.Fatal("snapshot not loaded")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		cat.mu.Lock()
		released := cat.current == nil && cat.timer == nil
		cat.mu.Unlock()
		if released {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("snapshot was not released after idle timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if res, err := cat.Search(SearchQuery{}); err != nil || res.Total != 2 {
		t.Fatalf("search after idle release = %+v, %v", res, err)
	}
	cat.mu.Lock()
	if cat.timer != nil {
		cat.timer.Stop()
		cat.timer = nil
	}
	cat.mu.Unlock()
}
