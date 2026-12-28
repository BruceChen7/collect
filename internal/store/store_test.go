package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"collect/internal/model"
)

func sample(id string, saved time.Time) model.Item {
	return model.Item{
		Source: model.SourceRSS, ExternalID: id, Kind: model.KindArticle,
		Title: "T" + id, URL: "https://example.com/" + id,
		Unread: true, SavedAt: saved, SyncedAt: saved,
	}
}

func TestUpsertPreservesLocalStateAndSorts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	if added := s.Upsert([]model.Item{sample("old", t1), sample("new", t2)}); added != 2 {
		t.Fatalf("added = %d, want 2", added)
	}
	items := s.Items()
	if items[0].ExternalID != "new" {
		t.Fatalf("sort: first = %s, want new", items[0].ExternalID)
	}
	if !s.ToggleStar("rss:new") {
		t.Fatal("ToggleStar should report true")
	}
	s.MarkRead("rss:new")

	again := sample("new", t2)
	again.Title = "renamed remotely"
	if added := s.Upsert([]model.Item{again}); added != 0 {
		t.Fatalf("re-upsert added = %d, want 0", added)
	}
	got := s.Items()[0]
	if !got.Starred || got.Unread || got.Title != "renamed remotely" {
		t.Fatalf("local state lost or content not refreshed: %+v", got)
	}
	removed, ok := s.DeleteItem("rss:new")
	if !ok || removed.ExternalID != "new" {
		t.Fatalf("DeleteItem = %+v, %v", removed, ok)
	}
	if _, ok := s.DeleteItem("rss:new"); ok {
		t.Fatal("DeleteItem should miss an already deleted key")
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	remaining := reopened.Items()
	if len(remaining) != 1 || remaining[0].ExternalID != "old" {
		t.Fatalf("persisted items after delete = %+v", remaining)
	}
	if added := reopened.Upsert([]model.Item{sample("new", t2)}); added != 0 {
		t.Fatalf("deleted item resurrected on upsert: added = %d", added)
	}
	if items := reopened.Items(); len(items) != 1 || items[0].ExternalID != "old" {
		t.Fatalf("items after tombstoned upsert = %+v", items)
	}
}

func TestUpsertPreservesExtractedFullText(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	full := sample("story", t1)
	full.Body = "Extracted article body\n\nSecond paragraph"
	full.FullText = true
	s.Upsert([]model.Item{full})

	summary := sample("story", t1)
	summary.Title = "Updated feed title"
	summary.Body = "Article URL: https://example.com/story Points: 10"
	s.Upsert([]model.Item{summary})

	got := s.Items()[0]
	if got.Body != full.Body || !got.FullText {
		t.Fatalf("summary refresh replaced extracted full text: body=%q full_text=%v", got.Body, got.FullText)
	}
	if got.Title != "Updated feed title" {
		t.Fatalf("title did not refresh: %q", got.Title)
	}

	moved := sample("story", t1)
	moved.URL = "https://example.com/new-story"
	moved.Body = "new summary"
	s.Upsert([]model.Item{moved})
	got = s.Items()[0]
	if got.Body != "new summary" || got.FullText {
		t.Fatalf("changed URL kept old extracted body: body=%q full_text=%v", got.Body, got.FullText)
	}
}

func TestSetExtractedTextPreservesSyncedFields(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	item := sample("story", t1)
	item.Body = "feed summary"
	item.Starred = true
	s.Upsert([]model.Item{item})

	extracted := "Extracted body\n\nSecond paragraph"
	extractedHTML := "<p>Extracted body</p><p>Second paragraph</p>"
	if !s.SetExtractedText("rss:story", item.URL, extracted, extractedHTML, true, true, true) {
		t.Fatal("SetExtractedText did not update item")
	}
	got := s.Items()[0]
	if got.Body != extracted || got.ExtractedHTML != extractedHTML || !got.FullText || !got.FullTextChecked || !got.HTMLChecked || !got.Starred || got.Title != item.Title {
		t.Fatalf("after extraction = %+v", got)
	}

	update := sample("story", t1)
	update.Title = "Title from sync"
	update.Body = "Article URL: https://example.com/story Points: 10"
	s.Upsert([]model.Item{update})
	got = s.Items()[0]
	if got.Body != extracted || got.ExtractedHTML != extractedHTML || !got.FullText || !got.FullTextChecked || !got.HTMLChecked || got.Title != "Title from sync" {
		t.Fatalf("summary refresh lost extracted fields or title: %+v", got)
	}

	if s.SetExtractedText("rss:story", "https://example.com/other", "other body", "<p>other</p>", false, false, false) {
		t.Fatal("SetExtractedText updated item with changed URL")
	}
	got = s.Items()[0]
	if got.Body != extracted || got.ExtractedHTML != extractedHTML || !got.FullText || !got.HTMLChecked {
		t.Fatalf("URL mismatch changed item: %+v", got)
	}

	checked := sample("checked", t1)
	checked.Body = "short summary"
	s.Upsert([]model.Item{checked})
	if !s.SetExtractedText("rss:checked", checked.URL, "short summary", "", false, true, true) {
		t.Fatal("SetExtractedText did not record checked marker")
	}
	checkedUpdate := sample("checked", t1)
	checkedUpdate.Body = "updated short summary"
	s.Upsert([]model.Item{checkedUpdate})
	var checkedGot model.Item
	for _, it := range s.Items() {
		if it.Key() == "rss:checked" {
			checkedGot = it
		}
	}
	if checkedGot.Body != "updated short summary" || checkedGot.FullText || !checkedGot.FullTextChecked || !checkedGot.HTMLChecked {
		t.Fatalf("checked marker lost or summary not refreshed: %+v", checkedGot)
	}
}

func TestUpsertPreservesMediaLocalPath(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := model.Item{
		Source: model.SourceTelegram, ExternalID: "7", Kind: model.KindImage,
		Title: "pic", Unread: true, SavedAt: time.Unix(1700000000, 0),
		Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90, LocalPath: "/data/media/telegram-7.jpg"}},
	}
	s.Upsert([]model.Item{base})

	without := base
	without.Media = []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}}
	s.Upsert([]model.Item{without})
	got := s.Items()[0]
	if len(got.Media) != 1 || got.Media[0].LocalPath != "/data/media/telegram-7.jpg" {
		t.Fatalf("re-upsert without localpath lost it: %+v", got.Media)
	}

	withNew := base
	withNew.Media = []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90, LocalPath: "/data/media/telegram-7-new.jpg"}}
	s.Upsert([]model.Item{withNew})
	got = s.Items()[0]
	if len(got.Media) != 1 || got.Media[0].LocalPath != "/data/media/telegram-7-new.jpg" {
		t.Fatalf("re-upsert with new localpath did not replace: %+v", got.Media)
	}
}

func TestOpenRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{sample("a", time.Unix(100, 0))})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Items()) != 1 {
		t.Fatalf("round trip lost items: %d", len(s2.Items()))
	}
}

func TestOpenEmptyOrInvalidItemsFile(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(empty)
	if err != nil {
		t.Fatalf("empty file: %v", err)
	}
	if got := len(s.Items()); got != 0 {
		t.Fatalf("empty file items = %d, want 0", got)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"not":"array"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(bad); err == nil {
		t.Fatal("object items file should fail to open")
	}
}

func TestLargeContentOffloadsToSideFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("正文段落", 600)
	extractedHTML := "<p>" + body + "</p>"
	contentHTML := "<div>" + body + "</div>"
	it := sample("big", time.Unix(100, 0))
	it.Body = body
	it.ContentHTML = contentHTML
	it.ExtractedHTML = extractedHTML
	it.FullText = true
	it.HTMLChecked = true
	it.FullTextChecked = true
	s.Upsert([]model.Item{it})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "<p>") || len(raw) >= len(body) {
		t.Fatalf("items.json kept large content inline: %d bytes", len(raw))
	}
	got := s.Items()[0]
	if len(got.Body) > inlineContentLimit || got.ContentHTML != "" || got.ExtractedHTML != "" {
		t.Fatalf("metadata kept content: body=%d html=%d/%d", len(got.Body), len(got.ContentHTML), len(got.ExtractedHTML))
	}
	c, ok := s.Content("rss:big")
	if !ok || c.Body != body || c.ContentHTML != contentHTML || c.ExtractedHTML != extractedHTML {
		t.Fatalf("Content = ok=%v body=%d html=%d/%d", ok, len(c.Body), len(c.ContentHTML), len(c.ExtractedHTML))
	}
	if full := s.WithContent(got); full.Body != body || full.ExtractedHTML != extractedHTML {
		t.Fatal("WithContent did not fill full content")
	}

	summary := sample("big", time.Unix(100, 0))
	summary.Title = "Updated"
	summary.Body = "feed summary"
	s.Upsert([]model.Item{summary})
	got = s.Items()[0]
	if got.Title != "Updated" || !got.FullText || len(got.Body) > inlineContentLimit {
		t.Fatalf("summary refresh = title=%q fullText=%v bodyLen=%d", got.Title, got.FullText, len(got.Body))
	}
	c, _ = s.Content("rss:big")
	if c.Body != body || c.ContentHTML != contentHTML || c.ExtractedHTML != extractedHTML {
		t.Fatal("summary refresh lost offloaded content")
	}

	nextBody := strings.Repeat("新的正文", 800)
	nextHTML := "<p>" + nextBody + "</p>"
	if !s.SetExtractedText("rss:big", it.URL, nextBody, nextHTML, true, true, true) {
		t.Fatal("SetExtractedText did not update offloaded item")
	}
	c, _ = s.Content("rss:big")
	if c.Body != nextBody || c.ExtractedHTML != nextHTML || c.ContentHTML != contentHTML {
		t.Fatal("SetExtractedText lost updated or preserved content")
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c, ok = reopened.Content("rss:big")
	if !ok || c.Body != nextBody || c.ExtractedHTML != nextHTML {
		t.Fatal("reopened store lost offloaded content")
	}
	if _, ok := reopened.DeleteItem("rss:big"); !ok {
		t.Fatal("DeleteItem failed")
	}
	if _, ok := reopened.Content("rss:big"); ok {
		t.Fatal("content file survived delete")
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenTrimsOffloadedMetadataWithoutRewritingContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fullBody := strings.Repeat("完整正文内容", 200)
	it := sample("legacy", time.Unix(100, 0))
	it.Body = fullBody
	s.Upsert([]model.Item{it})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var items []model.Item
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Offloaded {
		t.Fatalf("saved item not offloaded: %+v", items)
	}
	items[0].Body = strings.Repeat("m", inlineContentLimit+512)
	if err := saveItemsFile(path, items); err != nil {
		t.Fatal(err)
	}
	relContent, err := filepath.Rel(dir, s.contentPath(it.Key()))
	if err != nil {
		t.Fatal(err)
	}
	beforeFile, err := os.ReadFile(filepath.Join(dir, relContent))
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Items()[0]
	if len(got.Body) > inlineContentLimit {
		t.Fatalf("metadata body = %d bytes, want <= %d", len(got.Body), inlineContentLimit)
	}
	content, ok := reopened.Content(got.Key())
	if !ok || content.Body != fullBody {
		t.Fatalf("content body lost: ok=%v len=%d want %d", ok, len(content.Body), len(fullBody))
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	afterFile, err := os.ReadFile(filepath.Join(dir, relContent))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeFile, afterFile) {
		t.Fatal("opening trimmed metadata rewrote offloaded content file")
	}
}

func TestOpenMigratesLegacyInlineContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	body := strings.Repeat("legacy body ", 200)
	extractedHTML := "<p>" + strings.Repeat("legacy html ", 200) + "</p>"
	it := sample("legacy", time.Unix(200, 0))
	it.Body = body
	it.ExtractedHTML = extractedHTML
	it.FullText = true
	it.HTMLChecked = true
	it.FullTextChecked = true
	raw, err := json.Marshal([]model.Item{it})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Items()[0]
	if len(got.Body) > inlineContentLimit || got.ExtractedHTML != "" {
		t.Fatalf("legacy content stayed inline: body=%d html=%d", len(got.Body), len(got.ExtractedHTML))
	}
	c, ok := s.Content("rss:legacy")
	if !ok || c.Body != body || c.ExtractedHTML != extractedHTML {
		t.Fatal("migration lost content")
	}
	migrated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(migrated), "legacy html legacy html") || len(migrated) >= len(raw) {
		t.Fatalf("items.json not rewritten without inline content: %d >= %d", len(migrated), len(raw))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c, ok = reopened.Content("rss:legacy")
	if !ok || c.Body != body || c.ExtractedHTML != extractedHTML {
		t.Fatal("reopened migrated store lost content")
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSetMediaLocalPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	withMedia := model.Item{
		Source: model.SourceTelegram, ExternalID: "42", Kind: model.KindImage,
		Title: "pic", Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
	}
	noMedia := model.Item{Source: model.SourceTelegram, ExternalID: "43", Kind: model.KindText, Title: "txt"}
	st.Upsert([]model.Item{withMedia, noMedia})
	if st.SetMediaLocalPath("telegram:missing", "/tmp/x.jpg") {
		t.Fatal("missing key reported success")
	}
	if st.SetMediaLocalPath(noMedia.Key(), "/tmp/x.jpg") {
		t.Fatal("media-less item reported success")
	}
	if !st.SetMediaLocalPath(withMedia.Key(), "/tmp/thumb.jpg") {
		t.Fatal("set media path failed")
	}
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range reopened.Items() {
		if it.Key() == withMedia.Key() {
			if len(it.Media) != 1 || it.Media[0].LocalPath != "/tmp/thumb.jpg" {
				t.Fatalf("persisted media = %+v", it.Media)
			}
			return
		}
	}
	t.Fatal("item missing after reopen")
}

func TestDeleteRSSFeedRemovesOnlyRelatedArticles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	feedA := sample("a-1", t1)
	feedA.Container = "Feed A"
	feedA.FeedURL = "https://example.com/a.xml"
	feedA.Starred = true
	feedA2 := sample("a-2", t1)
	feedA2.Container = "Feed A"
	feedA2.FeedURL = "https://example.com/a.xml"
	legacyA := sample("a-legacy", t1)
	legacyA.Container = "Feed A"
	feedB := sample("b-1", t1)
	feedB.Container = "Feed B"
	feedB.FeedURL = "https://example.com/b.xml"
	feedC := sample("c-1", t1)
	feedC.Container = "Feed A"
	feedC.FeedURL = "https://example.com/c.xml"
	raindrop := model.Item{Source: model.SourceRaindrop, ExternalID: "r-1", Kind: model.KindLink, Title: "Raindrop"}
	s.Upsert([]model.Item{feedA, feedA2, legacyA, feedB, feedC, raindrop})

	if got := s.DeleteRSSFeed("https://example.com/missing.xml", "Missing Feed"); got != 0 {
		t.Fatalf("DeleteRSSFeed missing = %d, want 0", got)
	}
	if got := s.DeleteRSSFeed("https://example.com/a.xml", "Feed A"); got != 2 {
		t.Fatalf("DeleteRSSFeed feed A = %d, want 2", got)
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, it := range reopened.Items() {
		keys[it.Key()] = true
	}
	if keys["rss:a-2"] || keys["rss:a-legacy"] {
		t.Fatalf("deleted feed items remain: %v", keys)
	}
	if !keys["rss:a-1"] {
		t.Fatalf("starred feed item was deleted: %v", keys)
	}
	if !keys["rss:b-1"] || !keys["rss:c-1"] || !keys["raindrop:r-1"] {
		t.Fatalf("unrelated items were removed: %v", keys)
	}
}

func TestDeleteRSSFeedUsesObservedContainer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	linked := sample("linked", t1)
	linked.Container = "Feed Document Title"
	linked.FeedURL = "https://example.com/feed.xml"
	legacy := sample("legacy", t1)
	legacy.Container = "Feed Document Title"
	other := sample("other", t1)
	other.Container = "Feed Document Title"
	other.FeedURL = "https://example.com/other.xml"
	s.Upsert([]model.Item{linked, legacy, other})

	if got := s.DeleteRSSFeed("https://example.com/feed.xml"); got != 2 {
		t.Fatalf("DeleteRSSFeed = %d, want 2", got)
	}
	keys := map[string]bool{}
	for _, it := range s.Items() {
		keys[it.Key()] = true
	}
	if keys["rss:linked"] || keys["rss:legacy"] {
		t.Fatalf("related items remain: %v", keys)
	}
	if !keys["rss:other"] {
		t.Fatalf("unrelated feed item removed: %v", keys)
	}
}

func TestReconcileRSSFeedsLinksLegacyAndRemovesOrphans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	active := sample("active", t1)
	active.Container = "Feed A"
	active.FeedURL = "https://example.com/a.xml"
	inactive := sample("inactive", t1)
	inactive.FeedURL = "https://example.com/gone.xml"
	inactiveStarred := sample("inactive-starred", t1)
	inactiveStarred.FeedURL = "https://example.com/gone.xml"
	inactiveStarred.Starred = true
	legacy := sample("legacy", t1)
	legacy.Container = "Feed A"
	legacyOrphan := sample("legacy-orphan", t1)
	legacyOrphan.Container = "Old Feed"
	legacyOrphanStarred := sample("legacy-orphan-starred", t1)
	legacyOrphanStarred.Container = "Old Feed"
	legacyOrphanStarred.Starred = true
	other := model.Item{Source: model.SourceRaindrop, ExternalID: "r-1", Kind: model.KindLink, Title: "Raindrop", Unread: true}
	s.Upsert([]model.Item{active, inactive, inactiveStarred, legacy, legacyOrphan, legacyOrphanStarred, other})

	removed, linked := s.ReconcileRSSFeeds(map[string][]string{
		"https://example.com/a.xml": {"Feed A"},
	})
	if removed != 2 || linked != 1 {
		t.Fatalf("ReconcileRSSFeeds = removed %d, linked %d; want 2, 1", removed, linked)
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.Item{}
	for _, it := range reopened.Items() {
		got[it.Key()] = it
	}
	if len(got) != 5 {
		t.Fatalf("reconciled item count = %d, want 5: %v", len(got), got)
	}
	if got["rss:legacy"].FeedURL != "https://example.com/a.xml" {
		t.Fatalf("legacy FeedURL = %q, want active feed", got["rss:legacy"].FeedURL)
	}
	if _, ok := got["rss:inactive"]; ok {
		t.Fatal("inactive feed item was not removed")
	}
	if _, ok := got["rss:legacy-orphan"]; ok {
		t.Fatal("legacy orphan was not removed")
	}
	for _, key := range []string{"rss:active", "rss:inactive-starred", "rss:legacy-orphan-starred", "raindrop:r-1"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("kept item %s missing: %v", key, got)
		}
	}
}

func TestReconcileRSSFeedsKeepsLegacyWhenActiveFeedUnresolved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	legacy := sample("legacy", t1)
	legacy.Container = "Feed Document Title"
	s.Upsert([]model.Item{legacy})

	removed, linked := s.ReconcileRSSFeeds(map[string][]string{
		"https://example.com/feed.xml": nil,
	})
	if removed != 0 || linked != 0 {
		t.Fatalf("ReconcileRSSFeeds = removed %d, linked %d; want 0, 0", removed, linked)
	}
	if items := s.Items(); len(items) != 1 {
		t.Fatalf("legacy item removed while active feed unresolved: %v", items)
	}

	observed := sample("observed", t1)
	observed.Container = "Feed Document Title"
	observed.FeedURL = "https://example.com/feed.xml"
	s.Upsert([]model.Item{observed})
	removed, linked = s.ReconcileRSSFeeds(map[string][]string{
		"https://example.com/feed.xml": nil,
	})
	if removed != 0 || linked != 1 {
		t.Fatalf("ReconcileRSSFeeds with observed container = removed %d, linked %d; want 0, 1", removed, linked)
	}
	for _, it := range s.Items() {
		if it.Key() == "rss:legacy" && it.FeedURL != "https://example.com/feed.xml" {
			t.Fatalf("legacy FeedURL = %q, want observed active feed", it.FeedURL)
		}
	}
}

func TestDeleteItemRebuildsIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	s.Upsert([]model.Item{sample("a", t0), sample("b", t0.Add(time.Hour)), sample("c", t0.Add(2*time.Hour))})
	if removed, ok := s.DeleteItem("rss:b"); !ok || removed.ExternalID != "b" {
		t.Fatalf("DeleteItem(middle) = %+v, %v", removed, ok)
	}
	if !s.ToggleStar("rss:c") {
		t.Fatal("ToggleStar on shifted index failed")
	}
	s.MarkRead("rss:a")
	foundC := false
	for _, it := range s.Items() {
		if it.ExternalID == "a" && it.Unread {
			t.Fatal("MarkRead on first item failed after shift")
		}
		if it.ExternalID == "c" && it.Starred {
			foundC = true
		}
	}
	if !foundC {
		t.Fatal("ToggleStar did not update shifted item c")
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	remaining := reopened.Items()
	if len(remaining) != 2 {
		t.Fatalf("remaining = %+v", remaining)
	}
}

func TestWriteBehindPersistsOnCloseAndWithoutFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{sample("a", time.Unix(100, 0))})
	if items := s.Items(); len(items) != 1 || items[0].ExternalID != "a" {
		t.Fatalf("in-memory items after upsert = %+v", items)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		reopened, err := Open(path)
		if err == nil {
			items := reopened.Items()
			_ = reopened.Close()
			if len(items) == 1 && items[0].ExternalID == "a" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("background saver did not persist upsert")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.MarkRead("rss:a")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if items := reopened.Items(); len(items) != 1 || items[0].Unread {
		t.Fatalf("close did not flush mark read: %+v", items)
	}
}

func TestWriteBehindCoalescesConcurrentMutations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("c-%02d", i)
			s.Upsert([]model.Item{sample(id, time.Unix(int64(100+i), 0))})
			s.ToggleStar("rss:" + id)
		}(i)
	}
	wg.Wait()
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	items := reopened.Items()
	if len(items) != 30 {
		t.Fatalf("persisted %d items, want 30", len(items))
	}
	for _, it := range items {
		if !it.Starred {
			t.Fatalf("item %s lost star state", it.ExternalID)
		}
	}
	if pending := reopened.SyncPending(); len(pending) == 0 {
		t.Fatal("concurrent star ops were not persisted")
	}
}

func TestOpenSnapshotReadsOffloadedContentWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fullBody := strings.Repeat("alpha beta gamma ", 120)
	it := sample("big", time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	it.Body = fullBody
	s.Upsert([]model.Item{it})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := readTree(t, dir)

	sn, err := OpenSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	items := sn.Items()
	if len(items) != 1 {
		t.Fatalf("snapshot items = %d, want 1", len(items))
	}
	if items[0].Body == fullBody {
		t.Fatal("expected large body to be offloaded in items.json")
	}
	if !items[0].Offloaded {
		t.Fatal("snapshot item missing offloaded marker")
	}
	if got := sn.WithContent(items[0]); got.Body != fullBody {
		t.Fatalf("WithContent body = %d chars, want %d", len(got.Body), len(fullBody))
	}
	if view := sn.ItemsView(); len(view) != 1 || view[0].Key() != "rss:big" {
		t.Fatalf("ItemsView = %+v, want rss:big", view)
	}
	if got, ok := sn.Lookup("rss:big"); !ok || got.Body != fullBody {
		t.Fatalf("Lookup = %v, body %d chars, want %d", ok, len(got.Body), len(fullBody))
	}
	if _, ok := sn.Lookup("rss:missing"); ok {
		t.Fatal("Lookup returned missing item")
	}
	reader := sn.NewContentReader()
	if body, ok := reader.Body("rss:big"); !ok || string(body) != fullBody {
		t.Fatalf("ContentReader body = %v, body %d chars, want %d", ok, len(body), len(fullBody))
	}
	if body, ok := reader.BodyParts(model.SourceRSS, "big"); !ok || string(body) != fullBody {
		t.Fatalf("ContentReader parts = %v, body %d chars, want %d", ok, len(body), len(fullBody))
	}
	if _, ok := reader.Body("rss:missing"); ok {
		t.Fatal("ContentReader returned missing content")
	}
	if after := readTree(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("OpenSnapshot changed files in the data directory")
	}

	missing := filepath.Join(dir, "missing", "items.json")
	empty, err := OpenSnapshot(missing)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Items()) != 0 {
		t.Fatalf("missing snapshot items = %d, want 0", len(empty.Items()))
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenSnapshot created directory: stat err = %v", err)
	}
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		out[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestContentReaderBodyEscapesAndFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	longBody := strings.Repeat("line \"quoted\" \\ \n\t中文 😀 ", 600)
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "long", Kind: model.KindArticle,
		Title: "Long", Body: longBody,
		SavedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	writeRaw := func(key, raw string) {
		t.Helper()
		rawStore := &Store{contentDir: filepath.Join(dir, "content")}
		if err := os.MkdirAll(rawStore.contentDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rawStore.contentPath(key), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeRaw("rss:empty", `{"content_html":"<p>only html</p>"}`)
	writeRaw("rss:reordered", `{"content_html":"x","body":"late\nbody"}`)
	writeRaw("rss:escaped", `{"body":"hi \u4e2d \ud83d\ude00 \"q\"","content_html":"x"}`)
	writeRaw("rss:broken", `{"body":"unterminated`)
	writeRaw("rss:badescape", `{"body":"bad\q"}`)

	reader := NewContentReader(path)
	if body, ok := reader.BodyParts(model.SourceRSS, "long"); !ok || string(body) != longBody {
		t.Fatalf("long body = %v, %d chars, want %d", ok, len(body), len(longBody))
	}
	if body, ok := reader.Body("rss:empty"); !ok || len(body) != 0 {
		t.Fatalf("empty body = %q, %v", body, ok)
	}
	if body, ok := reader.Body("rss:reordered"); !ok || string(body) != "late\nbody" {
		t.Fatalf("reordered body = %q, %v", body, ok)
	}
	if body, ok := reader.Body("rss:escaped"); !ok || string(body) != "hi 中 😀 \"q\"" {
		t.Fatalf("escaped body = %q, %v", body, ok)
	}
	if _, ok := reader.Body("rss:broken"); ok {
		t.Fatal("broken content decoded")
	}
	if _, ok := reader.Body("rss:badescape"); ok {
		t.Fatal("bad escape content decoded")
	}
}

func TestScanSnapshotStreamsItemsWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "stream", Kind: model.KindArticle,
		Title: "Stream", Body: strings.Repeat("body ", 100), URL: "https://example.com/stream",
		SavedAt: base, SyncedAt: base,
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := readTree(t, dir)
	var got []model.Item
	if err := ScanSnapshot(path, func(it model.Item) error {
		got = append(got, it)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Key() != "rss:stream" || !got[0].Offloaded {
		t.Fatalf("scanned = %+v", got)
	}
	if after := readTree(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("ScanSnapshot changed files in the data directory")
	}
	if err := ScanSnapshot(filepath.Join(dir, "missing.json"), func(model.Item) error {
		t.Fatal("missing file emitted item")
		return nil
	}); err != nil {
		t.Fatalf("missing scan err = %v", err)
	}
}

func TestOpenSnapshotDoesNotMigrateInlineContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	fullBody := strings.Repeat("legacy inline body ", 120)
	raw, err := json.Marshal([]model.Item{{
		Source: model.SourceRSS, ExternalID: "legacy", Kind: model.KindArticle,
		Title: "Legacy", Body: fullBody,
		SavedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	before := readTree(t, dir)

	sn, err := OpenSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	items := sn.Items()
	if len(items) != 1 || items[0].Body != fullBody {
		t.Fatalf("snapshot item body = %d chars, want %d inline chars", len(items[0].Body), len(fullBody))
	}
	if got := sn.WithContent(items[0]); got.Body != fullBody {
		t.Fatalf("WithContent body = %d chars, want %d", len(got.Body), len(fullBody))
	}
	if after := readTree(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("OpenSnapshot migrated or wrote files")
	}
}

func TestOffloadedMarkerPersistsAndClears(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("large-body ", 200)
	s.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "marker", Kind: model.KindArticle,
		Title: "Marker", Body: large,
		SavedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
	}})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	items := reopened.Items()
	if len(items) != 1 || !items[0].Offloaded {
		t.Fatalf("reopened item = %+v, want offloaded marker", items)
	}
	reopened.Upsert([]model.Item{{
		Source: model.SourceRSS, ExternalID: "marker", Kind: model.KindArticle,
		Title: "Marker", Body: "small body",
		SavedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
	}})
	if got := reopened.Items()[0]; got.Offloaded || got.Body != "small body" {
		t.Fatalf("shrunk item = %+v, want inline body without offloaded marker", got)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}
