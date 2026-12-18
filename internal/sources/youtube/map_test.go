package youtube

import (
	"testing"
	"time"

	"collect/internal/model"
)

func TestMapItemsMapsAndDeduplicatesAcrossLists(t *testing.T) {
	t1 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	lists := []FetchedList{
		{
			Ref: ListRef{PlaylistID: "LL", Title: LikedTitle, Liked: true},
			Items: []PlaylistItem{
				{
					VideoID: "vid-1", Title: "AI 产品为什么活不过三年", Description: "留存与护城河",
					ChannelTitle: "硅谷101", AddedAt: t1, VideoPublishedAt: time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC),
					Thumbnail: Thumbnail{URL: "https://i.ytimg.com/v1.jpg", Width: 480, Height: 360},
				},
				{VideoID: "", Title: "deleted placeholder"},
			},
		},
		{
			Ref: ListRef{PlaylistID: "PL1", Title: "产品灵感"},
			Items: []PlaylistItem{
				{
					VideoID: "vid-1", Title: "AI 产品为什么活不过三年（改标题）", Description: "duplicate",
					ChannelTitle: "硅谷101", AddedAt: t2,
					Thumbnail: Thumbnail{URL: "https://i.ytimg.com/v1-b.jpg"},
				},
				{VideoID: "vid-2", Title: "OAuth 2.0 与 PKCE", ChannelTitle: "ByteByteGo", AddedAt: t2},
			},
		},
	}
	items := MapItems(lists, now)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2: %+v", len(items), items)
	}
	first := items[0]
	if first.Source != model.SourceYouTube || first.ExternalID != "vid-1" || first.Kind != model.KindVideo {
		t.Fatalf("first = %+v", first)
	}
	if first.Title != "AI 产品为什么活不过三年" {
		t.Fatalf("title = %q", first.Title)
	}
	if first.URL != "https://www.youtube.com/watch?v=vid-1" {
		t.Fatalf("url = %q", first.URL)
	}
	if first.Author != "硅谷101" || first.Body != "留存与护城河" {
		t.Fatalf("author/body = %q / %q", first.Author, first.Body)
	}
	if first.Container != "产品灵感" {
		t.Fatalf("container = %q, want 产品灵感", first.Container)
	}
	if len(first.Tags) != 2 || first.Tags[0] != LikedTitle || first.Tags[1] != "产品灵感" {
		t.Fatalf("tags = %v", first.Tags)
	}
	if !first.SavedAt.Equal(t1) {
		t.Fatalf("savedAt = %v, want earliest %v", first.SavedAt, t1)
	}
	if !first.SyncedAt.Equal(now) || !first.Unread {
		t.Fatalf("syncedAt=%v unread=%v", first.SyncedAt, first.Unread)
	}
	if len(first.Media) != 1 || first.Media[0].URL != "https://i.ytimg.com/v1.jpg" || first.Media[0].Width != 480 || first.Media[0].Height != 360 {
		t.Fatalf("media = %+v", first.Media)
	}
	second := items[1]
	if second.ExternalID != "vid-2" || second.Container != "产品灵感" || len(second.Tags) != 1 || second.SavedAt != t2 {
		t.Fatalf("second = %+v", second)
	}
}

func TestMapItemsLikedOnlyUsesLikedContainer(t *testing.T) {
	now := time.Unix(1700000000, 0)
	items := MapItems([]FetchedList{{
		Ref:   ListRef{PlaylistID: "LL", Liked: true},
		Items: []PlaylistItem{{VideoID: "v", Title: "", AddedAt: now, VideoPublishedAt: now.Add(-time.Hour)}},
	}}, now)
	if len(items) != 1 {
		t.Fatalf("len = %d", len(items))
	}
	it := items[0]
	if it.Container != LikedTitle || len(it.Tags) != 1 || it.Tags[0] != LikedTitle {
		t.Fatalf("container=%q tags=%v", it.Container, it.Tags)
	}
	if it.Title != "https://www.youtube.com/watch?v=v" {
		t.Fatalf("title fallback = %q", it.Title)
	}
}

func TestMapItemsSavedAtFallsBackToVideoPublishedAt(t *testing.T) {
	now := time.Unix(1700000000, 0)
	pub := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	items := MapItems([]FetchedList{{
		Ref:   ListRef{PlaylistID: "PL1", Title: "技术收藏"},
		Items: []PlaylistItem{{VideoID: "v", Title: "t", VideoPublishedAt: pub}},
	}}, now)
	if len(items) != 1 || !items[0].SavedAt.Equal(pub) {
		t.Fatalf("items = %+v", items)
	}
}
