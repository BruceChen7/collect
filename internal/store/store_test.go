package store

import (
	"path/filepath"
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
	s, err := Open(filepath.Join(t.TempDir(), "items.json"))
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
	if !s.SetArchived("rss:new", true) || !s.Items()[0].Archived() {
		t.Fatal("archive failed")
	}
}

func TestOpenRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Upsert([]model.Item{sample("a", time.Unix(100, 0))})
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Items()) != 1 {
		t.Fatalf("round trip lost items: %d", len(s2.Items()))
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
