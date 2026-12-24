package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func settingsFeedFailures(path, url string) (int, bool) {
	s, err := loadSettings(path)
	if err != nil {
		return 0, false
	}
	for _, f := range s.Feeds {
		if f.URL == url {
			return f.ConsecutiveFailures, true
		}
	}
	return 0, false
}

func waitSettingsFeedFailures(t *testing.T, app *nsgotest.App, path, url string, want int) {
	t.Helper()
	app.WaitUntil(3*time.Second, func() bool {
		got, ok := settingsFeedFailures(path, url)
		return ok && got == want
	})
}

func TestRSSPollFeedbackHelpers(t *testing.T) {
	settingsErr := errors.New("save failed")
	reloadErr := errors.New("reload failed")
	if got := rssPersistenceSuffix(nil, nil); got != "" {
		t.Fatalf("suffix without errors = %q, want empty", got)
	}
	if got, want := rssPersistenceSuffix(settingsErr, nil), "但订阅状态未持久化：save failed"; got != want {
		t.Fatalf("suffix with settings error = %q, want %q", got, want)
	}
	if got, want := rssPersistenceSuffix(nil, reloadErr), "但订阅列表未刷新：reload failed"; got != want {
		t.Fatalf("suffix with reload error = %q, want %q", got, want)
	}
	if got, want := rssPersistenceSuffix(settingsErr, reloadErr), "但订阅状态未持久化：save failed"; got != want {
		t.Fatalf("suffix with both errors = %q, want %q", got, want)
	}
	if got, want := rssPersistenceParenthetical(settingsErr, reloadErr), "（订阅状态未持久化：save failed）（订阅列表未刷新：reload failed）"; got != want {
		t.Fatalf("parenthetical with both errors = %q, want %q", got, want)
	}
	checks := []struct {
		name        string
		auto        bool
		settingsErr error
		reloadErr   error
		added       int
		failures    int
		want        bool
	}{
		{name: "manual quiet", auto: false, want: true},
		{name: "auto quiet", auto: true, want: false},
		{name: "auto added", auto: true, added: 1, want: true},
		{name: "auto failures", auto: true, failures: 1, want: true},
		{name: "auto settings error", auto: true, settingsErr: settingsErr, want: true},
		{name: "auto reload error", auto: true, reloadErr: reloadErr, want: true},
	}
	for _, tc := range checks {
		if got := shouldReportRSSPoll(tc.auto, tc.settingsErr, tc.reloadErr, tc.added, tc.failures); got != tc.want {
			t.Fatalf("%s: shouldReportRSSPoll = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRSSFailureCountPersistsAndResets(t *testing.T) {
	var failBad atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := "Good"
		if r.URL.Path == "/bad" {
			name = "Bad"
			if failBad.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		etag := `"` + name + `-v1"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Header().Set("ETag", etag)
		fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>%s Feed</title><item><title>%s Story</title><link>https://example.com/%s</link><guid>%s-1</guid><description>Body</description></item></channel></rss>`, name, name, name, name)
	}))
	defer srv.Close()

	var dataDir string
	feeds := []feedSettings{
		{URL: srv.URL + "/good", Title: "Good Feed"},
		{URL: srv.URL + "/bad", Title: "Bad Feed"},
	}
	app := nsgotest.Start(t, rssFixtureRoot(feeds, &dataDir),
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	goodURL, badURL := srv.URL+"/good", srv.URL+"/bad"

	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询完成：抓到 2 条，新增 2 条（无新内容时为 0）。")
	waitSettingsFeedFailures(t, app, settingsPath, goodURL, 0)
	waitSettingsFeedFailures(t, app, settingsPath, badURL, 0)

	failBad.Store(true)
	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。 其中 1 个订阅失败。")
	waitSettingsFeedFailures(t, app, settingsPath, goodURL, 0)
	waitSettingsFeedFailures(t, app, settingsPath, badURL, 1)

	openSettingsPane(t, app, "rss")
	waitText(t, app, "更新失败 1 次，稍后重试")
	if !app.Exists("text:移除") {
		t.Fatal("failed feed row should use the compact remove action")
	}
	if h := app.Find("id:deleteFeed-1").Frame.Size.Height; h != 20 {
		t.Fatalf("desktop failed-row remove height = %v, want 20", h)
	}
	if app.Exists("text:" + badURL) {
		t.Fatal("failed feed row should replace its URL with failure text")
	}
	if !app.Exists("text:" + goodURL) {
		t.Fatal("healthy feed row should keep showing its URL")
	}

	app.Press("id:closeSettings")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:settingsDialog") })
	app.Press("id:syncRSSBtn")
	waitSettingsFeedFailures(t, app, settingsPath, badURL, 2)
	openSettingsPane(t, app, "rss")
	waitText(t, app, "连续失败 2 次")

	app.Press("id:closeSettings")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:settingsDialog") })
	failBad.Store(false)
	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	waitSettingsFeedFailures(t, app, settingsPath, badURL, 0)
	openSettingsPane(t, app, "rss")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:" + badURL) })
	if app.Exists("text:连续失败 2 次") || app.Exists("text:更新失败 1 次，稍后重试") {
		t.Fatal("failure status should clear after a successful 304 poll")
	}
	if app.Exists("text:移除") {
		t.Fatal("healthy feed rows should return to the trash icon action")
	}
}

func TestRSSAllFailedPersistsFailureAndRemoveDeletesFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	var dataDir string
	feeds := []feedSettings{{URL: srv.URL, Title: "Broken Feed"}}
	app := nsgotest.Start(t, rssFixtureRoot(feeds, &dataDir),
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询失败：rss "+srv.URL+": 500 Internal Server Error")
	waitSettingsFeedFailures(t, app, settingsPath, srv.URL, 1)
	openSettingsPane(t, app, "rss")
	waitText(t, app, "更新失败 1 次，稍后重试")
	if !app.Exists("text:移除") {
		t.Fatal("failed feed row should show the remove action")
	}
	app.Press("id:deleteFeed-0")
	waitText(t, app, "已删除订阅："+srv.URL)
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && !feedURLPresent(s.Feeds, srv.URL)
	})
}

func rssFixtureRoot(feeds []feedSettings, dataDir *string) func(*core.Scope) core.Node {
	return func(cx *core.Scope) core.Node {
		if dataDir != nil {
			*dataDir = cx.DataDir()
		}
		_ = os.MkdirAll(cx.DataDir(), 0o755)
		_ = saveSettings(filepath.Join(cx.DataDir(), "settings.json"), settings{
			Feeds:       feeds,
			FeedsSeeded: true,
		})
		return Root(cx)
	}
}

func rssScreenshotFeeds() []feedSettings {
	return []feedSettings{
		{URL: "https://hnrss.org/frontpage", Title: "Hacker News"},
		{URL: "https://github.com/nsgo-dev/nsgo/releases.atom", Title: "NSGo Releases", ConsecutiveFailures: 3},
		{URL: "https://www.ruanyifeng.com/blog/atom.xml", Title: "阮一峰的网络日志", ConsecutiveFailures: 1},
		{URL: "https://blog.cloudflare.com/rss/", Title: "Cloudflare Blog"},
	}
}

func TestRSSFailureStatusOnMobile(t *testing.T) {
	feeds := []feedSettings{
		{URL: "https://example.com/broken.xml", Title: "Broken Feed", ConsecutiveFailures: 3},
		{URL: "https://example.com/healthy.xml", Title: "Healthy Feed"},
	}
	app := nsgotest.Start(t, rssFixtureRoot(feeds, nil), nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	waitText(t, app, "连续失败 3 次")
	if !app.Exists("text:连续拉取失败会显示次数；成功拉取一次后计数清零。") {
		t.Fatal("mobile failure helper copy missing")
	}
	if !app.Exists("text:移除") {
		t.Fatal("mobile failed feed row should show the remove action")
	}
	if h := app.Find("id:deleteFeed-0").Frame.Size.Height; h != 32 {
		t.Fatalf("mobile failed-row remove height = %v, want 32", h)
	}
	if app.Exists("text:https://example.com/broken.xml") {
		t.Fatal("mobile failed feed row should hide the URL behind the failure status")
	}
	if !app.Exists("text:https://example.com/healthy.xml") {
		t.Fatal("mobile healthy feed row should keep showing the URL")
	}
}

func breakSettingsPath(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRSSSettingsPersistFailureReportsMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Persist Feed</title><item><title>Persist Item</title><link>https://example.com/persist</link><guid>persist-1</guid><description>Body</description></item></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	app := nsgotest.Start(t, rssFixtureRoot([]feedSettings{{URL: srv.URL, Title: "Persist Feed"}}, &dataDir),
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	settingsPath := filepath.Join(dataDir, "settings.json")
	breakSettingsPath(t, settingsPath)

	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询完成：抓到 1 条，新增 1 条（无新内容时为 0）。但订阅状态未持久化：read "+settingsPath+": is a directory")
}

func TestRSSAllFailedPersistFailureReportsMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	var dataDir string
	app := nsgotest.Start(t, rssFixtureRoot([]feedSettings{{URL: srv.URL, Title: "Broken Feed"}}, &dataDir),
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	settingsPath := filepath.Join(dataDir, "settings.json")
	breakSettingsPath(t, settingsPath)

	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询失败：rss "+srv.URL+": 500 Internal Server Error（订阅状态未持久化：read "+settingsPath+": is a directory）")
}

func TestScreenshotRSSFailureRows(t *testing.T) {
	app := nsgotest.Start(t, rssFixtureRoot(rssScreenshotFeeds(), nil),
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "rss")
	waitText(t, app, "连续失败 3 次")
	waitText(t, app, "更新失败 1 次，稍后重试")
	app.Screenshot("desktop-settings-rss-failures")
}

func TestScreenshotMobileRSSFailureRows(t *testing.T) {
	app := nsgotest.Start(t, rssFixtureRoot(rssScreenshotFeeds(), nil), nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	waitText(t, app, "连续失败 3 次")
	waitText(t, app, "更新失败 1 次，稍后重试")
	app.Screenshot("mobile-settings-rss-failures")
}
