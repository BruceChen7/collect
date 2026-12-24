package settings

import "testing"

func TestRSSFeedFailureText(t *testing.T) {
	tests := []struct {
		failures int
		want     string
	}{
		{failures: 0, want: ""},
		{failures: 1, want: "更新失败 1 次，稍后重试"},
		{failures: 2, want: "连续失败 2 次"},
		{failures: 3, want: "连续失败 3 次"},
	}
	for _, tt := range tests {
		if got := rssFeedFailureText(tt.failures); got != tt.want {
			t.Fatalf("rssFeedFailureText(%d) = %q, want %q", tt.failures, got, tt.want)
		}
	}
}
