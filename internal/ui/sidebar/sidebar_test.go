package sidebar

import (
	"testing"
	"time"
)

func TestSyncWhen(t *testing.T) {
	now := time.Date(2026, 12, 22, 15, 30, 0, 0, time.Local)
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"zero", time.Time{}, "未同步"},
		{"just now", now.Add(-20 * time.Second), "刚刚"},
		{"minutes", now.Add(-3 * time.Minute), "3 分钟前"},
		{"same day", time.Date(2026, 12, 22, 9, 12, 0, 0, time.Local), "09:12"},
		{"earlier this year", time.Date(2026, 12, 15, 9, 12, 0, 0, time.Local), "12-15"},
		{"past year", time.Date(2025, 12, 15, 9, 12, 0, 0, time.Local), "2025-12-15"},
		{"future", now.Add(time.Minute), "刚刚"},
	}
	for _, tc := range cases {
		if got := syncWhen(tc.at, now); got != tc.want {
			t.Errorf("%s: syncWhen = %q, want %q", tc.name, got, tc.want)
		}
	}
}
