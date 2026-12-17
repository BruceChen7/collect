package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/sources/youtube"
	settingsui "collect/internal/ui/settings"
)

func setBuiltinYouTubeClient(t *testing.T, id, secret string) {
	t.Helper()
	oldID, oldSecret := builtinYouTubeClientID, builtinYouTubeClientSecret
	builtinYouTubeClientID, builtinYouTubeClientSecret = id, secret
	t.Cleanup(func() {
		builtinYouTubeClientID, builtinYouTubeClientSecret = oldID, oldSecret
	})
}

func withYouTubeEndpoints(t *testing.T, tokenURL, apiBase string) {
	t.Helper()
	oldToken, oldAPI := youtube.TokenEndpoint, youtube.APIBase
	youtube.TokenEndpoint, youtube.APIBase = tokenURL, apiBase
	t.Cleanup(func() {
		youtube.TokenEndpoint, youtube.APIBase = oldToken, oldAPI
	})
}

func TestInitialYouTubeStatusAndViewHelpers(t *testing.T) {
	cases := []struct {
		refresh, client bool
		want            string
	}{
		{false, false, settingsui.YouTubeStatusNeedsClient},
		{false, true, settingsui.YouTubeStatusNeedsAuth},
		{true, true, settingsui.YouTubeStatusConnected},
		{true, false, settingsui.YouTubeStatusNeedsClient},
	}
	for _, c := range cases {
		if got := initialYouTubeStatus(c.refresh, c.client); got != c.want {
			t.Errorf("initialYouTubeStatus(%v,%v) = %q, want %q", c.refresh, c.client, got, c.want)
		}
	}
	if !(settings{}).youtubeLikedValue() {
		t.Fatal("liked should default to true before a choice is saved")
	}
	if (settings{YouTubeLikedChosen: true, YouTubeLiked: false}).youtubeLikedValue() {
		t.Fatal("saved liked=false must be respected")
	}

	needs := youtubeView{Status: settingsui.YouTubeStatusNeedsAuth}
	if needs.railStatus() != "未连接" || needs.title() != "未连接" || !needs.canConnect() {
		t.Fatalf("needsAuth view = %+v", needs)
	}
	if label, tone := needs.pill(); label != "未连接" || tone != settingsui.TokenToneNeutral {
		t.Fatalf("needsAuth pill = %q %v", label, tone)
	}
	expired := youtubeView{Status: settingsui.YouTubeStatusExpired}
	if expired.railStatus() != "需重连" || !expired.canConnect() {
		t.Fatalf("expired view = %+v", expired)
	}
	if !strings.Contains(expired.statusText(), "invalid_grant") {
		t.Fatalf("expired statusText = %q", expired.statusText())
	}
	connected := youtubeView{Status: settingsui.YouTubeStatusConnected, Channel: "我的频道"}
	if connected.railStatus() != "已连接" || !connected.connected() || connected.canConnect() {
		t.Fatalf("connected view = %+v", connected)
	}
	if !strings.Contains(connected.statusText(), "我的频道") {
		t.Fatalf("connected statusText = %q", connected.statusText())
	}
	if label, tone := connected.pill(); label != "已连接" || tone != settingsui.TokenToneAccent {
		t.Fatalf("connected pill = %q %v", label, tone)
	}
	waiting := youtubeView{Status: settingsui.YouTubeStatusWaiting}
	if !waiting.waiting() || waiting.canConnect() || waiting.railStatus() != "等待授权" {
		t.Fatalf("waiting view = %+v", waiting)
	}
	client := youtubeView{Status: settingsui.YouTubeStatusNeedsClient}
	if client.canConnect() || client.railStatus() != "未配置" || !strings.Contains(client.statusText(), "高级") {
		t.Fatalf("needsClient view = %+v", client)
	}

	selection := youtubeView{
		Liked: false,
		Playlists: []youtubePlaylistSetting{
			{ID: "a", Title: "产品灵感", Enabled: true},
			{ID: "b", Title: "技术收藏", Enabled: false},
		},
	}
	liked, playlists := selection.enabledSelection()
	if liked || len(playlists) != 1 || playlists[0].ID != "a" {
		t.Fatalf("enabledSelection = %v %+v", liked, playlists)
	}
}

func TestResolveYouTubeClientPriority(t *testing.T) {
	oldID, oldSecret := builtinYouTubeClientID, builtinYouTubeClientSecret
	t.Cleanup(func() {
		builtinYouTubeClientID, builtinYouTubeClientSecret = oldID, oldSecret
	})
	t.Setenv("COLLECT_YOUTUBE_CLIENT_ID", "")
	t.Setenv("COLLECT_YOUTUBE_CLIENT_SECRET", "")
	builtinYouTubeClientID, builtinYouTubeClientSecret = "built-id", "built-secret"

	if id, secret := resolveYouTubeClient("", ""); id != "built-id" || secret != "built-secret" {
		t.Fatalf("builtin = %q %q", id, secret)
	}
	if id, secret := resolveYouTubeClient("custom-id", "custom-secret"); id != "custom-id" || secret != "custom-secret" {
		t.Fatalf("custom = %q %q", id, secret)
	}
	t.Setenv("COLLECT_YOUTUBE_CLIENT_ID", "env-id")
	t.Setenv("COLLECT_YOUTUBE_CLIENT_SECRET", "env-secret")
	if id, secret := resolveYouTubeClient("", ""); id != "env-id" || secret != "env-secret" {
		t.Fatalf("env = %q %q", id, secret)
	}
	if id, secret := resolveYouTubeClient("custom-id", "custom-secret"); id != "custom-id" {
		t.Fatalf("custom should beat env, got %q %q", id, secret)
	}
	if id, secret := resolveYouTubeClient("custom-id", ""); id != "env-id" || secret != "env-secret" {
		t.Fatalf("partial custom should fall back to env, got %q %q", id, secret)
	}
	builtinYouTubeClientID, builtinYouTubeClientSecret = "", ""
	t.Setenv("COLLECT_YOUTUBE_CLIENT_ID", "")
	t.Setenv("COLLECT_YOUTUBE_CLIENT_SECRET", "")
	if id, secret := resolveYouTubeClient("", ""); id != "" || secret != "" {
		t.Fatalf("empty = %q %q", id, secret)
	}
}

func TestMergeYouTubePlaylistsPreservesEnabled(t *testing.T) {
	existing := []youtubePlaylistSetting{
		{ID: "PL1", Title: "旧标题", Enabled: true},
		{ID: "GONE", Title: "已删除", Enabled: true},
	}
	listed := []youtube.Playlist{
		{ID: "PL1", Title: "产品灵感", ItemCount: 24},
		{ID: "PL2", Title: "", ItemCount: 0},
	}
	got := mergeYouTubePlaylists(existing, listed)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0] != (youtubePlaylistSetting{ID: "PL1", Title: "产品灵感", Count: 24, Enabled: true}) {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1] != (youtubePlaylistSetting{ID: "PL2", Title: "PL2", Count: 0, Enabled: false}) {
		t.Fatalf("second = %+v", got[1])
	}
}

func TestYouTubeSettingsFieldsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	want := settings{
		YouTubeCustomClientID: "cid",
		YouTubeLikedChosen:    true,
		YouTubeLiked:          true,
		YouTubePlaylists: []youtubePlaylistSetting{
			{ID: "PL1", Title: "产品灵感", Count: 24, Enabled: true},
		},
	}
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	if !strings.Contains(string(raw), `"youtube_custom_client_id":"cid"`) ||
		!strings.Contains(string(raw), `"youtube_liked":true`) ||
		!strings.Contains(string(raw), `"youtube_playlists"`) {
		t.Fatalf("round trip lost youtube fields: %s", raw)
	}
	if len(got.YouTubePlaylists) != 1 || got.YouTubePlaylists[0].ID != "PL1" || !got.YouTubePlaylists[0].Enabled {
		t.Fatalf("playlists = %+v", got.YouTubePlaylists)
	}
}

func TestFetchYouTubeListsLikedAndSelectedPlaylists(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/channels", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"snippet":{"title":"我的频道"},"contentDetails":{"relatedPlaylists":{"likes":"LL"}}}]}`))
	})
	mux.HandleFunc("/playlistItems", func(w http.ResponseWriter, r *http.Request) {
		var item string
		switch r.URL.Query().Get("playlistId") {
		case "LL":
			item = `{"snippet":{"title":"点赞视频 A","publishedAt":"2026-12-15T14:10:00Z","resourceId":{"videoId":"v-liked"}},"contentDetails":{"videoId":"v-liked"}}`
		case "PL1":
			item = `{"snippet":{"title":"播放列表视频 B","publishedAt":"2026-12-16T10:00:00Z","resourceId":{"videoId":"v-pl1"}},"contentDetails":{"videoId":"v-pl1"}}`
		default:
			t.Errorf("unexpected playlist fetch: %s", r.URL.Query().Get("playlistId"))
		}
		_, _ = w.Write([]byte(`{"items":[` + item + `]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	withYouTubeEndpoints(t, srv.URL+"/token", srv.URL)

	client := &youtube.Client{AccessToken: "tok", HTTP: srv.Client()}
	out := fetchYouTubeLists(context.Background(), client, true, []youtubePlaylistSetting{
		{ID: "PL1", Title: "产品灵感", Enabled: true},
		{ID: "PL2", Title: "未勾选", Enabled: false},
	})
	if out.err != nil || out.partial != nil {
		t.Fatalf("err=%v partial=%v", out.err, out.partial)
	}
	if out.channel != "我的频道" || len(out.lists) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if out.lists[0].Ref.Liked == false || out.lists[0].Ref.PlaylistID != "LL" || out.lists[0].Items[0].VideoID != "v-liked" {
		t.Fatalf("liked list = %+v", out.lists[0])
	}
	if out.lists[1].Ref.PlaylistID != "PL1" || out.lists[1].Items[0].VideoID != "v-pl1" {
		t.Fatalf("playlist list = %+v", out.lists[1])
	}
}

func TestYouTubeSettingsNeedsAuthConnectWaitingAndCancel(t *testing.T) {
	setBuiltinYouTubeClient(t, "built-id", "built-secret")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-youtube")
	waitText(t, app, "连接 YouTube")
	if !app.Exists("id:youtubeConnect") {
		t.Fatal("connect button missing in needs_auth state")
	}

	app.Press("id:youtubeConnect")
	app.WaitUntil(3*time.Second, func() bool {
		return hasExactText(app, "等待浏览器授权…")
	})
	var authURL string
	for _, u := range app.OpenedURLs {
		if strings.HasPrefix(u, youtube.DefaultAuthEndpoint+"?") {
			authURL = u
		}
	}
	if authURL == "" {
		t.Fatalf("no auth URL opened: %v", app.OpenedURLs)
	}
	for _, want := range []string{"client_id=built-id", "code_challenge_method=S256", "access_type=offline", "prompt=consent", "redirect_uri=http%3A%2F%2F127.0.0.1%3A"} {
		if !strings.Contains(authURL, want) {
			t.Errorf("auth URL missing %q: %s", want, authURL)
		}
	}
	if !app.Exists("id:youtubeCancel") {
		t.Fatal("cancel button missing while waiting")
	}

	app.Press("id:youtubeCancel")
	waitText(t, app, "连接 YouTube")
	if app.Exists("id:youtubeCancel") {
		t.Fatal("cancel button should disappear after cancelling")
	}
}

func TestYouTubeSettingsConnectedAndDisconnect(t *testing.T) {
	setBuiltinYouTubeClient(t, "built-id", "built-secret")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"youtube_refresh_token": "rt-1"}),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-youtube")
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "已连接") })
	if !app.Exists("id:youtubeSync") {
		t.Fatal("sync button missing in connected state")
	}
	if !app.Exists("id:youtubeDisconnect") {
		t.Fatal("disconnect button missing in connected state")
	}
	if !app.Exists("id:youtubeLiked") {
		t.Fatal("liked checkbox missing in connected state")
	}

	app.Press("id:youtubeDisconnect")
	app.WaitUntil(3*time.Second, func() bool {
		return hasExactText(app, "已断开 YouTube 连接，已入库条目保留。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		for _, v := range app.Secrets.Items() {
			if v == "rt-1" {
				return false
			}
		}
		return true
	})
	waitText(t, app, "连接 YouTube")
}

func TestYouTubeManualSyncUpsertsItemsAndDetailShowsVideoCard(t *testing.T) {
	setBuiltinYouTubeClient(t, "built-id", "built-secret")
	var tokenHits, channelsHits, itemHits int
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		tokenHits++
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "rt-sync" {
			t.Errorf("token form = %v", r.PostForm)
		}
		_, _ = w.Write([]byte(`{"access_token":"at-sync","expires_in":3600,"token_type":"Bearer"}`))
	})
	mux.HandleFunc("/channels", func(w http.ResponseWriter, r *http.Request) {
		channelsHits++
		if r.Header.Get("Authorization") != "Bearer at-sync" {
			t.Errorf("channels auth = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"items":[{"snippet":{"title":"我的频道"},"contentDetails":{"relatedPlaylists":{"likes":"LL"}}}]}`))
	})
	mux.HandleFunc("/playlistItems", func(w http.ResponseWriter, r *http.Request) {
		itemHits++
		if r.URL.Query().Get("playlistId") != "LL" {
			t.Errorf("playlistId = %q", r.URL.Query().Get("playlistId"))
		}
		_, _ = w.Write([]byte(`{"items":[{"snippet":{"title":"为什么大多数 AI 产品活不过三年","description":"这期我们聊了聊 AI 产品留存。","channelTitle":"硅谷101","publishedAt":"2026-12-15T14:10:00Z","resourceId":{"videoId":"vid-1"},"thumbnails":{"high":{"url":"https://i.ytimg.com/vi/vid-1/hqdefault.jpg","width":480,"height":360}}},"contentDetails":{"videoId":"vid-1","videoPublishedAt":"2025-11-02T00:00:00Z"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	withYouTubeEndpoints(t, srv.URL+"/token", srv.URL)

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"youtube_refresh_token": "rt-sync"}),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-youtube")
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "已连接") })
	app.Press("id:closeSettings")
	app.Press("id:syncYouTubeBtn")
	app.WaitUntil(5*time.Second, func() bool {
		return hasExactText(app, "为什么大多数 AI 产品活不过三年")
	})
	app.WaitUntil(3*time.Second, func() bool {
		return hasExactText(app, "YouTube 同步完成：共 1 条，新增 1 条。")
	})
	if tokenHits != 1 || channelsHits != 1 || itemHits != 1 {
		t.Fatalf("hits token=%d channels=%d items=%d", tokenHits, channelsHits, itemHits)
	}

	app.Press("text:为什么大多数 AI 产品活不过三年")
	waitText(t, app, "YouTube · 点赞视频")
	waitText(t, app, "上方为 YouTube 视频封面。")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
}

func TestYouTubeSyncInvalidGrantShowsReconnect(t *testing.T) {
	setBuiltinYouTubeClient(t, "built-id", "built-secret")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
	}))
	defer srv.Close()
	withYouTubeEndpoints(t, srv.URL, srv.URL)

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"youtube_refresh_token": "rt-expired"}),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-youtube")
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "已连接") })
	app.Press("id:closeSettings")
	app.Press("id:syncYouTubeBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return hasExactText(app, "YouTube 授权已过期或已撤销，请在「设置 → YouTube」重新连接 Google 账号（已入库条目保留）。")
	})
	app.Press("id:settingsButton")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:youtubeConnect") })
	waitText(t, app, "重新连接 Google 账号")
}

func TestScreenshotSettingsYouTube(t *testing.T) {
	setBuiltinYouTubeClient(t, "built-id", "built-secret")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"youtube_refresh_token": "rt-1"}),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-youtube")
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "已连接") })
	app.Settle()
	app.Screenshot("desktop-settings-youtube")
}
