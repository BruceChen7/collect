package settings

import "testing"

func TestResolvePane(t *testing.T) {
	cases := []struct {
		name    string
		pane    string
		compact bool
		want    string
	}{
		{name: "desktop empty defaults to raindrop", pane: "", compact: false, want: PaneRaindrop},
		{name: "desktop overview defaults to raindrop", pane: PaneOverview, compact: false, want: PaneRaindrop},
		{name: "desktop keeps explicit pane", pane: PaneRSS, compact: false, want: PaneRSS},
		{name: "mobile empty is overview", pane: "", compact: true, want: PaneOverview},
		{name: "mobile overview", pane: PaneOverview, compact: true, want: PaneOverview},
		{name: "mobile keeps explicit pane", pane: PaneTelegram, compact: true, want: PaneTelegram},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolvePane(tc.pane, tc.compact); got != tc.want {
				t.Fatalf("resolvePane(%q, %v) = %q, want %q", tc.pane, tc.compact, got, tc.want)
			}
		})
	}
}
