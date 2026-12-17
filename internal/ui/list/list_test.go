package list

import (
	"testing"
	"time"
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
