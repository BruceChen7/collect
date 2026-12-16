package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/model"
	"collect/internal/sources"
	"collect/internal/store"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		autoRSSOnLaunch = false
		os.Setenv("RAINDROP_TOKEN", "")
		os.Setenv("COLLECT_TELEGRAM_EXPORT", "")
		return m.Run()
	})
}

func hasExactText(app *nsgotest.App, text string) bool {
	for _, s := range app.Texts() {
		if s == text {
			return true
		}
	}
	return false
}

func waitText(t *testing.T, app *nsgotest.App, text string) {
	t.Helper()
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:" + text) })
}

func TestDesktopFilterAndStar(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	// Source filter: only Raindrop rows remain.
	app.Press("id:sourceTabs >> text:Raindrop")
	waitText(t, app, "Designing Interfaces That Feel Native")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:在京都拍的清晨照片")
	})

	// Star the selected item from the detail toolbar.
	app.Press("id:starToggle")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:已星标") })
}

func TestDesktopSearch(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:chipTabs >> text:全部")
	app.Type("id:search", "SQLite")
	waitText(t, app, "SQLite 成为个人知识库引擎")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:在京都拍的清晨照片")
	})
}

func TestPickTokenResolution(t *testing.T) {
	cases := []struct{ env, secret, want string }{
		{"env-token", "secret-token", "env-token"},
		{"", "secret-token", "secret-token"},
		{"env-token", "", "env-token"},
		{"", "", ""},
		{"  ", " secret-token ", "secret-token"},
	}
	for _, c := range cases {
		if got := pickToken(c.env, c.secret); got != c.want {
			t.Errorf("pickToken(%q, %q) = %q, want %q", c.env, c.secret, got, c.want)
		}
	}
	if got := pickTelegramPath("/env.json", "/saved.json"); got != "/env.json" {
		t.Errorf("pickTelegramPath env = %q", got)
	}
	if got := pickTelegramPath("", "/saved.json"); got != "/saved.json" {
		t.Errorf("pickTelegramPath saved = %q", got)
	}
	if got := pickTelegramPath("", ""); got != "" {
		t.Errorf("pickTelegramPath empty = %q", got)
	}
}

func TestSettingsFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	got, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.TelegramExportPath != "" {
		t.Fatalf("missing file = %+v", got)
	}
	want := settings{TelegramExportPath: "/tmp/telegram-export.json", TelegramAPIID: 123456, TelegramSyncCursor: 4821, TelegramSyncSeeded: true, FeedsSeeded: true, Feeds: []feedSettings{{URL: "https://example.com/feed.xml", Title: "Example", ETag: `"v1"`, LastModified: "Mon, 02 Jan 2006 15:04:05 GMT"}, {URL: "https://hnrss.org/frontpage"}}}
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("settings file mode = %o, want 600", perm)
	}
	got, err = loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	got, err = loadSettings(path + "-missing")
	if err != nil {
		t.Fatal(err)
	}
	if got.TelegramExportPath != "" {
		t.Fatalf("missing = %+v", got)
	}
	bad := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(bad); err == nil {
		t.Fatal("corrupt settings file: expected error")
	}
}

func TestUpdateSettingsMergesFreshFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettings(path, settings{TelegramExportPath: "/tmp/export.json", TelegramAPIID: 42, FeedsSeeded: true, Feeds: []feedSettings{{URL: "https://example.com/feed.xml", Title: "Example"}}}); err != nil {
		t.Fatal(err)
	}
	if err := updateSettingsFile(path, func(s *settings) {
		s.TelegramSyncCursor = 99
		s.TelegramSyncSeeded = true
	}); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	want := settings{TelegramExportPath: "/tmp/export.json", TelegramAPIID: 42, TelegramSyncCursor: 99, TelegramSyncSeeded: true, FeedsSeeded: true, Feeds: []feedSettings{{URL: "https://example.com/feed.xml", Title: "Example"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %+v, want %+v", got, want)
	}
}

func TestSettingsSaveRaindropToken(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Type("id:raindropToken", "test-token-123")
	app.Press("id:saveToken")

	app.WaitUntil(3*time.Second, func() bool {
		for _, v := range app.Secrets.Items() {
			if v == "test-token-123" {
				return true
			}
		}
		return false
	})

	app.Press("id:settingsButton")
	waitText(t, app, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
}

func TestSettingsSeededTokenAndClear(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"raindrop_token": "seeded-token"}),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")

	app.Press("id:clearToken")
	app.WaitUntil(3*time.Second, func() bool { return len(app.Secrets.Items()) == 0 })
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:尚未保存 token。填写后点「保存 token」存入系统钥匙串。")
	})
}

func TestSettingsSavedTokenSurvivesRestart(t *testing.T) {
	app1 := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app1, "统一收藏箱")

	app1.Press("id:settingsButton")
	waitText(t, app1, "Raindrop Test token")
	app1.Type("id:raindropToken", "restart-token")
	app1.Press("id:saveToken")
	app1.WaitUntil(3*time.Second, func() bool {
		for _, v := range app1.Secrets.Items() {
			if v == "restart-token" {
				return true
			}
		}
		return false
	})
	var saved string
	for _, v := range app1.Secrets.Items() {
		saved = v
	}
	if saved == "" {
		t.Fatal("no saved token to restart with")
	}

	app2 := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"raindrop_token": saved}),
	)
	waitText(t, app2, "统一收藏箱")
	app2.Press("id:settingsButton")
	waitText(t, app2, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
}

func TestSettingsEnvTokenShown(t *testing.T) {
	t.Setenv("RAINDROP_TOKEN", "x")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。")
}

func TestSettingsDraftClearedOnClose(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Type("id:raindropToken", "draft-token")
	app.Press("id:closeSettings")

	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("id:saveToken") && !app.Enabled("id:saveToken")
	})
	if items := app.Secrets.Items(); len(items) != 0 {
		t.Fatalf("secrets = %v, want empty", items)
	}
}

func TestSyncTelegramViaEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram-export.json")
	data := []byte(`{"messages":[{"id":4821,"date":"2026-12-16T09:12:00","from":"数据工坊","message":["本周必读：",{"type":"link","text":"RSS 死了很多年","href":"https://example.com/rss"}]}]}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COLLECT_TELEGRAM_EXPORT", path)

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("text:导入 Telegram 导出")
	waitText(t, app, "RSS 死了很多年")
}

func TestSyncRaindropWithoutToken(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("text:同步 Raindrop")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。")
	})
}

func TestSettingsSaveTelegramCreds(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret-1")
	app.Press("id:saveTelegramCreds")

	app.WaitUntil(3*time.Second, func() bool {
		for _, v := range app.Secrets.Items() {
			if v == "hash-secret-1" {
				return true
			}
		}
		return false
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})
}

func TestTelegramLoginRequiresCreds(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramPhone", "+8613800000000")
	app.Press("id:telegramLoginBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 登录失败：先在上方保存 api_id/api_hash。")
	})
}

func TestCopyLinkFeedbackWording(t *testing.T) {
	if got := copyLinkFeedback("https://example.com/a", nil); got != "已复制链接：https://example.com/a" {
		t.Fatalf("success wording = %q", got)
	}
	if got := copyLinkFeedback("https://example.com/a", fmt.Errorf("denied")); got != "复制链接失败：denied" {
		t.Fatalf("failure wording = %q", got)
	}
}

func TestDesktopSingleClickSelectsRow(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")

	app.Press("text:在京都拍的清晨照片（自己发的图片消息）")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:4755") })
}

func TestOriginalLinkCardOpensURL(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:sourceTabs >> text:Raindrop")
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:77881234") })

	app.Press("id:originalLinkCard")
	app.WaitUntil(3*time.Second, func() bool {
		for _, u := range app.OpenedURLs {
			if u == "https://nsh.dev/docs/design-guides" {
				return true
			}
		}
		return false
	})
}

func TestCopyLinkWritesClipboard(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:sourceTabs >> text:Raindrop")
	waitText(t, app, "Designing Interfaces That Feel Native")
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:77881234") })

	app.Press("role:button 复制链接")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Clipboard == "https://nsh.dev/docs/design-guides"
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已复制链接：https://nsh.dev/docs/design-guides")
	})
}

func TestCmdKFocusesSearch(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:chipTabs >> text:全部")
	app.Key("mod+k")
	for _, r := range "SQLite" {
		app.Key(string(r))
	}
	waitText(t, app, "SQLite 成为个人知识库引擎")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:在京都拍的清晨照片")
	})
	if app.Exists("text:已星标") {
		t.Fatal("s key toggled star instead of typing into search")
	}
}

func TestDetailShowsRaindropCoverImage(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:sourceTabs >> text:Raindrop")
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:77881234") })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
}

func TestScreenshotDetailCover(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:sourceTabs >> text:Raindrop")
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:77881234") })
	app.Settle()
	app.Screenshot("desktop-detail-cover")
}

func TestRSSPollHelpers(t *testing.T) {
	now := time.Unix(1700000000, 0)
	if rssPollDue(now, 0, now) {
		t.Fatal("interval 0 must never be due")
	}
	if rssPollDue(now, -5, now.Add(time.Hour)) {
		t.Fatal("negative interval must never be due")
	}
	if !rssPollDue(time.Time{}, 30, now) {
		t.Fatal("never synced must be due")
	}
	if rssPollDue(now.Add(-29*time.Minute), 30, now) {
		t.Fatal("not yet due at 29m")
	}
	if !rssPollDue(now.Add(-30*time.Minute), 30, now) {
		t.Fatal("due at exactly 30m")
	}
	if got, err := parsePollInterval(""); err != nil || got != 0 {
		t.Fatalf("empty = %d/%v", got, err)
	}
	if got, err := parsePollInterval("15"); err != nil || got != 15 {
		t.Fatalf("15 = %d/%v", got, err)
	}
	if _, err := parsePollInterval("-5"); err == nil {
		t.Fatal("negative accepted")
	}
	if _, err := parsePollInterval("abc"); err == nil {
		t.Fatal("non-numeric accepted")
	}
	if got, err := parsePollInterval("10080"); err != nil || got != 10080 {
		t.Fatalf("10080 = %d/%v", got, err)
	}
	if _, err := parsePollInterval("10081"); err == nil {
		t.Fatal("interval above 10080 accepted")
	}
}

func TestRSSIntervalSavePersists(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	app.Type("id:rssInterval", "15")
	app.Press("id:saveRSSInterval")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 定时轮询已设为每 15 分钟。")
	})
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.RSSPollIntervalMinutes == 15
	})
}

func TestScreenshotSyncBusy(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	var entered atomic.Bool
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		entered.Store(true)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		w.Header().Set("ETag", `"busy1"`)
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Busy Feed</title></channel></rss>`)
	}))
	defer srv.Close()

	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "Busy Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists(`text:"正在轮询 RSS"`) })
	app.Settle()
	app.Screenshot("desktop-rss-syncing")
	unblock()
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "同步 RSS（本地轮询）") })
	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool { return requests.Load() >= 2 })
}

func TestMobileSyncTabBusyLabel(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	var entered atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Store(true)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		w.Header().Set("ETag", `"busy1"`)
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Busy Feed</title></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "Busy Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:mobileSyncTab")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:同步中") })
	unblock()
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == srv.URL {
				return f.ETag == `"busy1"`
			}
		}
		return false
	})
}

func TestScreenshotSettings(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Screenshot("desktop-settings")
}

func TestScreenshotMobileSettings(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Screenshot("mobile-settings")
}

func TestScreenshotDesktop(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.Screenshot("desktop-home")
}

func TestScreenshotMobile(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Screenshot("mobile-home")
}

func TestMobileListToDetailAndBack(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")

	app.Press("text:GitHub Trending: 本周热门的 Go 与 Rust 桌面项目")
	waitText(t, app, "收藏时间（来源侧）")

	app.Press("role:button 返回")
	waitText(t, app, "收件箱")
}

func TestTelegramHistoryMessagesFilteringAndRawCount(t *testing.T) {
	slice := &tg.MessagesMessagesSlice{Count: 3, Messages: []tg.MessageClass{
		&tg.Message{ID: 3, Message: "c"},
		&tg.MessageService{ID: 2},
		&tg.Message{ID: 1, Message: "a"},
	}}
	msgs, raw, minID := telegramHistoryMessages(slice)
	if raw != 3 || len(msgs) != 2 || msgs[0].ID != 3 || msgs[1].ID != 1 || minID != 1 {
		t.Fatalf("slice: raw=%d minID=%d msgs=%v", raw, minID, msgs)
	}

	channel := &tg.MessagesChannelMessages{Count: 2, Messages: []tg.MessageClass{
		&tg.MessageService{ID: 3},
		&tg.Message{ID: 4, Message: "b"},
	}}
	msgs, raw, minID = telegramHistoryMessages(channel)
	if raw != 2 || len(msgs) != 1 || msgs[0].ID != 4 || minID != 3 {
		t.Fatalf("channel: raw=%d minID=%d msgs=%v, want minID from service message", raw, minID, msgs)
	}

	plain := &tg.MessagesMessages{Messages: []tg.MessageClass{
		&tg.Message{ID: 7, Message: "x"},
	}}
	msgs, raw, minID = telegramHistoryMessages(plain)
	if raw != 1 || len(msgs) != 1 || msgs[0].ID != 7 || minID != 7 {
		t.Fatalf("plain: raw=%d minID=%d msgs=%v", raw, minID, msgs)
	}
}

func TestTelegramSeedZeroPartialResync(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	var mu sync.Mutex
	var watermarks []int
	calls := 0
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		watermarks = append(watermarks, watermark)
		items := []model.Item{{
			Source: model.SourceTelegram, ExternalID: "77", Kind: model.KindText,
			Title: "种子条目七十七", Body: "seed zero body", Unread: true,
			SavedAt: time.Unix(1699000000, 0), SyncedAt: time.Unix(1700000000, 0),
		}}
		if calls == 1 {
			return items, watermark, errors.New("boom partial")
		}
		return items, 77, nil
	}
	defer func() { telegramLiveFetch = orig }()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{
			secretTelegramAPIHash:    "hash-secret",
			secretTelegramSessionKey: base64.StdEncoding.EncodeToString(key),
		}),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})

	storage, err := sources.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.StoreSession(context.Background(), []byte("fake-session")); err != nil {
		t.Fatal(err)
	}

	app.Press("id:closeSettings")
	app.Press("id:settingsButton")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步失败：boom partial（已保留本次拉到的 1 条，下次同步会补齐剩余）")
	})
	mu.Lock()
	gotMarks := append([]int(nil), watermarks...)
	mu.Unlock()
	if len(gotMarks) != 1 || gotMarks[0] != 0 {
		t.Fatalf("first sync watermarks = %v, want [0]", gotMarks)
	}
	seeded, err := loadSettings(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !seeded.TelegramSyncSeeded || seeded.TelegramSyncCursor != 0 {
		t.Fatalf("persisted seed after partial sync = %+v, want seeded cursor 0", seeded)
	}

	app.Press("id:closeSettings")
	app.Press("text:导入 Telegram 导出")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 1 条，新增 0 条。")
	})
	waitText(t, app, "种子条目七十七")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(filepath.Join(dataDir, "settings.json"))
		return err == nil && s.TelegramSyncCursor == 77 && s.TelegramSyncSeeded
	})
	mu.Lock()
	gotMarks = append([]int(nil), watermarks...)
	mu.Unlock()
	if len(gotMarks) != 2 || gotMarks[0] != 0 || gotMarks[1] != 0 {
		t.Fatalf("watermarks = %v, want [0 0] (seeded 0 reused, not newest id)", gotMarks)
	}
}

func TestTelegramSeedFailureFreesLane(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	var mu sync.Mutex
	calls := 0
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return []model.Item{{
			Source: model.SourceTelegram, ExternalID: "88", Kind: model.KindText,
			Title: "种子失败后条目", Body: "seed failure body", Unread: true,
			SavedAt: time.Unix(1699000000, 0), SyncedAt: time.Unix(1700000000, 0),
		}}, 88, nil
	}
	defer func() { telegramLiveFetch = orig }()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(filepath.Join(dataDir, "settings.json"), 0o755)
		if storage, err := sources.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key); err == nil {
			_ = storage.StoreSession(context.Background(), []byte("fake-session"))
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{
			secretTelegramAPIHash:    "hash-secret",
			secretTelegramSessionKey: base64.StdEncoding.EncodeToString(key),
		}),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步失败：保存同步游标失败：read " + settingsPath + ": is a directory")
	})
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 0 {
		t.Fatalf("fetch calls after seed failure = %d, want 0", gotCalls)
	}

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:api_id 已生效，但持久化失败：read " + settingsPath + ": is a directory")
	})
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramLogout") })

	if err := os.RemoveAll(settingsPath); err != nil {
		t.Fatal(err)
	}
	app.Press("id:closeSettings")
	app.Press("text:导入 Telegram 导出")
	app.WaitUntil(3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls >= 1
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 1 条，新增 1 条。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.TelegramSyncCursor == 88 && s.TelegramSyncSeeded
	})
}

func TestTelegramCursorPersistFailureKeepsAuthorized(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	var mu sync.Mutex
	var watermarks []int
	calls := 0
	var dataDir string
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		watermarks = append(watermarks, watermark)
		if calls == 1 && dataDir != "" {
			p := filepath.Join(dataDir, "settings.json")
			_ = os.Remove(p)
			_ = os.Mkdir(p, 0o755)
		}
		return []model.Item{{
			Source: model.SourceTelegram, ExternalID: "77", Kind: model.KindText,
			Title: "游标持久化条目", Body: "cursor persist body", Unread: true,
			SavedAt: time.Unix(1699000000, 0), SyncedAt: time.Unix(1700000000, 0),
		}}, 77, nil
	}
	defer func() { telegramLiveFetch = orig }()

	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{
			secretTelegramAPIHash:    "hash-secret",
			secretTelegramSessionKey: base64.StdEncoding.EncodeToString(key),
		}),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})

	storage, err := sources.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.StoreSession(context.Background(), []byte("fake-session")); err != nil {
		t.Fatal(err)
	}

	app.Press("id:closeSettings")
	app.Press("id:settingsButton")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 1 条，新增 1 条，但同步游标未持久化：read " + settingsPath + ": is a directory（下次同步会重新补齐）。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。")
	})
	mu.Lock()
	gotMarks := append([]int(nil), watermarks...)
	mu.Unlock()
	if len(gotMarks) != 1 || gotMarks[0] != 0 {
		t.Fatalf("first sync watermarks = %v, want [0]", gotMarks)
	}

	app.Press("id:closeSettings")
	app.Press("text:导入 Telegram 导出")
	app.WaitUntil(3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls >= 2
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 1 条，新增 0 条，但同步游标未持久化：read " + settingsPath + ": is a directory（下次同步会重新补齐）。")
	})
	mu.Lock()
	gotMarks = append([]int(nil), watermarks...)
	mu.Unlock()
	if len(gotMarks) != 2 || gotMarks[0] != 0 || gotMarks[1] != 0 {
		t.Fatalf("watermarks = %v, want [0 0] (old cursor kept after persist failure)", gotMarks)
	}
}

func TestTelegramBadSessionKeyShowsLoginForm(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{
			secretTelegramAPIHash:    "hash-secret",
			secretTelegramSessionKey: base64.StdEncoding.EncodeToString([]byte("hello")),
		}),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	if err := os.WriteFile(filepath.Join(dataDir, "telegram.session"), []byte("not-encrypted-session"), 0o600); err != nil {
		t.Fatal(err)
	}

	app.Press("id:settingsButton")
	waitText(t, app, "Telegram 账号")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:api 凭据已保存。填手机号开始登录，验证码会发到你的 Telegram。")
	})
	if app.Exists("id:telegramLogout") {
		t.Fatal("bad session key must not count as saved session (logout shown)")
	}
	if !app.Exists("id:telegramLoginBtn") {
		t.Fatal("login form should be visible with bad session key")
	}
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(filepath.Join(dataDir, "settings.json"))
		return err == nil && s.TelegramAPIID == 123456
	})
}

func feedURLPresent(feeds []feedSettings, url string) bool {
	for _, f := range feeds {
		if f.URL == url {
			return true
		}
	}
	return false
}

func TestRSSSeededEmptyFeedsStayEmpty(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.FeedsSeeded && len(s.Feeds) == 0
	})
	app.Press("id:settingsButton")
	waitText(t, app, "还没有订阅")
	s, err := loadSettings(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !s.FeedsSeeded || len(s.Feeds) != 0 {
		t.Fatalf("seeded empty feeds after start = %+v, want empty and seeded", s)
	}
}

func TestRSSSeedlessFeedsMergeDefaults(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds: []feedSettings{{URL: "https://example.com/custom.xml", Title: "Custom"}},
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.FeedsSeeded && len(s.Feeds) == 3 &&
			feedURLPresent(s.Feeds, "https://example.com/custom.xml") &&
			feedURLPresent(s.Feeds, "https://hnrss.org/frontpage") &&
			feedURLPresent(s.Feeds, "https://github.com/nsgo-dev/nsgo/releases.atom")
	})
	app.Press("id:settingsButton")
	waitText(t, app, "3 个订阅")
}

func TestRSSFeedInvalidAndDuplicateFeedback(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.FeedsSeeded && len(s.Feeds) == 2
	})

	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	waitText(t, app, "2 个订阅")

	app.Type("id:newFeedURL", "ftp://example.com/x")
	app.Press("id:addFeedBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 订阅无效：请输入 http/https 订阅地址。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && len(s.Feeds) == 2
	})

	app.Clear("id:newFeedURL")
	app.Type("id:newFeedURL", "https://hnrss.org/frontpage")
	app.Press("id:addFeedBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已订阅过：https://hnrss.org/frontpage")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && len(s.Feeds) == 2
	})
}

func TestRSSFeedURLFocusGuardsShortcuts(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if app.Exists("text:已星标") {
		t.Fatal("selected demo item unexpectedly starred before typing")
	}
	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	app.Type("id:newFeedURL", "https://example.com/sjk-feed.xml")
	if got := app.Find("id:newFeedURL").Text; got != "https://example.com/sjk-feed.xml" {
		t.Fatalf("newFeedURL text = %q, want typed URL", got)
	}
	if app.Exists("text:已星标") {
		t.Fatal("typing s/j/k into focused feed URL starred the selected item")
	}
}

func TestRSSFeedAddAndDelete(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.FeedsSeeded && len(s.Feeds) == 2 &&
			feedURLPresent(s.Feeds, "https://hnrss.org/frontpage") &&
			feedURLPresent(s.Feeds, "https://github.com/nsgo-dev/nsgo/releases.atom")
	})

	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	waitText(t, app, "2 个订阅")

	app.Type("id:newFeedURL", "https://example.com/feed.xml")
	app.Type("id:newFeedTitle", "Example Feed")
	app.Press("id:addFeedBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:3 个订阅") && app.Exists("text:https://example.com/feed.xml")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && feedURLPresent(s.Feeds, "https://example.com/feed.xml")
	})

	app.Press("id:deleteFeed-2")
	app.WaitUntil(3*time.Second, func() bool {
		return !app.Exists("text:Example Feed") && app.Exists("text:2 个订阅")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && !feedURLPresent(s.Feeds, "https://example.com/feed.xml")
	})
}

func TestRSSEtagPersistedAcrossSyncs(t *testing.T) {
	const lastModified = "Mon, 15 Dec 2026 08:00:00 GMT"
	var mu sync.Mutex
	var seenETags []string
	var seenLastModified []string
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		et := r.Header.Get("If-None-Match")
		lm := r.Header.Get("If-Modified-Since")
		mu.Lock()
		seenETags = append(seenETags, et)
		seenLastModified = append(seenLastModified, lm)
		mu.Unlock()
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if et == `"v1"` || lm == lastModified {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", lastModified)
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>ETag Feed</title><item><title>ETag Item One</title><link>https://example.com/etag-one</link><guid>etag-one</guid><pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate><description>etag body</description></item></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "ETag Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("text:同步 RSS（本地轮询）")
	waitText(t, app, "ETag Item One")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == srv.URL {
				return f.ETag == `"v1"` && f.LastModified == lastModified
			}
		}
		return false
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 1 条，新增 1 条（无新内容时为 0）。")
	})
	mu.Lock()
	firstCount := len(seenETags)
	mu.Unlock()
	if firstCount != 1 {
		t.Fatalf("server requests after first sync = %d, want 1", firstCount)
	}

	app.Press("text:同步 RSS（本地轮询）")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(seenETags) >= 2 && seenETags[1] == `"v1"` && seenLastModified[1] == lastModified
	})

	fail.Store(true)
	app.Press("text:同步 RSS（本地轮询）")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询失败：rss " + srv.URL + ": 500 Internal Server Error")
	})
	s, err := loadSettings(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range s.Feeds {
		if f.URL == srv.URL && (f.ETag != `"v1"` || f.LastModified != lastModified) {
			t.Fatalf("validators after failed sync = %+v, want etag v1 and last_modified %q retained", f, lastModified)
		}
	}
}

func TestRSSAutoLaunchSuppressesQuietCompletion(t *testing.T) {
	const lastModified = "Mon, 15 Dec 2026 08:00:00 GMT"
	var requested atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested.Store(true)
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", lastModified)
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Auto Feed</title></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "Auto Feed", ETag: `"v0"`}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	autoRSSOnLaunch = true
	defer func() { autoRSSOnLaunch = false }()
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool { return requested.Load() })
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == srv.URL {
				return f.ETag == `"v1"` && f.LastModified == lastModified
			}
		}
		return false
	})
	app.Settle()
	if !app.Exists("text:就绪：本机数据，未连接任何来源时显示演示条目。") {
		t.Fatal("auto launch quiet completion replaced the initial status")
	}
	if app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。") || app.Exists("text:正在轮询 RSS…") {
		t.Fatal("auto launch showed polling/completion status for a quiet sync")
	}
}

func TestRSSAutoPartialFailureAlerts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Auto Partial</title></channel></rss>`)
	}))
	defer srv.Close()

	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds: []feedSettings{
				{URL: srv.URL, Title: "Auto Partial"},
				{URL: srv.URL + "/bad", Title: "Bad Feed"},
			},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	autoRSSOnLaunch = true
	defer func() { autoRSSOnLaunch = false }()
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。 其中 1 个订阅失败。")
	})
}

func TestRSSPartialFailureStillImportsGoodFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Mon, 15 Dec 2026 08:00:00 GMT")
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Partial Feed</title><item><title>Partial Good Item</title><link>https://example.com/partial-good</link><guid>partial-good</guid><pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate><description>partial body</description></item></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds: []feedSettings{
				{URL: srv.URL, Title: "Partial Feed"},
				{URL: srv.URL + "/bad", Title: "Bad Feed"},
			},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("text:同步 RSS（本地轮询）")
	waitText(t, app, "Partial Good Item")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 1 条，新增 1 条（无新内容时为 0）。 其中 1 个订阅失败。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == srv.URL {
				return f.ETag == `"v1"`
			}
		}
		return false
	})
}

func TestRSSDeleteDuringFetchDoesNotResurrect(t *testing.T) {
	var entered atomic.Bool
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGate := func() { releaseOnce.Do(func() { close(release) }) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered.Store(true)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Mon, 15 Dec 2026 08:00:00 GMT")
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Gated Feed</title><item><title>Delete During Fetch Item</title><link>https://example.com/delete-during-fetch</link><guid>delete-during-fetch</guid><pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate><description>gated body</description></item></channel></rss>`)
	}))
	defer srv.Close()
	defer releaseGate()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "seed-1", Kind: model.KindText,
				Title: "既存条目", Body: "x", Unread: true,
			}})
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "Gated Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("text:同步 RSS（本地轮询）")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })

	app.Press("id:settingsButton")
	waitText(t, app, "Gated Feed")
	app.Press("id:deleteFeed-0")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && !feedURLPresent(s.Feeds, srv.URL)
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已删除订阅：" + srv.URL)
	})

	releaseGate()
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 1 条，新增 1 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && !feedURLPresent(s.Feeds, srv.URL)
	})
}

func TestRSSOPMLImportViaPicker(t *testing.T) {
	opmlPath := filepath.Join(t.TempDir(), "subs.opml")
	opml := `<?xml version="1.0" encoding="UTF-8"?><opml version="1.0"><head><title>subs</title></head><body><outline text="One" type="rss" xmlUrl="https://example.com/one.xml" htmlUrl="https://example.com/one.xml"/><outline text="Group"><outline text="Two" type="rss" xmlUrl="https://example.com/two.xml" htmlUrl="https://example.com/two.xml"/></outline></body></opml>`
	if err := os.WriteFile(opmlPath, []byte(opml), 0o600); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.PickFiles = func(r nsgotest.FilePick) []core.File {
		return []core.File{{Path: opmlPath}}
	}
	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	app.Press("id:importOPML")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:https://example.com/one.xml") && app.Exists("text:https://example.com/two.xml")
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:OPML 导入完成：新增 2 条，重复跳过 0 条，无效 0 条。")
	})
}

func TestRSSOPMLImportTemporaryDuplicatesAndInvalid(t *testing.T) {
	opmlPath := filepath.Join(t.TempDir(), "subs-temp.opml")
	opml := `<?xml version="1.0" encoding="UTF-8"?><opml version="1.0"><head><title>subs</title></head><body><outline text="One" type="rss" xmlUrl="https://example.com/one.xml"/><outline text="One Again" type="rss" xmlUrl="https://example.com/one.xml"/><outline text="Hacker News" type="rss" xmlUrl="https://hnrss.org/frontpage"/><outline text="Bad" type="rss" xmlUrl="feed://example.com/bad.xml"/><outline text="  Padded  " type="rss" xmlUrl="  https://example.com/padded.xml  "/><outline text="Group"><outline text="Two" type="rss" xmlUrl="https://example.com/two.xml"/></outline></body></opml>`
	if err := os.WriteFile(opmlPath, []byte(opml), 0o600); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.PickFiles = func(r nsgotest.FilePick) []core.File {
		return []core.File{{Path: opmlPath, Temporary: true}}
	}
	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	app.Press("id:importOPML")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:OPML 导入完成：新增 3 条，重复跳过 2 条，无效 1 条。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:https://example.com/one.xml") && app.Exists("text:https://example.com/two.xml") && hasExactText(app, "Padded") && app.Exists("text:https://example.com/padded.xml") && app.Exists("text:5 个订阅")
	})
}

func TestRSSOPMLExportViaSaver(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "collect-subscriptions.opml")
	var mu sync.Mutex
	var captured []byte
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.SaveFile = func(r nsgotest.FileSave) string {
		mu.Lock()
		captured = append([]byte(nil), r.Data...)
		mu.Unlock()
		return outPath
	}
	app.Press("id:settingsButton")
	waitText(t, app, "RSS 订阅")
	app.Press("id:exportOPML")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:OPML 已导出：" + outPath)
	})
	mu.Lock()
	data := append([]byte(nil), captured...)
	mu.Unlock()
	if len(data) == 0 {
		t.Fatal("saver captured no OPML data")
	}
	if strings.Contains(string(data), "htmlUrl") {
		t.Fatalf("exported OPML contains htmlUrl: %s", data)
	}
	feeds, err := sources.ParseOPML(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []sources.Feed{
		{URL: "https://hnrss.org/frontpage", Title: "Hacker News"},
		{URL: "https://github.com/nsgo-dev/nsgo/releases.atom", Title: "NSGo Releases"},
	}
	if len(feeds) != len(want) {
		t.Fatalf("exported feeds = %+v, want %+v", feeds, want)
	}
	for i := range want {
		if feeds[i].URL != want[i].URL || feeds[i].Title != want[i].Title {
			t.Fatalf("exported feed %d = %+v, want %+v", i, feeds[i], want[i])
		}
	}
}

func TestDetailPreviewRefreshesOnSelectionChange(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRaindrop, ExternalID: "img-a", Kind: model.KindImage,
					Title: "图片条目甲", Body: "a", URL: "https://example.com/a",
					Media:  []model.Media{{URL: "https://example.com/a.jpg", MIME: "image/jpeg", Width: 100, Height: 100}},
					Unread: true, SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				},
				{
					Source: model.SourceRaindrop, ExternalID: "vid-b", Kind: model.KindVideo,
					Title: "视频条目乙", Body: "b", URL: "https://example.com/b",
					Media:  []model.Media{{URL: "https://example.com/b.mp4", MIME: "video/mp4", Width: 640, Height: 360}},
					Unread: true, SavedAt: time.Unix(1700000000, 0), SyncedAt: time.Unix(1700000000, 0),
				},
			})
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "统一收藏箱")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemVideo") })
	if app.Exists("id:itemImage") {
		t.Fatal("stale image preview remained after selecting video item")
	}
}

type telegramThumbStub func(ctx context.Context, apiID int, apiHash string, storage *sources.EncryptedSessionStorage, msgID int) ([]byte, error)

func startTelegramThumbApp(t *testing.T, extID string, stub telegramThumbStub) (*nsgotest.App, string) {
	t.Helper()
	origThumb := telegramThumbFetch
	telegramThumbFetch = stub
	t.Cleanup(func() { telegramThumbFetch = origThumb })
	origLive := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		return nil, watermark, nil
	}
	t.Cleanup(func() { telegramLiveFetch = origLive })

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	items := []model.Item{
		{
			Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
			Title: "头条目", Body: "x", URL: "https://example.com/head",
			Unread: true, SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
		},
		{
			Source: model.SourceTelegram, ExternalID: extID, Kind: model.KindImage,
			Title: "TG 图片条目", Body: "tg body", Unread: true,
			SavedAt: time.Unix(1700000000, 0), SyncedAt: time.Unix(1700000000, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
		},
	}
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert(items)
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 123456, FeedsSeeded: true})
		if storage, err := sources.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key); err == nil {
			_ = storage.StoreSession(context.Background(), []byte("fake-session"))
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{
			secretTelegramAPIHash:    "hash-secret",
			secretTelegramSessionKey: base64.StdEncoding.EncodeToString(key),
		}),
	)
	waitText(t, app, "统一收藏箱")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	app.Press("id:chipTabs >> text:全部")
	return app, dataDir
}

func storedMediaLocalPath(dataDir, extID string) string {
	st, err := store.Open(filepath.Join(dataDir, "items.json"))
	if err != nil {
		return ""
	}
	for _, it := range st.Items() {
		if it.Source == model.SourceTelegram && it.ExternalID == extID && len(it.Media) > 0 {
			return it.Media[0].LocalPath
		}
	}
	return ""
}

func mediaDirFiles(dataDir string) []string {
	entries, err := os.ReadDir(filepath.Join(dataDir, "media"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestTelegramThumbDownloadSuccess(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3}
	var calls atomic.Int32
	app, dataDir := startTelegramThumbApp(t, "101", func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return png, nil
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "101") != "" })
	gotPath := storedMediaLocalPath(dataDir, "101")
	wantPath := filepath.Join(dataDir, "media", "telegram-101.jpg")
	if gotPath != wantPath {
		t.Fatalf("LocalPath = %q, want %q", gotPath, wantPath)
	}
	info, err := os.Stat(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("thumb file mode = %o, want 600", perm)
	}
	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(png) {
		t.Fatalf("thumb contents = %q, want PNG stub bytes", data)
	}
	if calls.Load() < 1 {
		t.Fatalf("stub calls = %d, want >=1", calls.Load())
	}
}

func TestTelegramThumbErrorSilentAndRetry(t *testing.T) {
	var calls atomic.Int32
	app, dataDir := startTelegramThumbApp(t, "102", func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return nil, errors.New("stub boom")
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return calls.Load() >= 1 })
	deadline := time.Now().Add(3 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		app.Settle()
		app.Key("j")
		app.Settle()
		time.Sleep(20 * time.Millisecond)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("stub calls after retry = %d, want 2", got)
	}
	app.Settle()
	if p := storedMediaLocalPath(dataDir, "102"); p != "" {
		t.Fatalf("LocalPath set despite stub error: %q", p)
	}
	if files := mediaDirFiles(dataDir); len(files) != 0 {
		t.Fatalf("media files written despite stub error: %v", files)
	}
}

func TestTelegramThumbEvilExternalIDNoEscape(t *testing.T) {
	var calls atomic.Int32
	app, dataDir := startTelegramThumbApp(t, "../evil", func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return []byte("png"), nil
	})
	app.Key("j")
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		app.Settle()
		time.Sleep(10 * time.Millisecond)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("stub calls for evil externalID = %d, want 0", got)
	}
	if p := storedMediaLocalPath(dataDir, "../evil"); p != "" {
		t.Fatalf("LocalPath set for evil externalID: %q", p)
	}
	if files := mediaDirFiles(dataDir); len(files) != 0 {
		t.Fatalf("media files written for evil externalID: %v", files)
	}
	var escaped []string
	_ = filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.Contains(info.Name(), "evil") {
			escaped = append(escaped, path)
		}
		return nil
	})
	if len(escaped) != 0 {
		t.Fatalf("files escaped media dir: %v", escaped)
	}
}

func TestTelegramThumbOversizeNoFile(t *testing.T) {
	var calls atomic.Int32
	app, dataDir := startTelegramThumbApp(t, "103", func(_ context.Context, _ int, _ string, _ *sources.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return make([]byte, (4<<20)+1), nil
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return calls.Load() >= 1 })
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		app.Settle()
		time.Sleep(10 * time.Millisecond)
	}
	if p := storedMediaLocalPath(dataDir, "103"); p != "" {
		t.Fatalf("LocalPath set for oversize thumb: %q", p)
	}
	if files := mediaDirFiles(dataDir); len(files) != 0 {
		t.Fatalf("oversize thumb file written: %v", files)
	}
}
