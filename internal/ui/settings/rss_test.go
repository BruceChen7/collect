package settings

import "testing"

func TestRSSFeedStateFailureText(t *testing.T) {
	tests := []struct {
		failures int
		state    rssFeedState
		text     string
	}{
		{failures: 0, state: rssFeedHealthy, text: ""},
		{failures: 1, state: rssFeedFailingOnce, text: "更新失败 1 次，稍后重试"},
		{failures: 2, state: rssFeedRepeatedFailure, text: "连续失败 2 次"},
		{failures: 3, state: rssFeedRepeatedFailure, text: "连续失败 3 次"},
	}
	for _, tt := range tests {
		state := rssFeedStateOf(tt.failures)
		if state != tt.state {
			t.Fatalf("rssFeedStateOf(%d) = %v, want %v", tt.failures, state, tt.state)
		}
		if got := state.failureText(tt.failures); got != tt.text {
			t.Fatalf("failureText(%d) = %q, want %q", tt.failures, got, tt.text)
		}
	}
}
