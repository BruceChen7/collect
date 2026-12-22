package app

import (
	"testing"
	"time"

	"collect/internal/model"
)

func TestFilterItems(t *testing.T) {
	saved := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	items := []model.Item{
		{Source: model.SourceTelegram, ExternalID: "1", Title: "未读文章", Body: "alpha", URL: "https://a.example", Unread: true, SavedAt: saved},
		{Source: model.SourceRaindrop, ExternalID: "2", Title: "星标未读", Body: "beta", Starred: true, Unread: true, SavedAt: saved},
		{Source: model.SourceRSS, ExternalID: "4", Title: "已读", Body: "delta", SavedAt: saved},
	}
	cases := []struct {
		name  string
		chip  chipFilter
		query string
		want  []string
	}{
		{name: "unread", chip: "unread", want: []string{"1", "2"}},
		{name: "star", chip: "star", want: []string{"2"}},
		{name: "all", chip: "all", want: []string{"1", "2", "4"}},
		{name: "query matches body", chip: "all", query: "alpha", want: []string{"1"}},
		{name: "query no match", chip: "all", query: "zzz", want: nil},
		{name: "query matches title", chip: "all", query: "星标", want: []string{"2"}},
		{name: "query matches url", chip: "all", query: "a.example", want: []string{"1"}},
		{name: "query matches title case-insensitively", chip: "all", query: "ALPHA", want: []string{"1"}},
		{name: "query matches chinese title", chip: "all", query: "未读", want: []string{"1", "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := filterItems(items, tc.chip, tc.query)
			if len(got) != len(tc.want) {
				t.Fatalf("filterItems(%q, %q) = %d items, want %v", tc.chip, tc.query, len(got), tc.want)
			}
			for i, wantID := range tc.want {
				if got[i].ExternalID != wantID {
					t.Fatalf("filterItems(%q, %q)[%d] = %q, want %q", tc.chip, tc.query, i, got[i].ExternalID, wantID)
				}
			}
		})
	}
}

func TestFilterItemsFoldAndTags(t *testing.T) {
	saved := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	items := []model.Item{
		{Source: model.SourceRSS, ExternalID: "fold", Title: "Rust Async Guide", Body: "UPPER body", Tags: []string{"Go Lang"}, Unread: true, SavedAt: saved},
		{Source: model.SourceRSS, ExternalID: "unicode", Title: "Éclair", Body: "Café", Unread: true, SavedAt: saved},
		{Source: model.SourceRSS, ExternalID: "chinese", Title: "中文标题", Body: "内容", Unread: true, SavedAt: saved},
	}
	cases := []struct {
		query string
		want  []string
	}{
		{"rust", []string{"fold"}},
		{"upper", []string{"fold"}},
		{"go lang", []string{"fold"}},
		{"éclair", []string{"unicode"}},
		{"café", []string{"unicode"}},
		{"中文", []string{"chinese"}},
		{"nomatch", nil},
	}
	for _, tc := range cases {
		got := filterItems(items, "all", tc.query)
		if len(got) != len(tc.want) {
			t.Fatalf("filterItems(query=%q) = %d items, want %v", tc.query, len(got), tc.want)
		}
		for i, wantID := range tc.want {
			if got[i].ExternalID != wantID {
				t.Fatalf("filterItems(query=%q)[%d] = %q, want %q", tc.query, i, got[i].ExternalID, wantID)
			}
		}
	}
}

func TestLatestSyncedAt(t *testing.T) {
	if got := latestSyncedAt(nil); !got.IsZero() {
		t.Fatalf("latestSyncedAt(nil) = %v, want zero", got)
	}
	t1 := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	t2 := time.Date(2026, 12, 16, 10, 30, 0, 0, time.Local)
	items := []model.Item{
		{SyncedAt: t1},
		{},
		{SyncedAt: t2},
		{SyncedAt: t1},
	}
	if got := latestSyncedAt(items); !got.Equal(t2) {
		t.Fatalf("latestSyncedAt = %v, want %v", got, t2)
	}
}
