package list

import (
	"testing"
	"time"

	"collect/internal/model"
)

func TestUpdatedLabel(t *testing.T) {
	if got := UpdatedLabel(time.Time{}); got != "" {
		t.Fatalf("UpdatedLabel(zero) = %q, want empty", got)
	}
	at := time.Date(2026, 12, 16, 9, 5, 0, 0, time.Local)
	if got := UpdatedLabel(at); got != "更新于 09:05" {
		t.Fatalf("UpdatedLabel = %q, want 更新于 09:05", got)
	}
}

func TestDesktopGroupLabel(t *testing.T) {
	now := time.Date(2026, 12, 16, 17, 0, 0, 0, time.Local)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 9, 12, 0, 0, time.Local) }
	if got := desktopGroupLabel(refsOf(model.Item{SavedAt: day(16)}), 0, now); got != "今天 · 12月16日" {
		t.Fatalf("today label = %q", got)
	}
	if got := desktopGroupLabel(refsOf(model.Item{SavedAt: day(15)}), 0, now); got != "昨天 · 12月15日" {
		t.Fatalf("yesterday label = %q", got)
	}
	if got := desktopGroupLabel(refsOf(model.Item{SavedAt: day(10)}), 0, now); got != "12月10日" {
		t.Fatalf("earlier label = %q", got)
	}
	items := []model.Item{{SavedAt: day(16)}, {SavedAt: day(16)}, {SavedAt: day(15)}}
	refs := refsOf(items...)
	if !desktopGroupStart(refs, 0) || desktopGroupStart(refs, 1) || !desktopGroupStart(refs, 2) || desktopGroupStart(refs, 3) {
		t.Fatalf("group starts = %v %v %v %v", desktopGroupStart(refs, 0), desktopGroupStart(refs, 1), desktopGroupStart(refs, 2), desktopGroupStart(refs, 3))
	}
	if got := desktopGroupCount(refs, 0); got != 2 {
		t.Fatalf("group count at 0 = %d, want 2", got)
	}
	if got := desktopGroupCount(refs, 2); got != 1 {
		t.Fatalf("group count at 2 = %d, want 1", got)
	}
	if got := desktopGroupCount(refs, 3); got != 0 {
		t.Fatalf("group count out of range = %d, want 0", got)
	}
}

func refsOf(items ...model.Item) []*model.Item {
	out := make([]*model.Item, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}
