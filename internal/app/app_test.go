package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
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

	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/model"
	"collect/internal/sources/rss"
	telegramsrc "collect/internal/sources/telegram"
	xsource "collect/internal/sources/x"
	"collect/internal/store"
	"collect/internal/ui/kit"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		autoRSSOnLaunch = false
		autoYouTubeSyncOnLaunch = false
		autoStateSyncOnLaunch = false
		fetchRSSArticle = func(context.Context, string) (rss.ExtractedArticle, error) {
			return rss.ExtractedArticle{}, errors.New("rss article fetch disabled in tests")
		}
		os.Setenv("RAINDROP_TOKEN", "")
		os.Setenv("COLLECT_TELEGRAM_EXPORT", "")
		os.Setenv("COLLECT_YOUTUBE_CLIENT_ID", "")
		os.Setenv("COLLECT_YOUTUBE_CLIENT_SECRET", "")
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

func syncBusy(app *nsgotest.App, statusID string) bool {
	id := "id:" + statusID
	return app.Exists(id) && app.Find(id).Text == "同步中…"
}

func waitStoredItem(t *testing.T, app *nsgotest.App, dataDir, key string, ok func(model.Item) bool) model.Item {
	t.Helper()
	var got model.Item
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		for _, it := range st.Items() {
			if it.Key() == key {
				it = st.WithContent(it)
				if ok(it) {
					got = it
					return true
				}
				return false
			}
		}
		return false
	})
	return got
}

func openSettingsPane(t *testing.T, app *nsgotest.App, pane string) {
	t.Helper()
	app.Press("id:settingsButton")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:settingsTab-" + pane) })
	app.Press("id:settingsTab-" + pane)
	switch pane {
	case "telegram":
		waitText(t, app, "Telegram 账号")
	case "rss":
		waitText(t, app, "定时轮询")
	case "update":
		waitText(t, app, "当前版本")
	default:
		waitText(t, app, "Raindrop Test token")
	}
}

func TestDesktopListSelectAndStar(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if app.Exists("id:sourceTabs") {
		t.Fatal("desktop list should not show source filter tabs")
	}
	if app.Exists("text:来源（点按筛选）") {
		t.Fatal("sidebar source filters should be removed")
	}
	if app.Exists("text:已归档") {
		t.Fatal("archive view should be removed")
	}
	if got := app.Find("id:desktopUpdatedAt").Text; got != "更新于 09:30" {
		t.Fatalf("desktop updated pill = %q, want 更新于 09:30", got)
	}

	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "要点：协议层不变，变的是客户端——统一的时间线、原文抽取、离线全文。")
	if len(app.Query("role:button 归档")) != 0 {
		t.Fatal("detail archive button should be removed")
	}
	if !app.Exists("id:deleteItem") {
		t.Fatal("detail delete button missing")
	}

	app.Press("id:starToggle")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:已星标") })
}

func TestDesktopListTabCountsAndGroupCounts(t *testing.T) {
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRaindrop, ExternalID: "unread-a", Kind: model.KindLink,
					Title: "未读甲", Body: "a", URL: "https://example.com/a", Unread: true,
					SavedAt: base, SyncedAt: base,
				},
				{
					Source: model.SourceRaindrop, ExternalID: "unread-star", Kind: model.KindLink,
					Title: "未读星标乙", Body: "b", URL: "https://example.com/b", Unread: true, Starred: true,
					SavedAt: base.Add(-time.Hour), SyncedAt: base,
				},
				{
					Source: model.SourceRaindrop, ExternalID: "read-star", Kind: model.KindLink,
					Title: "已读星标丙", Body: "c", URL: "https://example.com/c", Starred: true,
					SavedAt: base.Add(-26 * time.Hour), SyncedAt: base,
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("id:chipCount-unread") &&
			app.Find("id:chipCount-unread").Text == "2" &&
			app.Find("id:chipCount-star").Text == "2" &&
			app.Find("id:chipCount-all").Text == "3"
	})
	if !hasExactText(app, "2 条") {
		t.Fatal("today group count should show 2 条")
	}
	app.Press("id:chipTabs >> text:全部条目")
	waitText(t, app, "已读星标丙")
	app.WaitUntil(3*time.Second, func() bool { return hasExactText(app, "1 条") })
}

func TestDesktopDetailChromeIsClean(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "要点：协议层不变，变的是客户端——统一的时间线、原文抽取、离线全文。")

	if app.Exists("id:originalLinkCard") {
		t.Fatal("desktop detail should not repeat the open-original action in a link card")
	}
	if app.Exists("text:来源信息") || app.Exists("text:收藏时间（来源侧）") {
		t.Fatal("desktop detail should not show the provenance block")
	}
	if len(app.Query("role:button 复制链接")) != 0 {
		t.Fatal("desktop detail should not show the copy-link action")
	}
	if !app.Exists("id:openOriginal") || !app.Exists("id:starToggle") || !app.Exists("id:deleteItem") {
		t.Fatal("desktop detail toolbar should keep open-original, star and delete")
	}
	del := app.Find("id:deleteItem").Frame
	star := app.Find("id:starToggle").Frame
	if del.Size.Width != 30 || del.Size.Height != 30 {
		t.Fatalf("delete button = %vx%v, want 30x30 outline button", del.Size.Width, del.Size.Height)
	}
	if del.Origin.X < star.Origin.X+star.Size.Width || del.Origin.X > star.Origin.X+star.Size.Width+24 {
		t.Fatalf("delete button x = %v, want grouped after star (star ends at %v)", del.Origin.X, star.Origin.X+star.Size.Width)
	}
	if app.Exists("text:本地存储") || app.Exists("text:本地存储 · 无后端") {
		t.Fatal("sidebar footer should be removed")
	}
	app.WaitUntil(3*time.Second, func() bool { return len(app.Query("id:listThumb")) > 0 })
}

func TestMobileListShowsInlineThumbnail(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRaindrop, ExternalID: "thumb-1", Kind: model.KindLink,
				Title: "移动端缩略图条目", Body: "summary", URL: "https://example.com/thumb", Unread: true,
				Media:   []model.Media{{URL: "https://example.com/thumb.jpg", MIME: "image/jpeg", Width: 800, Height: 400}},
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
			}})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:listThumb") })
}

func TestDesktopSearch(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:chipTabs >> text:全部")
	app.Type("id:search", "Linkwarden")
	waitText(t, app, "Linkwarden vs Raindrop：自托管书签管理器的取舍清单")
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

func TestSettingsTabNavigation(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	if app.Exists("id:telegramApiID") {
		t.Fatal("telegram fields should not mount while viewing raindrop")
	}
	app.Press("id:settingsTab-telegram")
	waitText(t, app, "Telegram 账号")
	if app.Exists("id:raindropToken") {
		t.Fatal("raindrop pane should unmount after switching to telegram")
	}
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	if app.Exists("id:telegramApiID") {
		t.Fatal("telegram pane should unmount after switching to rss")
	}
	app.Press("id:closeSettings")
	app.Press("id:settingsButton")
	waitText(t, app, "定时轮询")
}

func TestSettingsMobileOverviewAndDetail(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	if app.Exists("id:raindropToken") {
		t.Fatal("mobile settings should open on the overview, not a detail pane")
	}
	app.Press("id:settingsTab-telegram")
	waitText(t, app, "Telegram 账号")
	if !app.Exists("id:settingsBack") {
		t.Fatal("mobile detail should offer back navigation")
	}
	app.Press("id:settingsBack")
	waitText(t, app, "设置")
	app.Press("id:closeSettings")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	if app.Exists("id:telegramApiID") {
		t.Fatal("reopening settings on mobile should return to the overview")
	}
}

func TestSettingsSaveTokenStaysInline(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Type("id:raindropToken", "inline-token")
	app.Press("id:saveToken")
	app.WaitUntil(3*time.Second, func() bool {
		for _, v := range app.Secrets.Items() {
			if v == "inline-token" {
				return true
			}
		}
		return false
	})
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
	})
	if !app.Exists("id:raindropToken") {
		t.Fatal("settings dialog closed after saving token")
	}
	if !app.Exists("id:clearToken") {
		t.Fatal("clear token button missing after inline save")
	}
	if app.Enabled("id:saveToken") {
		t.Fatal("save token should disable after a successful save clears the draft")
	}
}

func TestTelegramCredsCollapseAndEdit(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "telegram")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:editTelegramCreds") })
	if app.Exists("id:telegramApiID") {
		t.Fatal("saved credentials should collapse into a summary row")
	}
	if !app.Exists("text:API 凭据已保存") {
		t.Fatal("saved credentials summary missing")
	}
	app.Press("id:editTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramApiID") })
	if app.Exists("text:API 凭据已保存") {
		t.Fatal("credential summary should hide while editing")
	}
}

func TestSettingsRaindropDirtyState(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"raindrop_token": "seeded-token"}),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "raindrop")
	waitText(t, app, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
	app.Type("id:raindropToken", "replacement-token")
	waitText(t, app, "待保存")
	waitText(t, app, "已修改 · 点击保存后替换钥匙串中的 token")
	app.Clear("id:raindropToken")
	waitText(t, app, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
	waitText(t, app, "已保存")
}

func TestSettingsFeedbackScopedByPane(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "telegram")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})
	if !app.Exists("id:settingsMessage") {
		t.Fatal("telegram feedback banner missing on telegram pane")
	}
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	if app.Exists("id:settingsMessage") {
		t.Fatal("telegram feedback leaked into the rss pane")
	}
	app.Type("id:newFeedURL", "ftp://example.com/x")
	app.Press("id:addFeedBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 订阅无效：请输入 http/https 订阅地址。")
	})
	if !app.Exists("id:rssFeedMsg") {
		t.Fatal("rss add feedback should render inline in the feed section")
	}
	app.Press("id:settingsTab-raindrop")
	waitText(t, app, "Raindrop Test token")
	if app.Exists("id:rssFeedMsg") {
		t.Fatal("rss inline feedback leaked into the raindrop pane")
	}
}

func TestSettingsRSSIntervalFeedbackInline(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "rss")
	app.Type("id:rssInterval", "-5")
	app.Press("id:saveRSSInterval")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 定时轮询保存失败：间隔必须是 0 或正整数分钟。")
	})
	if !app.Exists("id:rssIntervalMsg") {
		t.Fatal("interval validation should render inline under the interval card")
	}
	app.Clear("id:rssInterval")
	app.Type("id:rssInterval", "15")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:rssIntervalMsg") })
	app.Press("id:saveRSSInterval")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 定时轮询已设为每 15 分钟。")
	})
	if !app.Exists("id:rssIntervalMsg") || !app.Exists("text:每 15 分钟") {
		t.Fatal("saved interval should update inline message and status pill")
	}
}

func TestSettingsMobileFullScreenAndGeometry(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	dlg := app.Find("id:settingsDialog")
	if dlg.Frame.Size.Width != 390 || dlg.Frame.Size.Height != 844 {
		t.Fatalf("mobile settings dialog frame = %v, want full window 390x844", dlg.Frame.Size)
	}
	if c := dlg.Style.Corners; c.TopLeft > 0.1 || c.TopRight > 0.1 {
		t.Fatalf("mobile settings top corners = %+v, want square full-screen corners", c)
	}
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	if h := app.Find("id:saveRSSInterval").Frame.Size.Height; h != 44 {
		t.Fatalf("mobile button height = %v, want 44", h)
	}
	if h := app.Find("id:rssInterval").Frame.Size.Height; h != 44 {
		t.Fatalf("mobile input height = %v, want 44", h)
	}
	if !app.Exists("text:添加订阅") {
		t.Fatal("mobile add-subscription button should use the mobile copy")
	}
}

func TestSettingsDesktopGeometry(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	if h := app.Find("id:raindropToken").Frame.Size.Height; h != 32 {
		t.Fatalf("desktop input height = %v, want 32", h)
	}
	if h := app.Find("id:saveToken").Frame.Size.Height; h != 32 {
		t.Fatalf("desktop button height = %v, want 32", h)
	}
	if w := app.Find("id:settingsDialog").Frame.Size.Width; w != 820 {
		t.Fatalf("desktop settings width = %v, want 820", w)
	}
}

func TestSettingsTabKeyboardNavigation(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Focus("id:settingsTab-raindrop")
	app.Key("down")
	waitText(t, app, "Telegram 账号")
	app.Key("down")
	waitText(t, app, "未配置 OAuth 客户端")
	app.Key("down")
	waitText(t, app, "定时轮询")
	app.Key("down")
	waitText(t, app, "当前版本")
	app.Key("down")
	waitText(t, app, "Worker 地址")
	app.Key("up")
	waitText(t, app, "当前版本")
	app.Key("up")
	waitText(t, app, "定时轮询")
	app.Key("up")
	waitText(t, app, "未配置 OAuth 客户端")
	app.Key("up")
	waitText(t, app, "Telegram 账号")
	app.Key("home")
	waitText(t, app, "Raindrop Test token")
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
	waitText(t, app, "COLLECT")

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
	waitText(t, app, "COLLECT")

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
	waitText(t, app1, "COLLECT")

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
	waitText(t, app2, "COLLECT")
	app2.Press("id:settingsButton")
	waitText(t, app2, "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。")
}

func TestSettingsEnvTokenShown(t *testing.T) {
	t.Setenv("RAINDROP_TOKEN", "x")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")

	app.Press("id:settingsButton")
	waitText(t, app, "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。")
}

func TestSettingsDraftClearedOnClose(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")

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
	waitText(t, app, "COLLECT")

	app.Press("id:syncTelegramBtn")
	waitText(t, app, "RSS 死了很多年")
}

func TestSyncRaindropWithoutToken(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")

	app.Press("id:syncRaindropBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。")
	})
}

func TestSettingsSaveTelegramCreds(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")

	openSettingsPane(t, app, "telegram")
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
	waitText(t, app, "COLLECT")

	openSettingsPane(t, app, "telegram")
	if app.Exists("id:telegramLoginBtn") {
		t.Fatal("phone login step should stay hidden until api credentials are saved")
	}
	if !app.Exists("id:telegramApiID") {
		t.Fatal("credential fields should be the active first step")
	}
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramLoginBtn") })
	if app.Exists("id:telegramApiID") {
		t.Fatal("credential form should collapse after save")
	}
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
	waitText(t, app, "COLLECT")

	app.Press("text:在京都拍的清晨照片（自己发的图片消息）")
	waitText(t, app, "自己存到 Telegram 的图片原图。客户端同步策略：缩略图先行（约 100KB），点开看大图时再拉原图，避免手机流量浪费。")
}

func TestOpenOriginalButtonOpensURL(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("text:Designing Interfaces That Feel Native — Native Shell / NSGo 的设计原则摘录")
	waitText(t, app, "Clarity before personality；Tokens before values；State must be visible。摘录里最有用的一条：选组件前先写清「这块屏的主任务是什么」，不要从组件目录开始搭页面。")

	app.Press("id:openOriginal")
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
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("text:Designing Interfaces That Feel Native — Native Shell / NSGo 的设计原则摘录")
	waitText(t, app, "收藏时间（来源侧）")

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
	waitText(t, app, "COLLECT")
	app.Press("id:chipTabs >> text:全部")
	app.Key("mod+k")
	for _, r := range "Linkwarden" {
		app.Key(string(r))
	}
	waitText(t, app, "Linkwarden vs Raindrop：自托管书签管理器的取舍清单")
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
	waitText(t, app, "COLLECT")
	app.Press("text:Designing Interfaces That Feel Native — Native Shell / NSGo 的设计原则摘录")
	waitText(t, app, "Clarity before personality；Tokens before values；State must be visible。摘录里最有用的一条：选组件前先写清「这块屏的主任务是什么」，不要从组件目录开始搭页面。")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
}

func TestDesktopDetailPreviewPreservesAspectRatio(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceTelegram, ExternalID: "x-1", Kind: model.KindLink,
					Title: "AI 折腾哥 (@AIFinderLab) on X", Body: "别问这是什么，问就是不知道。",
					URL: "https://x.com/AIFinderLab/status/1", Author: "https://x.com/AIFinderLab",
					Media:  []model.Media{{URL: "https://pbs.twimg.com/card_img/a.jpg", MIME: "image/jpeg", Width: 400, Height: 400}},
					Unread: true, SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				},
				{
					Source: model.SourceRaindrop, ExternalID: "wide-1", Kind: model.KindImage,
					Title: "宽图预览", Body: "wide",
					Media:  []model.Media{{URL: "https://example.com/wide.jpg", MIME: "image/jpeg", Width: 800, Height: 400}},
					Unread: true, SavedAt: time.Unix(1700000000, 0), SyncedAt: time.Unix(1700000000, 0),
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })

	checkRatio := func(want float32) {
		t.Helper()
		f := app.Find("id:itemImage").Frame.Size
		if f.Height > 200 {
			t.Fatalf("preview height = %v, want capped at 200", f.Height)
		}
		got := float32(f.Width) / float32(f.Height)
		if got < want-0.02 || got > want+0.02 {
			t.Fatalf("preview frame = %vx%v (ratio %.3f), want ratio %.3f without cropping", f.Width, f.Height, got, want)
		}
	}
	checkRatio(1)
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool {
		v := app.Find("id:itemImage")
		return v != nil && v.Image.Source.URI == "https://example.com/wide.jpg"
	})
	checkRatio(2)
}

func TestScreenshotDetailCover(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("text:Designing Interfaces That Feel Native — Native Shell / NSGo 的设计原则摘录")
	waitText(t, app, "Clarity before personality；Tokens before values；State must be visible。摘录里最有用的一条：选组件前先写清「这块屏的主任务是什么」，不要从组件目录开始搭页面。")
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
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "rss")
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
	waitText(t, app, "COLLECT")
	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })
	app.WaitUntil(3*time.Second, func() bool { return syncBusy(app, "syncRSSStatus") })
	app.Settle()
	app.Screenshot("desktop-rss-syncing")
	unblock()
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool { return !syncBusy(app, "syncRSSStatus") })
	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool { return requests.Load() >= 2 })
}

func TestMobilePullToRefreshBusy(t *testing.T) {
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
	if app.Exists("id:mobileSyncButton") {
		t.Fatal("mobile header should not show a dedicated sync button")
	}
	app.PullToRefresh("id:items")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })
	app.WaitUntil(3*time.Second, func() bool { return app.Find("id:items").Scroll.Refreshing })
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
	app.WaitUntil(3*time.Second, func() bool { return !app.Find("id:items").Scroll.Refreshing })
}

func TestScreenshotSettings(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UpdaterState(core.UpdaterState{
			Managed: core.UpdaterSelf, AutomaticChecks: true,
			LastCheck: time.Date(2026, 12, 21, 18, 31, 0, 0, time.Local),
		}),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Screenshot("desktop-settings")
	app.Press("id:settingsTab-telegram")
	waitText(t, app, "Telegram 账号")
	app.Screenshot("desktop-settings-telegram")
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	app.Screenshot("desktop-settings-rss")
	app.Press("id:settingsTab-update")
	waitText(t, app, "当前版本")
	app.Screenshot("desktop-settings-update")
}

func TestScreenshotMobileSettings(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844),
		nsgotest.UpdaterState(core.UpdaterState{
			Managed: core.UpdaterSelf, AutomaticChecks: true,
			LastCheck: time.Date(2026, 12, 21, 18, 31, 0, 0, time.Local),
		}),
	)
	waitText(t, app, "收件箱")
	app.Press("id:settingsButton")
	waitText(t, app, "设置")
	app.Screenshot("mobile-settings-overview")
	app.Press("id:settingsTab-raindrop")
	waitText(t, app, "Raindrop Test token")
	app.Screenshot("mobile-settings")
	app.Press("id:settingsBack")
	waitText(t, app, "设置")
	app.Press("id:settingsTab-telegram")
	waitText(t, app, "Telegram 账号")
	app.Screenshot("mobile-settings-telegram")
	app.Press("id:settingsBack")
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	app.Screenshot("mobile-settings-rss")
	app.Press("id:settingsBack")
	waitText(t, app, "设置")
	app.Press("id:settingsTab-update")
	waitText(t, app, "当前版本")
	app.Screenshot("mobile-settings-update")
}

func TestScreenshotDesktop(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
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

	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "收藏时间（来源侧）")

	app.Press("role:button 返回")
	waitText(t, app, "收件箱")
}

func TestDetailHeaderOmitsSourceAndKindLabels(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "收藏时间（来源侧）")
	if app.Exists("text:文章") {
		t.Fatal("detail header should not show the kind badge")
	}
	if n := len(app.Query(`text:"Telegram Saved · Telegram Saved Messages"`)); n != 1 {
		t.Fatalf("source line occurrences = %d, want only the provenance row", n)
	}
}

func TestMobileBackRestoresListScrollPosition(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			base := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
			var items []model.Item
			for i := 0; i < 60; i++ {
				items = append(items, model.Item{
					Source: model.SourceRSS, ExternalID: fmt.Sprintf("mobile-%02d", i), Kind: model.KindArticle,
					Title: fmt.Sprintf("Mobile Item %02d", i), Body: fmt.Sprintf("mobile body %02d", i),
					URL: fmt.Sprintf("https://example.com/mobile/%02d", i), FeedURL: "https://example.com/mobile.xml", Unread: true,
					SavedAt: base.Add(-time.Duration(i) * time.Minute),
				})
			}
			st.Upsert(items)
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/mobile.xml", Title: "Mobile Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("text:全部条目")
	waitText(t, app, "全部条目")
	app.Scroll("id:items", 5000)
	app.Settle()
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:Mobile Item 59") })
	before := app.Find("id:items").Offset.Y
	if before <= 0 {
		t.Fatalf("list did not scroll before opening detail: offset=%v", before)
	}
	app.Press("id:items >> text:Mobile Item 59")
	waitText(t, app, "收藏时间（来源侧）")
	app.Press("role:button 返回")
	waitText(t, app, "收件箱")
	app.Settle()
	after := app.Find("id:items").Offset.Y
	if after != before {
		t.Fatalf("list scroll offset after back = %v, want %v", after, before)
	}
	if !app.Exists("text:Mobile Item 59") {
		t.Fatalf("clicked item not visible after back (offset %v)\n%s", after, app.Dump())
	}
}

func TestMobileHeaderShowsUpdatedTimeWithoutSourceTabs(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	if got := app.Find("id:mobileListTitle").Text; got != "收件箱" {
		t.Fatalf("mobile title = %q, want 收件箱", got)
	}
	if app.Exists("id:mobileListSubtitle") {
		t.Fatal("mobile subtitle should be removed")
	}
	if app.Exists("id:mobileSourceTabs") {
		t.Fatal("mobile source tabs should be removed")
	}
	if app.Exists("id:chipTabs") {
		t.Fatal("mobile should not repeat status filters above the list")
	}
	if app.Exists("text:已归档") {
		t.Fatal("mobile archive tab should be removed")
	}
	if got := app.Find("id:mobileUpdatedAt").Text; got != "更新于 09:30" {
		t.Fatalf("mobile updated pill = %q, want 更新于 09:30", got)
	}
	app.Press("text:全部条目")
	app.WaitUntil(3*time.Second, func() bool { return app.Find("id:mobileListTitle").Text == "全部条目" })
	app.Press("text:星标")
	app.WaitUntil(3*time.Second, func() bool { return app.Find("id:mobileListTitle").Text == "星标" })
	waitText(t, app, "Designing Interfaces That Feel Native")
}

func TestMobileSystemBackReturnsFromDetail(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(390, 844),
		nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}),
	)
	waitText(t, app, "收件箱")
	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "收藏时间（来源侧）")

	unhandled := app.BackUnhandled
	app.Back()
	waitText(t, app, "收件箱")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("text:收藏时间（来源侧）") })
	if app.BackUnhandled != unhandled {
		t.Fatalf("back on detail was unhandled: %d -> %d", unhandled, app.BackUnhandled)
	}

	app.Back()
	app.WaitUntil(3*time.Second, func() bool { return app.BackUnhandled == unhandled+1 })
}

func TestMobileDetailClearsSafeAreaAndFitsToolbar(t *testing.T) {
	const (
		width       = 390
		topInset    = 44
		bottomInset = 24
	)
	app := nsgotest.Start(t, Root,
		nsgotest.Size(width, 844),
		nsgotest.Environment(core.Environment{
			OS:       core.OSAndroid,
			Idiom:    core.IdiomPhone,
			SafeArea: core.Edges{Top: topInset, Bottom: bottomInset},
		}),
	)
	waitText(t, app, "收件箱")
	app.Press("text:本周值得一读：把 RSS 当作整个互联网的通知层")
	waitText(t, app, "收藏时间（来源侧）")

	for _, sel := range []string{"id:openOriginal", "id:starToggle", "role:button 删除", "role:button 复制链接", "role:button 返回"} {
		matches := app.Query(sel)
		if len(matches) != 1 {
			t.Fatalf("%s matched %d views, want 1", sel, len(matches))
		}
		b := matches[0].Bounds()
		if nsgotest.Target() == "" && b.Origin.Y < topInset {
			t.Errorf("%s top = %v, want >= %v", sel, b.Origin.Y, topInset)
		}
		if b.Origin.X < 0 || b.Origin.X+b.Size.Width > width {
			t.Errorf("%s spans x %v..%v, want within 0..%v", sel, b.Origin.X, b.Origin.X+b.Size.Width, width)
		}
	}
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
	stubTelegramReconcileNoop(t)
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}

	openSettingsPane(t, app, "telegram")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})

	storage, err := telegramsrc.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key)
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
	app.Press("id:syncTelegramBtn")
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
	stubTelegramReconcileNoop(t)
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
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
		if storage, err := telegramsrc.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key); err == nil {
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
	waitText(t, app, "COLLECT")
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

	openSettingsPane(t, app, "telegram")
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
	app.Press("id:syncTelegramBtn")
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
	stubTelegramReconcileNoop(t)
	orig := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	openSettingsPane(t, app, "telegram")
	app.Type("id:telegramApiID", "123456")
	app.Type("id:telegramApiHash", "hash-secret")
	app.Press("id:saveTelegramCreds")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
	})

	storage, err := telegramsrc.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key)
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
	app.Press("id:syncTelegramBtn")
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	if err := os.WriteFile(filepath.Join(dataDir, "telegram.session"), []byte("not-encrypted-session"), 0o600); err != nil {
		t.Fatal(err)
	}

	openSettingsPane(t, app, "telegram")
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
	waitText(t, app, "COLLECT")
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
	waitText(t, app, "COLLECT")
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.FeedsSeeded && len(s.Feeds) == 2
	})

	openSettingsPane(t, app, "rss")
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
	waitText(t, app, "COLLECT")
	if app.Exists("text:已星标") {
		t.Fatal("selected demo item unexpectedly starred before typing")
	}
	openSettingsPane(t, app, "rss")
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
	waitText(t, app, "COLLECT")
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

	openSettingsPane(t, app, "rss")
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("id:syncRSSBtn")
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

	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(seenETags) >= 2 && seenETags[1] == `"v1"` && seenLastModified[1] == lastModified
	})

	fail.Store(true)
	app.Press("id:syncRSSBtn")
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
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
	waitText(t, app, "COLLECT")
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("id:syncRSSBtn")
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

			_ = st.Close()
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	settingsPath := filepath.Join(dataDir, "settings.json")

	app.Press("id:syncRSSBtn")
	app.WaitUntil(3*time.Second, func() bool { return entered.Load() })

	openSettingsPane(t, app, "rss")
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
		return app.Exists("text:RSS 轮询完成：抓到 0 条，新增 0 条（无新内容时为 0）。")
	})
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && !feedURLPresent(s.Feeds, srv.URL)
	})
	st, err := store.Open(filepath.Join(dataDir, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range st.Items() {
		if it.Key() == "rss:delete-during-fetch" || it.Title == "Delete During Fetch Item" {
			t.Fatalf("deleted feed item resurrected after in-flight sync: %+v", it)
		}
	}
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
	waitText(t, app, "COLLECT")
	app.PickFiles = func(r nsgotest.FilePick) []core.File {
		return []core.File{{Path: opmlPath}}
	}
	openSettingsPane(t, app, "rss")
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
	waitText(t, app, "COLLECT")
	app.PickFiles = func(r nsgotest.FilePick) []core.File {
		return []core.File{{Path: opmlPath, Temporary: true}}
	}
	openSettingsPane(t, app, "rss")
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
	waitText(t, app, "COLLECT")
	app.SaveFile = func(r nsgotest.FileSave) string {
		mu.Lock()
		captured = append([]byte(nil), r.Data...)
		mu.Unlock()
		return outPath
	}
	openSettingsPane(t, app, "rss")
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
	feeds, err := rss.ParseOPML(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []rss.Feed{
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

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemVideo") })
	if app.Exists("id:itemImage") {
		t.Fatal("stale image preview remained after selecting video item")
	}
}

type telegramThumbStub func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error)

type telegramLiveStub func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error)

type telegramThumbBatchStub func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgIDs []int) (map[int][]byte, error)

func stubTelegramReconcileNoop(t *testing.T) {
	t.Helper()
	orig := telegramReconcile
	telegramReconcile = func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []model.Item) (telegramsrc.TelegramReconcile, error) {
		return telegramsrc.TelegramReconcile{}, nil
	}
	t.Cleanup(func() { telegramReconcile = orig })
}

type telegramItemsSetup func(dataDir string, items []model.Item) []model.Item

func startTelegramSessionApp(t *testing.T, items []model.Item, live telegramLiveStub, thumb telegramThumbStub, many ...telegramThumbBatchStub) (*nsgotest.App, string) {
	t.Helper()
	return startTelegramSessionAppWith(t, items, live, thumb, many, nil)
}

func startTelegramSessionAppWith(t *testing.T, items []model.Item, live telegramLiveStub, thumb telegramThumbStub, many []telegramThumbBatchStub, setup telegramItemsSetup) (*nsgotest.App, string) {
	t.Helper()
	stubTelegramReconcileNoop(t)
	origThumb := telegramThumbFetch
	telegramThumbFetch = thumb
	t.Cleanup(func() { telegramThumbFetch = origThumb })
	origMany := telegramThumbFetchMany
	batch := telegramThumbBatchStub(func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []int) (map[int][]byte, error) {
		return map[int][]byte{}, nil
	})
	if len(many) > 0 && many[0] != nil {
		batch = many[0]
	}
	telegramThumbFetchMany = batch
	t.Cleanup(func() { telegramThumbFetchMany = origMany })
	origLive := telegramLiveFetch
	if live == nil {
		live = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
			return nil, watermark, nil
		}
	}
	telegramLiveFetch = live
	t.Cleanup(func() { telegramLiveFetch = origLive })

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		storeItems := items
		if setup != nil {
			storeItems = setup(dataDir, items)
		}
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil && len(storeItems) > 0 {
			st.Upsert(storeItems)

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 123456, FeedsSeeded: true})
		if storage, err := telegramsrc.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key); err == nil {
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	return app, dataDir
}

func startTelegramThumbApp(t *testing.T, extID string, stub telegramThumbStub, legacyThumb ...bool) (*nsgotest.App, string) {
	t.Helper()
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
	var setup telegramItemsSetup
	if len(legacyThumb) > 0 && legacyThumb[0] {
		setup = func(dataDir string, items []model.Item) []model.Item {
			mediaDir := filepath.Join(dataDir, "media")
			_ = os.MkdirAll(mediaDir, 0o700)
			path := filepath.Join(mediaDir, "telegram-"+extID+".jpg")
			_ = os.WriteFile(path, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600)
			items = append([]model.Item(nil), items...)
			media := append([]model.Media(nil), items[1].Media...)
			media[0].LocalPath = path
			items[1].Media = media
			return items
		}
	}
	app, dataDir := startTelegramSessionAppWith(t, items, nil, stub, nil, setup)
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
	app, dataDir := startTelegramThumbApp(t, "101", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return png, nil
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "101") != "" })
	gotPath := storedMediaLocalPath(dataDir, "101")
	wantPath := filepath.Join(dataDir, "media", "telegram-101-full.jpg")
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
	app, dataDir := startTelegramThumbApp(t, "102", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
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
	app, dataDir := startTelegramThumbApp(t, "../evil", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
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
	app, dataDir := startTelegramThumbApp(t, "103", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		calls.Add(1)
		return make([]byte, telegramThumbMaxBytes+1), nil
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

func TestTelegramSavedSessionStaysLoggedInWhenSyncFails(t *testing.T) {
	items := []model.Item{{
		Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
		Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
	}}
	app, _ := startTelegramSessionApp(t, items, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, int) ([]model.Item, int, error) {
		return nil, 0, errors.New("offline")
	}, nil)
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:Telegram 同步失败：offline") })
	waitText(t, app, "Telegram Saved")
	if app.Exists("text:导入 Telegram 导出") {
		t.Fatal("saved session still shows export-import label")
	}
	openSettingsPane(t, app, "telegram")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。")
	})
	if app.Exists("id:telegramLoginBtn") {
		t.Fatal("saved session with failed sync still shows login form")
	}
	if !app.Exists("id:telegramLogout") {
		t.Fatal("saved session should show logout")
	}
}

func TestTelegramLoginStateWhenAPIIDWithoutHash(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 33231202, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "telegram")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:api_id 已保存，但读不到 api_hash（系统钥匙串中未找到或无法访问）；请重新填写 api_hash 并保存。")
	})
	if app.Exists("text:先保存 api_id/api_hash，再用手机号登录。") {
		t.Fatal("api_id-only state still asks to save api_id")
	}
}

func TestTelegramMediaSummaryWithoutPreview(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "9001", Kind: model.KindImage,
				Title: "没有缩略图的图片", Body: "图片正文", Unread: true,
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				Media: []model.Media{{MIME: "image/jpeg", Width: 756}},
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "没有缩略图的图片")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:高清原图在打开时自动下载（需已登录 Telegram）。")
	})
	if hasExactText(app, "上方为内联预览（Telegram 图片自动加载高清原图）。") {
		t.Fatal("item without preview still claims inline preview above")
	}
	if !hasExactText(app, "图片 · image/jpeg") {
		t.Fatal("media meta should omit zero height")
	}
	if app.Exists("text:756×0") {
		t.Fatal("media meta still shows zero height")
	}
}

func TestTelegramThumbDoesNotShowSyncBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce sync.Once
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	var liveCalls atomic.Int32
	items := []model.Item{
		{
			Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
			Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
			SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
		},
		{
			Source: model.SourceTelegram, ExternalID: "104", Kind: model.KindImage,
			Title: "TG 缩略图条目", Body: "tg body", Unread: true,
			SavedAt: time.Unix(1700000000, 0), SyncedAt: time.Unix(1700000000, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
		},
	}
	live := func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		liveCalls.Add(1)
		return nil, watermark, nil
	}
	thumb := func(ctx context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		enterOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return []byte("png"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	app, _ := startTelegramSessionApp(t, items, live, thumb)
	app.WaitUntil(3*time.Second, func() bool {
		return liveCalls.Load() >= 1 && !syncBusy(app, "syncTelegramStatus")
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	if syncBusy(app, "syncTelegramStatus") {
		t.Fatal("thumbnail download marked Telegram sync busy")
	}
	if syncBusy(app, "syncTelegramStatus") {
		t.Fatal("thumbnail download shows sync busy label")
	}
	before := liveCalls.Load()
	app.Press("id:syncTelegramBtn")
	app.WaitUntil(3*time.Second, func() bool { return liveCalls.Load() > before })
	unblock()
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 0 条，新增 0 条。")
	})
}

func TestTelegramThumbSupersededOnSelectionChange(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 1}
	enteredFirst := make(chan struct{})
	canceledFirst := make(chan struct{})
	var enterOnce sync.Once
	var cancelOnce sync.Once
	items := []model.Item{
		{
			Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
			Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
			SavedAt: time.Unix(1700000300, 0), SyncedAt: time.Unix(1700000300, 0),
		},
		{
			Source: model.SourceTelegram, ExternalID: "201", Kind: model.KindImage,
			Title: "TG 图片甲", Body: "a", Unread: true,
			SavedAt: time.Unix(1700000200, 0), SyncedAt: time.Unix(1700000200, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
		},
		{
			Source: model.SourceTelegram, ExternalID: "202", Kind: model.KindImage,
			Title: "TG 图片乙", Body: "b", Unread: true,
			SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
		},
	}
	thumb := func(ctx context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
		if msgID == 201 {
			enterOnce.Do(func() { close(enteredFirst) })
			<-ctx.Done()
			cancelOnce.Do(func() { close(canceledFirst) })
			return nil, ctx.Err()
		}
		return png, nil
	}
	app, dataDir := startTelegramSessionApp(t, items, nil, thumb)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 0 条，新增 0 条。") &&
			!syncBusy(app, "syncTelegramStatus")
	})
	app.Press("id:chipTabs >> text:全部")
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool {
		select {
		case <-enteredFirst:
			return true
		default:
			return false
		}
	})
	app.Key("j")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "202") != "" })
	app.WaitUntil(3*time.Second, func() bool {
		select {
		case <-canceledFirst:
			return true
		default:
			return false
		}
	})
}

func TestTelegramLogoutClearsLocalSession(t *testing.T) {
	orig := telegramLogoutServer
	var calls atomic.Int32
	telegramLogoutServer = func(_ context.Context, apiID int, _ string, _ *telegramsrc.EncryptedSessionStorage) error {
		calls.Add(1)
		if apiID != 123456 {
			t.Errorf("logout apiID = %d, want 123456", apiID)
		}
		return nil
	}
	t.Cleanup(func() { telegramLogoutServer = orig })

	items := []model.Item{{
		Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
		Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
	}}
	app, dataDir := startTelegramSessionApp(t, items, nil, nil)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 0 条，新增 0 条。")
	})
	openSettingsPane(t, app, "telegram")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramLogout") })
	app.Press("id:telegramLogout")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已退出 Telegram 登录，本机会话已删除。")
	})
	if calls.Load() != 1 {
		t.Fatalf("server logout calls = %d, want 1", calls.Load())
	}
	app.WaitUntil(3*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(dataDir, "telegram.session"))
		return errors.Is(err, os.ErrNotExist)
	})
	app.WaitUntil(3*time.Second, func() bool {
		for item := range app.Secrets.Items() {
			if item.Account == secretTelegramSessionKey {
				return false
			}
		}
		return true
	})
	if !app.Exists("id:telegramLoginBtn") {
		t.Fatal("login form should return after logout")
	}
	if app.Exists("id:telegramLogout") {
		t.Fatal("logout should hide after logout")
	}
	app.Press("id:closeSettings")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:导入 Telegram 导出")
	})
}

func TestTelegramLogoutServerFailureKeepsSession(t *testing.T) {
	orig := telegramLogoutServer
	telegramLogoutServer = func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage) error {
		return errors.New("server down")
	}
	t.Cleanup(func() { telegramLogoutServer = orig })

	items := []model.Item{{
		Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
		Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
	}}
	app, dataDir := startTelegramSessionApp(t, items, nil, nil)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 0 条，新增 0 条。")
	})
	openSettingsPane(t, app, "telegram")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramLogout") })
	app.Press("id:telegramLogout")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:服务器登出失败：server down。本机会话仍保留，请重试。")
	})
	if _, err := os.Stat(filepath.Join(dataDir, "telegram.session")); err != nil {
		t.Fatalf("session file after failed logout: %v", err)
	}
	if !app.Exists("id:telegramLogout") {
		t.Fatal("logout button should remain after failed server logout")
	}
	if app.Exists("id:telegramLoginBtn") {
		t.Fatal("login form should stay hidden after failed server logout")
	}
}

func TestTelegramEndToEndSyncAndThumbnail(t *testing.T) {
	var mu sync.Mutex
	var marks []int
	live := func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		mu.Lock()
		marks = append(marks, watermark)
		n := len(marks)
		mu.Unlock()
		switch n {
		case 1:
			return []model.Item{{
				Source: model.SourceTelegram, ExternalID: "301", Kind: model.KindImage,
				Title: "Telegram 增量图片", Body: "图片说明", Unread: true,
				SavedAt: time.Unix(1700000200, 0), SyncedAt: time.Unix(1700000200, 0),
				Media: []model.Media{{MIME: "image/jpeg", Width: 1200, Height: 800}},
			}}, 301, nil
		case 2:
			return []model.Item{{
				Source: model.SourceTelegram, ExternalID: "302", Kind: model.KindText,
				Title: "Telegram 手动增量", Body: "第二批内容", Unread: true,
				SavedAt: time.Unix(1700000300, 0), SyncedAt: time.Unix(1700000300, 0),
			}}, 302, nil
		default:
			return nil, watermark, nil
		}
	}
	thumb := func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
		if msgID != 301 {
			return nil, fmt.Errorf("unexpected thumb msg %d", msgID)
		}
		return []byte{0x89, 'P', 'N', 'G', 9, 9}, nil
	}
	items := []model.Item{{
		Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
		Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
	}}
	app, dataDir := startTelegramSessionApp(t, items, live, thumb)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 同步完成：共 1 条，新增 1 条。")
	})
	waitText(t, app, "Telegram Saved")
	waitText(t, app, "Telegram 增量图片")
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.TelegramSyncSeeded && s.TelegramSyncCursor == 301
	})
	app.WaitUntil(3*time.Second, func() bool { return !syncBusy(app, "syncTelegramStatus") })

	app.Press("id:syncTelegramBtn")
	app.WaitUntil(3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(marks) >= 2 && marks[1] == 301
	})
	waitText(t, app, "Telegram 手动增量")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && s.TelegramSyncCursor == 302
	})
	mu.Lock()
	gotMarks := append([]int(nil), marks...)
	mu.Unlock()
	if len(gotMarks) < 2 || gotMarks[0] != 0 || gotMarks[1] != 301 {
		t.Fatalf("watermarks = %v, want first two [0 301]", gotMarks)
	}

	app.Type("id:search", "Telegram 增量图片")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Telegram 增量图片")
	})
	app.Press("text:Telegram 增量图片 >> nth=1")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "301") != "" })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:上方为内联预览（Telegram 图片自动加载高清原图）。")
	})
	if !hasExactText(app, "图片 · image/jpeg · 1200×800") {
		t.Fatal("media meta should show 1200×800")
	}
}

func TestTelegramDisplayHelpers(t *testing.T) {
	if got := kit.RowExcerpt("https://x.com/a", "https://x.com/a", "https://x.com/a"); got != "" {
		t.Fatalf("duplicate URL excerpt = %q, want empty", got)
	}
	if got := kit.RowExcerpt("标题", "https://example.com", "https://example.com"); got != "" {
		t.Fatalf("URL body excerpt = %q, want empty", got)
	}
	if got := kit.RowExcerpt("标题", "https://example.com", "第一行\n第二行"); got != "第一行" {
		t.Fatalf("normal excerpt = %q, want first line", got)
	}
	if got := kit.DetailParagraphs("https://x.com/a", "https://x.com/a", "https://x.com/a"); len(got) != 0 {
		t.Fatalf("duplicate URL paragraphs = %v, want empty", got)
	}
	if got := kit.DetailParagraphs("标题", "https://example.com", "第一段\n\n标题\n\nhttps://example.com\n\n第二段"); !reflect.DeepEqual(got, []string{"第一段", "第二段"}) {
		t.Fatalf("deduped paragraphs = %v", got)
	}

	png := model.Item{Kind: model.KindImage, Media: []model.Media{{LocalPath: "/tmp/a.jpg", MIME: "image/jpeg", Width: 200, Height: 100}}}
	if src, video, ok := kit.InlinePreview(png); !ok || video || src != "file:///tmp/a.jpg" {
		t.Fatalf("local preview = %q/%v/%v", src, video, ok)
	}
	videoItem := model.Item{Kind: model.KindVideo, Media: []model.Media{{URL: "https://example.com/v.mp4", MIME: "video/mp4"}}}
	if src, video, ok := kit.InlinePreview(videoItem); !ok || !video || src != "https://example.com/v.mp4" {
		t.Fatalf("remote video preview = %q/%v/%v", src, video, ok)
	}
	noPreview := model.Item{Source: model.SourceTelegram, Kind: model.KindImage, Media: []model.Media{{MIME: "image/jpeg", Width: 756}}}
	if _, _, ok := kit.InlinePreview(noPreview); ok {
		t.Fatal("media without URL or local path reported a preview")
	}
	if got := kit.MediaMetaLabel(noPreview); got != "图片 · image/jpeg" {
		t.Fatalf("meta without height = %q", got)
	}
	withDims := model.Item{Kind: model.KindImage, Media: []model.Media{{MIME: "image/jpeg", Width: 1200, Height: 800}}}
	if got := kit.MediaMetaLabel(withDims); got != "图片 · image/jpeg · 1200×800" {
		t.Fatalf("meta with dims = %q", got)
	}
	if got := kit.MediaSummaryHint(noPreview); got != "高清原图在打开时自动下载（需已登录 Telegram）。" {
		t.Fatalf("no-preview hint = %q", got)
	}
	if got := kit.MediaSummaryHint(png); got != "上方为内联预览（Telegram 图片自动加载高清原图）。" {
		t.Fatalf("preview hint = %q", got)
	}
	if got := kit.MediaSummaryHint(model.Item{Source: model.SourceRaindrop, Kind: model.KindFile, Media: []model.Media{{MIME: "application/pdf"}}}); got != "该媒体暂无内联预览。" {
		t.Fatalf("other media hint = %q", got)
	}
	linkPreview := model.Item{Kind: model.KindLink, Media: []model.Media{{URL: "https://pbs.twimg.com/card_img/test.jpg", MIME: "image/jpeg"}}}
	if got := kit.MediaSummaryHint(linkPreview); got != "上方为链接预览图。" {
		t.Fatalf("link preview hint = %q", got)
	}
	tgLinkThumb := model.Item{Source: model.SourceTelegram, Kind: model.KindLink, Media: []model.Media{{MIME: "image/jpeg"}}}
	if got := kit.MediaSummaryHint(tgLinkThumb); got != "链接预览图在打开时自动下载（需已登录 Telegram）。" {
		t.Fatalf("telegram link thumb hint = %q", got)
	}
	if got := kit.DomainInitial("例子.com"); got != "例" {
		t.Fatalf("domainInitial unicode = %q", got)
	}
	if got := kit.DomainInitial(""); got != "?" {
		t.Fatalf("domainInitial empty = %q", got)
	}
}

func TestMobileShowsSyncFeedback(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.PullToRefresh("id:items")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。")
	})
}

func TestCachedTelegramThumbRecoveredOnStartup(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(filepath.Join(dataDir, "media"), 0o700)
		if err := os.WriteFile(filepath.Join(dataDir, "media", "telegram-9352.jpg"), []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600); err != nil {
			t.Fatal(err)
		}
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "9352", Kind: model.KindImage,
				Title: "缓存缩略图", Body: "图片正文", Unread: true,
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				Media: []model.Media{{MIME: "image/jpeg", Width: 756, Height: 500}},
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "缓存缩略图")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	want := filepath.Join(dataDir, "media", "telegram-9352.jpg")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "9352") == want })
}

func TestTelegramThumbPrefetchFillsStore(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 3, 3}
	var mu sync.Mutex
	var requested []int
	many := func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, msgIDs []int) (map[int][]byte, error) {
		mu.Lock()
		requested = append(requested, msgIDs...)
		mu.Unlock()
		out := make(map[int][]byte, len(msgIDs))
		for _, id := range msgIDs {
			out[id] = png
		}
		return out, nil
	}
	items := []model.Item{
		{
			Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
			Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
			SavedAt: time.Unix(1700000400, 0), SyncedAt: time.Unix(1700000400, 0),
		},
		{
			Source: model.SourceTelegram, ExternalID: "401", Kind: model.KindImage,
			Title: "预取图片甲", Body: "a", Unread: true,
			SavedAt: time.Unix(1700000300, 0), SyncedAt: time.Unix(1700000300, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 120, Height: 80}},
		},
		{
			Source: model.SourceTelegram, ExternalID: "402", Kind: model.KindVideo,
			Title: "预取视频乙", Body: "b", Unread: true,
			SavedAt: time.Unix(1700000200, 0), SyncedAt: time.Unix(1700000200, 0),
			Media: []model.Media{{MIME: "video/mp4", Width: 320, Height: 180}},
		},
		{
			Source: model.SourceTelegram, ExternalID: "403", Kind: model.KindImage,
			Title: "预取图片丙", Body: "c", Unread: true,
			SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
		},
	}
	app, dataDir := startTelegramSessionApp(t, items, nil, nil, many)
	app.WaitUntil(5*time.Second, func() bool {
		return storedMediaLocalPath(dataDir, "401") != "" &&
			storedMediaLocalPath(dataDir, "402") != "" &&
			storedMediaLocalPath(dataDir, "403") != ""
	})
	mu.Lock()
	got := append([]int(nil), requested...)
	mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("prefetch requested IDs = %v, want 3 ids", got)
	}
	seen := map[int]bool{}
	for _, id := range got {
		seen[id] = true
	}
	for _, id := range []int{401, 402, 403} {
		if !seen[id] {
			t.Fatalf("prefetch missed message %d (got %v)", id, got)
		}
	}
	info, err := os.Stat(filepath.Join(dataDir, "media", "telegram-401-full.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("prefetch image mode = %o, want 600", perm)
	}
}

func TestTelegramXLinkPreviewEnrichedInUI(t *testing.T) {
	orig := fetchXPreview
	var calls atomic.Int32
	fetchXPreview = func(_ context.Context, _ *http.Client, raw string) (xsource.LinkPreview, error) {
		calls.Add(1)
		if !strings.Contains(raw, "x.com/dingyi/status/2133048723819430118") {
			return xsource.LinkPreview{}, errors.New("unexpected url")
		}
		return xsource.LinkPreview{
			Title:  "Ding (@dingyi)",
			Body:   "OpenKodo 速度还可以，比 OpenCode Go 便宜一半。\n\nhttps://openkodo.ai/",
			Author: "Ding (@dingyi)",
			URL:    "https://x.com/dingyi/status/2133048723819430118",
			Media:  &model.Media{URL: "https://pbs.twimg.com/card_img/test.jpg", MIME: "image/jpeg", Width: 800, Height: 419},
		}, nil
	}
	t.Cleanup(func() { fetchXPreview = orig })

	rawURL := "https://x.com/dingyi/status/2133048723819430118?a=o3sBuCuI99mgtU7bXt4&s=35"
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "10020", Kind: model.KindLink,
				Title: rawURL, Body: rawURL, URL: rawURL, Unread: true, Starred: true,
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "Ding (@dingyi)")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:OpenKodo 速度还可以，比 OpenCode Go 便宜一半。")
	})
	if calls.Load() != 1 {
		t.Fatalf("preview fetch calls = %d, want 1", calls.Load())
	}
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	var got model.Item
	app.WaitUntil(3*time.Second, func() bool {
		got = waitStoredItem(t, app, dataDir, "telegram:10020", func(it model.Item) bool {
			return it.Title == "Ding (@dingyi)" && it.Author == "Ding (@dingyi)" &&
				strings.Contains(it.Body, "OpenKodo") && it.URL == "https://x.com/dingyi/status/2133048723819430118" &&
				len(it.Media) == 1 && it.Media[0].URL == "https://pbs.twimg.com/card_img/test.jpg"
		})
		return got.Key() == "telegram:10020"
	})
	if got.Title != "Ding (@dingyi)" || got.Author != "Ding (@dingyi)" {
		t.Fatalf("title/author = %q / %q", got.Title, got.Author)
	}
	if !strings.Contains(got.Body, "OpenKodo") || !strings.Contains(got.Body, "https://openkodo.ai/") {
		t.Fatalf("body = %q", got.Body)
	}
	if got.URL != "https://x.com/dingyi/status/2133048723819430118" {
		t.Fatalf("canonical url = %q", got.URL)
	}
	if len(got.Media) != 1 || got.Media[0].URL != "https://pbs.twimg.com/card_img/test.jpg" || got.Media[0].Width != 800 || got.Media[0].Height != 419 {
		t.Fatalf("media = %+v", got.Media)
	}
	if !got.Starred || !got.Unread {
		t.Fatalf("local state lost: starred=%v unread=%v", got.Starred, got.Unread)
	}
}

func TestRSSStoredItemFullTextEnrichedOnLaunch(t *testing.T) {
	orig := fetchRSSArticle
	rawURL := "https://blog.ui.com/article/introducing-unifi-remote"
	extracted := "Remote access, reimagined. UniFi Remote brings screen sharing, remote desktop, and hardware KVM into one platform.\n\nFirst full paragraph of the linked article with enough detail to render in the detail pane.\n\nSecond full paragraph of the linked article with more detail than the feed stub."
	articleHTML := "<p>Remote access, reimagined. UniFi Remote brings screen sharing, remote desktop, and hardware KVM into one platform.</p><p>First full paragraph of the linked article with enough detail to render in the detail pane.</p><p>Second full paragraph of the linked article with more detail than the feed stub.</p>"
	var mu sync.Mutex
	var calls []string
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		mu.Lock()
		calls = append(calls, raw)
		mu.Unlock()
		return rss.ExtractedArticle{Text: extracted, HTML: articleHTML}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRSS, ExternalID: "https://news.ycombinator.com/item?id=50918356",
				Kind: model.KindArticle, Title: "Ubiquiti Introduces UniFi Remote and Hardware KVM",
				Body:      "Article URL: " + rawURL + " Comments URL: https://news.ycombinator.com/item?id=50918356 Points: 73 # Comments: 31",
				URL:       rawURL,
				Container: "Hacker News", Unread: true, Starred: true,
				SavedAt:  time.Date(2026, 12, 16, 12, 2, 0, 0, time.UTC),
				SyncedAt: time.Date(2026, 12, 16, 22, 40, 0, 0, time.UTC),
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "Ubiquiti Introduces UniFi Remote and Hardware KVM")
	app.WaitUntil(3*time.Second, func() bool {
		if !app.Exists("id:articleWebView") {
			return false
		}
		html := app.Find("id:articleWebView").Web.Source.HTML
		return strings.Contains(html, "<p>Remote access, reimagined. UniFi Remote brings screen sharing, remote desktop, and hardware KVM into one platform.</p>") &&
			strings.Contains(html, "<p>First full paragraph of the linked article with enough detail to render in the detail pane.</p>") &&
			strings.Contains(html, "<p>Second full paragraph of the linked article with more detail than the feed stub.</p>")
	})
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	mu.Lock()
	gotCalls := append([]string(nil), calls...)
	mu.Unlock()
	if len(gotCalls) != 1 || gotCalls[0] != rawURL {
		t.Fatalf("article fetch calls = %v, want [%s]", gotCalls, rawURL)
	}
	got := waitStoredItem(t, app, dataDir, "rss:https://news.ycombinator.com/item?id=50918356", func(it model.Item) bool {
		return it.Body == extracted && it.ExtractedHTML == articleHTML && it.FullText
	})
	if got.Body != extracted || got.ExtractedHTML != articleHTML || !got.FullText {
		t.Fatalf("stored body/html/full_text = %q / %q / %v", got.Body, got.ExtractedHTML, got.FullText)
	}
	if !got.Starred || !got.Unread {
		t.Fatalf("local state lost: starred=%v unread=%v", got.Starred, got.Unread)
	}
}

func TestRSSSyncEnrichesNewItemAndPollKeepsFullText(t *testing.T) {
	orig := fetchRSSArticle
	extracted := "First extracted paragraph with enough linked article text to replace the feed stub.\n\nSecond extracted paragraph."
	var articleCalls atomic.Int32
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		articleCalls.Add(1)
		return rss.ExtractedArticle{Text: extracted, HTML: "<p>First extracted paragraph with enough linked article text to replace the feed stub.</p><p>Second extracted paragraph.</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var feedVersion atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := feedVersion.Load()
		title := "HN Story"
		if v > 0 {
			title = "HN Story Updated"
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, v))
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>HN Feed</title>`+
			`<item><title>%s</title><link>http://%s/article</link><guid>story-1</guid><pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate>`+
			`<description>Article URL: http://%s/article Points: 73</description></item></channel></rss>`, title, r.Host, r.Host)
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

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL, Title: "HN Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}

	app.Press("id:syncRSSBtn")
	waitText(t, app, "HN Story")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:First extracted paragraph with enough linked article text to replace the feed stub.")
	})
	if articleCalls.Load() != 1 {
		t.Fatalf("article calls after first sync = %d, want 1", articleCalls.Load())
	}
	waitText(t, app, "RSS 轮询完成：抓到 1 条，新增 1 条（无新内容时为 0）。")
	app.Press("text:HN Story")
	app.WaitUntil(3*time.Second, func() bool {
		if !app.Exists("id:articleWebView") {
			return false
		}
		html := app.Find("id:articleWebView").Web.Source.HTML
		return strings.Contains(html, "<p>First extracted paragraph with enough linked article text to replace the feed stub.</p>") &&
			strings.Contains(html, "<p>Second extracted paragraph.</p>")
	})

	feedVersion.Store(1)
	app.Press("id:syncRSSBtn")
	waitText(t, app, "RSS 轮询完成：抓到 1 条，新增 0 条（无新内容时为 0）。")
	waitText(t, app, "HN Story Updated")
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		for _, it := range st.Items() {
			if it.Key() == "rss:story-1" {
				return it.Title == "HN Story Updated" && it.Body == extracted && it.FullText
			}
		}
		return false
	})
	if articleCalls.Load() != 1 {
		t.Fatalf("article calls after summary-only poll = %d, want 1", articleCalls.Load())
	}
}

func TestRSSEnrichmentContinuesPastBatchCap(t *testing.T) {
	orig := fetchRSSArticle
	extracted := "Extracted linked article body with enough detail to replace the feed summary.\n\nSecond paragraph."
	var articleCalls atomic.Int32
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		articleCalls.Add(1)
		return rss.ExtractedArticle{Text: extracted, HTML: "<p>Extracted linked article body with enough detail to replace the feed summary.</p><p>Second paragraph.</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	total := rssEnrichBatch + 5
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			items := make([]model.Item, 0, total)
			base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
			for i := 0; i < total; i++ {
				items = append(items, model.Item{
					Source: model.SourceRSS, ExternalID: fmt.Sprintf("story-%02d", i),
					Kind: model.KindArticle, Title: fmt.Sprintf("Story %02d", i),
					Body: "short feed summary", URL: fmt.Sprintf("https://example.com/story-%02d", i),
					FeedURL: "https://example.com/feed.xml", Unread: true, SavedAt: base.Add(-time.Duration(i) * time.Minute),
				})
			}
			st.Upsert(items)

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	app.WaitUntil(5*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		full := 0
		for _, it := range st.Items() {
			if it.FullText && it.Body == extracted {
				full++
			}
		}
		return full == total
	})
	if got := articleCalls.Load(); got != int32(total) {
		t.Fatalf("article fetch calls = %d, want %d", got, total)
	}
}

func TestRSSFullTextFailureRetriesInNextSession(t *testing.T) {
	orig := fetchRSSArticle
	var failMode atomic.Bool
	failMode.Store(true)
	var calls atomic.Int32
	extracted := "Recovered article body with enough linked text to replace the feed summary.\n\nSecond paragraph."
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		calls.Add(1)
		if failMode.Load() {
			return rss.ExtractedArticle{}, errors.New("temporary failure")
		}
		return rss.ExtractedArticle{Text: extracted, HTML: "<p>Recovered article body with enough linked text to replace the feed summary.</p><p>Second paragraph.</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	seedSettings := func(dataDir string) {
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Retry Feed"}},
			FeedsSeeded: true,
		})
	}
	seedItem := model.Item{
		Source: model.SourceRSS, ExternalID: "retry-1", Kind: model.KindArticle,
		Title: "Retry Story", Body: "short feed summary", URL: "https://example.com/retry",
		FeedURL: "https://example.com/feed.xml",
		Unread:  true, SavedAt: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
	}
	var dataDir1 string
	firstRoot := func(cx *core.Scope) core.Node {
		dataDir1 = cx.DataDir()
		seedSettings(dataDir1)
		st, _ := store.Open(filepath.Join(dataDir1, "items.json"))
		st.Upsert([]model.Item{seedItem})
		_ = st.Close()
		return Root(cx)
	}
	app1 := nsgotest.Start(t, firstRoot,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app1, "COLLECT")
	app1.WaitUntil(3*time.Second, func() bool { return calls.Load() >= 1 })
	if dataDir1 == "" {
		t.Fatal("first Root wrapper did not capture DataDir")
	}
	persisted, err := os.ReadFile(filepath.Join(dataDir1, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	sharedItems := filepath.Join(t.TempDir(), "items.json")
	if err := os.WriteFile(sharedItems, persisted, 0o600); err != nil {
		t.Fatal(err)
	}

	failMode.Store(false)
	var dataDir2 string
	secondRoot := func(cx *core.Scope) core.Node {
		dataDir2 = cx.DataDir()
		seedSettings(dataDir2)
		if data, err := os.ReadFile(sharedItems); err == nil {
			_ = os.WriteFile(filepath.Join(dataDir2, "items.json"), data, 0o600)
		}
		return Root(cx)
	}
	app2 := nsgotest.Start(t, secondRoot,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app2, "COLLECT")
	app2.WaitUntil(3*time.Second, func() bool {
		return app2.Exists("text:Recovered article body with enough linked text to replace the feed summary.")
	})
	if dataDir2 == "" {
		t.Fatal("second Root wrapper did not capture DataDir")
	}
	got := waitStoredItem(t, app2, dataDir2, "rss:retry-1", func(it model.Item) bool {
		return it.Body == extracted && it.FullText && it.FullTextChecked
	})
	if got.Body != extracted || !got.FullText || !got.FullTextChecked {
		t.Fatalf("retried item = %+v", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("article calls = %d, want 2 (one failed session + one retry)", calls.Load())
	}
}

func TestRSSDetailRendersSanitizedHTMLInWebView(t *testing.T) {
	bodyHTML := `<p>Rich body paragraph with <a href="https://example.com/next">link</a>.</p><img src="https://example.com/cover.png" alt="cover">`
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRSS, ExternalID: "rich-1", Kind: model.KindArticle,
				Title: "Rich Story", Body: "Rich body paragraph with link.",
				ContentHTML: bodyHTML, URL: "https://example.com/story", FeedURL: "https://example.com/feed.xml", Unread: true,
				SavedAt: time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC),
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, HasWebView: true}),
	)
	waitText(t, app, "Rich Story")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:articleWebView") })
	web := app.Find("id:articleWebView").Web
	if !strings.Contains(web.Source.HTML, "Rich body paragraph with") ||
		!strings.Contains(web.Source.HTML, "https://example.com/cover.png") ||
		!strings.Contains(web.Source.HTML, "collect-link-card") {
		t.Fatalf("webview HTML missing rich content: %s", web.Source.HTML)
	}
	if web.Source.BaseURL != "https://example.com/story" {
		t.Fatalf("webview base URL = %q", web.Source.BaseURL)
	}
	if !strings.Contains(web.InjectedJavaScript, "collect-link:") {
		t.Fatalf("webview missing link interceptor: %s", web.InjectedJavaScript)
	}
	app.PostMessage("id:articleWebView", "collect-link:https://example.com/next")
	app.WaitUntil(3*time.Second, func() bool {
		return len(app.OpenedURLs) == 1 && app.OpenedURLs[0] == "https://example.com/next"
	})
	app.PostMessage("id:articleWebView", "collect-link:javascript:alert(1)")
	app.Settle()
	if len(app.OpenedURLs) != 1 {
		t.Fatalf("unsafe link opened: %v", app.OpenedURLs)
	}
}

func TestRSSEnrichmentRendersExtractedHTMLInWebView(t *testing.T) {
	orig := fetchRSSArticle
	extractedText := "Extracted rich body with enough linked article text to replace the feed summary.\n\nSecond paragraph."
	extractedHTML := `<p>Extracted rich body with enough linked article text to replace the feed summary.</p><p>Second paragraph.</p><img src="https://example.com/p.png" alt="p">`
	fetchRSSArticle = func(_ context.Context, raw string) (rss.ExtractedArticle, error) {
		return rss.ExtractedArticle{Text: extractedText, HTML: extractedHTML}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRSS, ExternalID: "enrich-rich", Kind: model.KindArticle,
				Title: "Enriched Rich Story", Body: "short feed summary",
				URL: "https://example.com/rich", FeedURL: "https://example.com/feed.xml", Unread: true,
				SavedAt: time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC),
			}})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, HasWebView: true}),
	)
	waitText(t, app, "Enriched Rich Story")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:articleWebView") })
	web := app.Find("id:articleWebView").Web
	if !strings.Contains(web.Source.HTML, "Extracted rich body with enough linked article text") ||
		!strings.Contains(web.Source.HTML, "https://example.com/p.png") {
		t.Fatalf("webview did not switch to extracted HTML: %s", web.Source.HTML)
	}
}

func TestRSSDetailDoesNotReloadOnMarkReadStarOrUnrelatedEnrichment(t *testing.T) {
	orig := fetchRSSArticle
	extracted := "Second extracted body with enough linked text to replace the feed summary."
	fetchRSSArticle = func(_ context.Context, rawURL string) (rss.ExtractedArticle, error) {
		return rss.ExtractedArticle{Text: extracted, HTML: "<p>" + extracted + "</p>"}, nil
	}
	t.Cleanup(func() { fetchRSSArticle = orig })

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRSS, ExternalID: "rich-selected", Kind: model.KindArticle,
					Title: "Selected Rich Story", Body: "Selected summary",
					ContentHTML: "<p>Selected rich body</p>", URL: "https://example.com/selected",
					FeedURL: "https://example.com/feed.xml", HTMLChecked: true, Unread: true,
					SavedAt: time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC),
				},
				{
					Source: model.SourceRSS, ExternalID: "summary-other", Kind: model.KindArticle,
					Title: "Other Summary Story", Body: "Article URL: https://example.com/other",
					URL: "https://example.com/other", FeedURL: "https://example.com/feed.xml", Unread: true,
					SavedAt: time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC),
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, HasWebView: true}),
	)
	waitText(t, app, "Selected Rich Story")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:articleWebView") })
	initial := app.Find("id:articleWebView")
	webID := initial.ID
	initialHTML := initial.Web.Source.HTML

	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:" + extracted) })
	app.Settle()
	web := app.Find("id:articleWebView")
	if web.ID != webID {
		t.Fatalf("webview remounted after unrelated enrichment: id %v -> %v", webID, web.ID)
	}
	if web.Web.Source.HTML != initialHTML {
		t.Fatal("webview source changed after unrelated enrichment")
	}

	app.Press("id:starToggle")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:已星标") })
	app.Settle()
	web = app.Find("id:articleWebView")
	if web.ID != webID || web.Web.Source.HTML != initialHTML {
		t.Fatalf("webview reloaded after star toggle: id=%v", web.ID)
	}

	app.Press("id:items >> text:Selected Rich Story")
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		for _, it := range st.Items() {
			if it.Key() == "rss:rich-selected" {
				return !it.Unread
			}
		}
		return false
	})
	app.Settle()
	web = app.Find("id:articleWebView")
	if web.ID != webID || web.Web.Source.HTML != initialHTML {
		t.Fatalf("webview reloaded after mark read: id=%v", web.ID)
	}

	app.Press("id:items >> text:Other Summary Story")
	app.WaitUntil(3*time.Second, func() bool {
		return strings.Contains(app.Find("id:articleWebView").Web.Source.HTML, extracted)
	})
}

func TestAllItemsFastScrollShowsRowsAtDeepOffset(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			base := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
			var items []model.Item
			for i := 0; i < 60; i++ {
				items = append(items, model.Item{
					Source: model.SourceRSS, ExternalID: fmt.Sprintf("item-%02d", i), Kind: model.KindArticle,
					Title: fmt.Sprintf("Scroll Item %02d", i), Body: fmt.Sprintf("scroll body %02d", i),
					URL: fmt.Sprintf("https://example.com/%02d", i), FeedURL: "https://example.com/feed.xml", Unread: true,
					SavedAt: base.Add(-time.Duration(i) * time.Minute),
				})
			}
			st.Upsert(items)
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "Scroll Item 00")
	app.Press("id:chipTabs >> text:全部")
	waitText(t, app, "全部条目")
	app.Scroll("id:items", 5000)
	app.Settle()
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:Scroll Item 59") })
	app.Press("id:items >> text:Scroll Item 59")
	waitStoredItem(t, app, dataDir, "rss:item-59", func(it model.Item) bool { return !it.Unread })
}

func TestDeleteRSSFeedRemovesUnstarredRelatedArticles(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		base := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRSS, ExternalID: "a-legacy", Kind: model.KindArticle,
					Title: "Feed A Legacy Story", Body: "a", Container: "Feed A",
					HTMLChecked: true, Unread: true, SavedAt: base,
				},
				{
					Source: model.SourceRSS, ExternalID: "a-starred", Kind: model.KindArticle,
					Title: "Feed A Starred Story", Body: "a", Container: "Feed A",
					FeedURL: "https://example.com/a.xml", HTMLChecked: true, Unread: true,
					Starred: true, SavedAt: base.Add(-10 * time.Minute),
				},
				{
					Source: model.SourceRSS, ExternalID: "a-old", Kind: model.KindArticle,
					Title: "Feed A Old Story", Body: "a", Container: "Feed A",
					FeedURL: "https://example.com/a.xml", HTMLChecked: true, Unread: true,
					SavedAt: base.Add(-30 * time.Minute),
				},
				{
					Source: model.SourceRSS, ExternalID: "b-1", Kind: model.KindArticle,
					Title: "Feed B Story", Body: "b", Container: "Feed B",
					FeedURL: "https://example.com/b.xml", HTMLChecked: true, Unread: true,
					SavedAt: base.Add(-2 * time.Hour),
				},
				{
					Source: model.SourceRaindrop, ExternalID: "r-1", Kind: model.KindLink,
					Title: "Other Source Story", Body: "r", Unread: true,
					SavedAt: base.Add(-3 * time.Hour),
				},
			})

			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds: []feedSettings{
				{URL: "https://example.com/a.xml", Title: "Feed A"},
				{URL: "https://example.com/b.xml", Title: "Feed B"},
			},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "Feed A Legacy Story")
	openSettingsPane(t, app, "rss")
	waitText(t, app, "Feed A")
	app.Press("id:deleteFeed-0")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已删除订阅：https://example.com/a.xml")
	})
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		items := st.Items()
		if len(items) != 3 {
			return false
		}
		kept := map[string]bool{}
		for _, it := range items {
			kept[it.Key()] = true
		}
		return kept["rss:a-starred"] && kept["rss:b-1"] && kept["raindrop:r-1"]
	})
	app.Press("id:closeSettings")
	waitText(t, app, "Feed A Starred Story")
	if app.Exists("text:Feed A Legacy Story") || app.Exists("text:Feed A Old Story") {
		t.Fatal("unstarred feed articles remain in UI")
	}
}

func TestFreshInstallDemoHasNoRSSItems(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		items := st.Items()
		if len(items) == 0 {
			return false
		}
		for _, it := range items {
			if it.Source == model.SourceRSS {
				return false
			}
		}
		return true
	})
}

func TestStartupReconcileRemovesOrphanLegacyRSS(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		base := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRSS, ExternalID: "orphan", Kind: model.KindArticle,
					Title: "旧订阅孤儿文章", Body: "old", Container: "旧订阅", Unread: true, SavedAt: base,
				},
				{
					Source: model.SourceRSS, ExternalID: "orphan-starred", Kind: model.KindArticle,
					Title: "旧订阅星标文章", Body: "starred", Container: "旧订阅",
					Starred: true, Unread: true, SavedAt: base.Add(-time.Minute),
				},
				{
					Source: model.SourceRaindrop, ExternalID: "kept", Kind: model.KindLink,
					Title: "保留收藏", Body: "keep", Unread: true, SavedAt: base.Add(-2 * time.Minute),
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	waitText(t, app, "保留收藏")
	waitText(t, app, "旧订阅星标文章")
	if app.Exists("text:旧订阅孤儿文章") {
		t.Fatal("orphan legacy RSS item still visible after startup reconcile")
	}
}

func TestDeleteRSSFeedMatchesResolvedContainer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Doc Feed Title</title><item><title>Resolved Feed Story</title><link>https://example.com/resolved</link><guid>resolved-1</guid><pubDate>Mon, 15 Dec 2026 08:00:00 +0000</pubDate><description>resolved body</description></item></channel></rss>`)
	}))
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: srv.URL}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:syncRSSBtn")
	waitText(t, app, "Resolved Feed Story")
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		return err == nil && len(s.Feeds) == 1 && s.Feeds[0].Container == "Doc Feed Title"
	})
	openSettingsPane(t, app, "rss")
	app.Press("id:deleteFeed-0")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("text:已删除订阅：" + srv.URL)
	})
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		for _, it := range st.Items() {
			if it.Key() == "rss:resolved-1" {
				return false
			}
		}
		return true
	})
}

func TestTelegramImageDownloadsHDOnSelection(t *testing.T) {
	full := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 9, 8, 7}
	var thumbCalls, originalCalls atomic.Int32
	origFetch := telegramOriginalFetch
	telegramOriginalFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		originalCalls.Add(1)
		return nil, errors.New("should not fetch original separately")
	}
	t.Cleanup(func() { telegramOriginalFetch = origFetch })

	app, dataDir := startTelegramThumbApp(t, "201", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
		thumbCalls.Add(1)
		if msgID != 201 {
			t.Fatalf("media fetch msgID = %d, want 201", msgID)
		}
		return full, nil
	})
	app.Press("text:TG 图片条目")
	fullPath := filepath.Join(dataDir, "media", "telegram-201-full.jpg")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "201") == fullPath })
	if got := thumbCalls.Load(); got != 1 {
		t.Fatalf("media fetch calls = %d, want 1", got)
	}
	if got := originalCalls.Load(); got != 0 {
		t.Fatalf("separate original fetch calls = %d, want 0", got)
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("image file mode = %o, want 600", perm)
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(full) {
		t.Fatalf("image contents = %q, want stub bytes", data)
	}
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	if app.Exists("id:loadOriginal") {
		t.Fatal("HD image still offers load-original button")
	}
}

func TestTelegramLegacyThumbAutoUpgradesToOriginal(t *testing.T) {
	full := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 9, 8, 7}
	var calls atomic.Int32
	origFetch := telegramOriginalFetch
	telegramOriginalFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
		calls.Add(1)
		if msgID != 202 {
			t.Fatalf("original fetch msgID = %d, want 202", msgID)
		}
		return full, nil
	}
	t.Cleanup(func() { telegramOriginalFetch = origFetch })

	app, dataDir := startTelegramThumbApp(t, "202", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		return nil, errors.New("unexpected thumb fetch")
	}, true)
	app.Press("text:TG 图片条目")
	fullPath := filepath.Join(dataDir, "media", "telegram-202-full.jpg")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "202") == fullPath })
	if got := calls.Load(); got != 1 {
		t.Fatalf("original fetch calls = %d, want 1", got)
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(full) {
		t.Fatalf("original contents = %q, want stub bytes", data)
	}
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
	if app.Exists("id:loadOriginal") {
		t.Fatal("upgraded image still offers load-original button")
	}
}

func TestTelegramLegacyThumbUpgradeErrorShowsAndRetries(t *testing.T) {
	full := []byte("full-image-bytes")
	var calls atomic.Int32
	origFetch := telegramOriginalFetch
	telegramOriginalFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("stub boom")
		}
		return full, nil
	}
	t.Cleanup(func() { telegramOriginalFetch = origFetch })

	app, dataDir := startTelegramThumbApp(t, "203", func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		return nil, errors.New("unexpected thumb fetch")
	}, true)
	app.Press("text:TG 图片条目")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("text:加载原图失败：stub boom") })
	thumbPath := filepath.Join(dataDir, "media", "telegram-203.jpg")
	if got := storedMediaLocalPath(dataDir, "203"); got != thumbPath {
		t.Fatalf("LocalPath after error = %q, want thumb %q", got, thumbPath)
	}
	if !app.Exists("id:loadOriginal") {
		t.Fatal("retry button missing after error")
	}

	app.Press("id:loadOriginal")
	app.WaitUntil(3*time.Second, func() bool {
		return storedMediaLocalPath(dataDir, "203") == filepath.Join(dataDir, "media", "telegram-203-full.jpg")
	})
	if got := calls.Load(); got != 2 {
		t.Fatalf("original fetch calls = %d, want 2", got)
	}
}

func startTelegramReconcileTestApp(t *testing.T, build func(mediaDir string) []model.Item, reconcile func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []model.Item) (telegramsrc.TelegramReconcile, error)) (*nsgotest.App, string) {
	t.Helper()
	origReconcile := telegramReconcile
	telegramReconcile = reconcile
	t.Cleanup(func() { telegramReconcile = origReconcile })
	origLive := telegramLiveFetch
	telegramLiveFetch = func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		return nil, watermark, nil
	}
	t.Cleanup(func() { telegramLiveFetch = origLive })
	origMany := telegramThumbFetchMany
	telegramThumbFetchMany = func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []int) (map[int][]byte, error) {
		return map[int][]byte{}, nil
	}
	t.Cleanup(func() { telegramThumbFetchMany = origMany })

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		mediaDir := filepath.Join(dataDir, "media")
		_ = os.MkdirAll(mediaDir, 0o700)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert(build(mediaDir))
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 123456, FeedsSeeded: true})
		if storage, err := telegramsrc.NewEncryptedSessionStorage(filepath.Join(dataDir, "telegram.session"), key); err == nil {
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
	waitText(t, app, "COLLECT")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	return app, dataDir
}

func TestTelegramSyncReconcilesEditsAndDeletions(t *testing.T) {
	base := time.Unix(1700000000, 0)
	var delFile, mediaFile string
	app, dataDir := startTelegramReconcileTestApp(t, func(mediaDir string) []model.Item {
		delFile = filepath.Join(mediaDir, "telegram-102.jpg")
		mediaFile = filepath.Join(mediaDir, "telegram-103.jpg")
		_ = os.WriteFile(delFile, []byte("del"), 0o600)
		_ = os.WriteFile(mediaFile, []byte("old"), 0o600)
		return []model.Item{
			{Source: model.SourceTelegram, ExternalID: "101", Kind: model.KindText, Title: "旧标题", Body: "old body", Unread: true, Starred: true, SavedAt: base, SyncedAt: base},
			{Source: model.SourceTelegram, ExternalID: "102", Kind: model.KindImage, Title: "将被移除", Body: "bye", Unread: true, SavedAt: base, SyncedAt: base, Media: []model.Media{{MIME: "image/jpeg", LocalPath: delFile}}},
			{Source: model.SourceTelegram, ExternalID: "103", Kind: model.KindImage, Title: "媒体改图", Body: "pic", Unread: true, SavedAt: base, SyncedAt: base, Media: []model.Media{{MIME: "image/jpeg", Width: 10, Height: 10, LocalPath: mediaFile}}},
			{Source: model.SourceTelegram, ExternalID: "104", Kind: model.KindText, Title: "保持不变", Body: "same", Unread: true, SavedAt: base, SyncedAt: base},
			{Source: model.SourceRaindrop, ExternalID: "r-1", Kind: model.KindArticle, Title: "非 TG 条目", Body: "x", Unread: true, SavedAt: base, SyncedAt: base},
		}
	}, func(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, existing []model.Item) (telegramsrc.TelegramReconcile, error) {
		updated := model.Item{Source: model.SourceTelegram, ExternalID: "101", Kind: model.KindText, Title: "新标题", Body: "new body", Container: "Telegram Saved Messages"}
		updatedMedia := model.Item{Source: model.SourceTelegram, ExternalID: "103", Kind: model.KindImage, Title: "媒体改图", Body: "pic", Container: "Telegram Saved Messages", Media: []model.Media{{MIME: "image/png", Width: 20, Height: 20}}}
		return telegramsrc.TelegramReconcile{
			Updated:      []model.Item{updated, updatedMedia},
			Deleted:      []string{"telegram:102"},
			MediaChanged: []string{"telegram:103"},
		}, nil
	})
	waitText(t, app, "Telegram 同步完成：共 0 条，新增 0 条，更新 2 条，移除 1 条。")

	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		byKey := map[string]model.Item{}
		for _, it := range st.Items() {
			byKey[it.Key()] = it
		}
		it101, ok101 := byKey["telegram:101"]
		_, ok102 := byKey["telegram:102"]
		it103, ok103 := byKey["telegram:103"]
		return ok101 && it101.Title == "新标题" && it101.Body == "new body" && it101.Starred && it101.Unread &&
			!ok102 && ok103 && it103.Media[0].MIME == "image/png" && it103.Media[0].LocalPath == "" &&
			len(byKey) == 4
	})
	if _, err := os.Stat(delFile); !os.IsNotExist(err) {
		t.Fatalf("deleted item cached media still present: %v", err)
	}
	if _, err := os.Stat(mediaFile); !os.IsNotExist(err) {
		t.Fatalf("media-changed cached file still present: %v", err)
	}
}

func TestTelegramSyncReconcileErrorKeepsSyncSuccess(t *testing.T) {
	base := time.Unix(1700000000, 0)
	app, _ := startTelegramReconcileTestApp(t, func(string) []model.Item {
		return []model.Item{
			{Source: model.SourceTelegram, ExternalID: "101", Kind: model.KindText, Title: "保留", Body: "keep", Unread: true, SavedAt: base, SyncedAt: base},
		}
	}, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []model.Item) (telegramsrc.TelegramReconcile, error) {
		return telegramsrc.TelegramReconcile{}, errors.New("stub boom")
	})
	waitText(t, app, "Telegram 同步完成：共 0 条，新增 0 条。（消息对账失败：stub boom）")
	waitText(t, app, "保留")
}

func startTelegramQRTestApp(t *testing.T) *nsgotest.App {
	t.Helper()
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 123456, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{secretTelegramAPIHash: "hash-secret"}),
	)
	waitText(t, app, "COLLECT")
	openSettingsPane(t, app, "telegram")
	return app
}

func TestTelegramQRLoginFlowWithPassword(t *testing.T) {
	const qrDataURL = "data:image/png;base64,iVBORw0KGgo="
	orig := telegramQRAuth
	var gotHash string
	proceed := make(chan struct{})
	var once sync.Once
	advance := func() { once.Do(func() { close(proceed) }) }
	t.Cleanup(advance)
	telegramQRAuth = func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, show func(string) error, password func(context.Context) (string, error)) error {
		gotHash = apiHash
		if err := show(qrDataURL); err != nil {
			return err
		}
		select {
		case <-proceed:
		case <-ctx.Done():
			return ctx.Err()
		}
		pw, err := password(ctx)
		if err != nil {
			return err
		}
		if pw != "secret-pw" {
			return fmt.Errorf("unexpected password %q", pw)
		}
		return nil
	}
	t.Cleanup(func() { telegramQRAuth = orig })

	app := startTelegramQRTestApp(t)
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRLoginBtn") })
	app.Press("id:telegramQRLoginBtn")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRImage") })
	waitText(t, app, "用已登录的 Telegram 扫描二维码（Telegram → 设置 → 设备 → 关联设备）。")
	if gotHash != "hash-secret" {
		t.Fatalf("qr auth apiHash = %q, want hash-secret", gotHash)
	}
	advance()
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramPassword") })
	app.Type("id:telegramPassword", "secret-pw")
	app.Press("id:submitTelegramPassword")
	waitText(t, app, "Telegram 登录成功。点「同步」或下次打开时将增量补齐 Saved Messages。")
	if app.Exists("id:telegramQRImage") {
		t.Fatal("QR image should hide after login")
	}
}

func TestTelegramQRLoginClearsStaleSession(t *testing.T) {
	orig := telegramQRAuth
	t.Cleanup(func() { telegramQRAuth = orig })
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{TelegramAPIID: 123456, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{secretTelegramAPIHash: "hash-secret"}),
	)
	waitText(t, app, "COLLECT")
	stale := filepath.Join(dataDir, "telegram.session")
	if err := os.WriteFile(stale, []byte("stale-encrypted-session"), 0o600); err != nil {
		t.Fatal(err)
	}
	var called atomic.Bool
	telegramQRAuth = func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, show func(string) error, password func(context.Context) (string, error)) error {
		called.Store(true)
		if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stale session file still exists: %v", err)
		}
		if err := storage.StoreSession(ctx, []byte("unauthorized")); err != nil {
			return err
		}
		if err := show("data:image/png;base64,iVBORw0KGgo="); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	openSettingsPane(t, app, "telegram")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRLoginBtn") })
	app.Press("id:telegramQRLoginBtn")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRImage") })
	if !called.Load() {
		t.Fatal("qr auth was not called")
	}
	app.Press("id:cancelTelegramLogin")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRLoginBtn") })
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled login left session file: %v", err)
	}
}

func TestTelegramQRLoginCancel(t *testing.T) {
	orig := telegramQRAuth
	telegramQRAuth = func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, show func(string) error, password func(context.Context) (string, error)) error {
		if err := show("data:image/png;base64,iVBORw0KGgo="); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	t.Cleanup(func() { telegramQRAuth = orig })

	app := startTelegramQRTestApp(t)
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRLoginBtn") })
	app.Press("id:telegramQRLoginBtn")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRImage") })
	app.Press("id:cancelTelegramLogin")
	waitText(t, app, "已取消 Telegram 登录。")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:telegramQRImage") })
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:telegramQRLoginBtn") })
}

func TestTelegramQRDataURL(t *testing.T) {
	token := qrlogin.NewToken([]byte("hello-token"), int(time.Now().Add(time.Minute).Unix()))
	dataURL, err := telegramQRDataURL(token)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		t.Fatalf("data URL prefix = %q", dataURL[:min(len(dataURL), len(prefix))])
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, prefix))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != b.Dy() || b.Dx() < 100 {
		t.Fatalf("QR bounds = %v", b)
	}
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			if r>>8 < 128 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX-minX+1 < b.Dx()*3/4 || maxY-minY+1 < b.Dy()*3/4 {
		t.Fatalf("QR dark area %dx%d does not fill canvas %v", maxX-minX+1, maxY-minY+1, b)
	}
}

func TestListFirstEntranceStaggersRows(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.ManualFrames(),
	)
	for i := 0; i < 30 && len(app.Query("id:listRow")) < 2; i++ {
		app.Advance(16 * time.Millisecond)
	}
	if rows := len(app.Query("id:listRow")); rows < 2 {
		t.Fatalf("visible rows = %d, want at least 2", rows)
	}
	app.Advance(100 * time.Millisecond)
	first := app.Animated("id:listRow >> nth=0")
	second := app.Animated("id:listRow >> nth=1")
	if first.Opacity >= 1 || first.Opacity <= 0 {
		t.Fatalf("first row opacity mid-entrance = %v, want between 0 and 1", first.Opacity)
	}
	if second.Transform.TranslateY <= 0 {
		t.Fatalf("second row translateY = %v, want delayed start still offset", second.Transform.TranslateY)
	}
	app.Advance(2 * time.Second)
	first = app.Animated("id:listRow >> nth=0")
	second = app.Animated("id:listRow >> nth=1")
	if first.Opacity != 1 || second.Opacity != 1 || second.Transform.TranslateY != 0 {
		t.Fatalf("after entrance first=%+v second=%+v", first, second)
	}
}

func TestOffloadedContentRendersInDetail(t *testing.T) {
	var dataDir string
	body := strings.Repeat("长正文段落。", 300)
	extractedHTML := "<p>" + body + "</p>"
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceRSS, ExternalID: "offload-1", Kind: model.KindArticle,
				Title: "Offloaded Story", Body: body, ExtractedHTML: extractedHTML,
				FullText: true, HTMLChecked: true, FullTextChecked: true,
				URL: "https://example.com/offload", FeedURL: "https://example.com/feed.xml", Unread: true,
				SavedAt: time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC),
			}})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			Feeds:       []feedSettings{{URL: "https://example.com/feed.xml", Title: "Feed"}},
			FeedsSeeded: true,
		})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, HasWebView: true}),
	)
	waitText(t, app, "Offloaded Story")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:articleWebView") })
	web := app.Find("id:articleWebView").Web
	if !strings.Contains(web.Source.HTML, "长正文段落。长正文段落。") {
		t.Fatalf("webview missing offloaded content: %d chars", len(web.Source.HTML))
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "<p>") || len(raw) >= len(body) {
		t.Fatalf("items.json kept offloaded content inline: %d bytes", len(raw))
	}
}

func TestDetailTextItemHidesOpenOriginalAndEmptyNotice(t *testing.T) {
	textTitle := "跑题一下，今天试了试 qwen3-asr 的效果，0.7B 4bit，只占用1.2G内存，配合上gemini flash lite 润色/翻译/改写，中英文混杂输入我感觉已经不输typeless了，效果好到不敢相信，强推"
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			base := time.Date(2026, 6, 10, 22, 7, 0, 0, time.Local)
			st.Upsert([]model.Item{
				{
					Source: model.SourceTelegram, ExternalID: "asr-1", Kind: model.KindText,
					Title: textTitle, Body: textTitle, Author: "SID", Starred: true, Unread: true,
					SavedAt: base, SyncedAt: base,
				},
				{
					Source: model.SourceTelegram, ExternalID: "link-1", Kind: model.KindLink,
					Title: "只带链接没有摘要", URL: "https://example.com/no-body", Unread: true,
					SavedAt: base.Add(-time.Minute), SyncedAt: base,
				},
			})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:starToggle") })
	if app.Exists("id:openOriginal") || app.Exists("role:button 打开原文") {
		t.Fatal("text-only item without a URL should not offer 打开原文")
	}
	if app.Exists("text:这条来源没有提供正文摘要。点「打开原文」阅读全文。") {
		t.Fatal("text-only item should not claim its body is missing or ask to open the original")
	}
	if !app.Exists("id:starToggle") || !app.Exists("id:deleteItem") {
		t.Fatal("detail toolbar should keep star and delete actions")
	}

	app.Press("text:只带链接没有摘要")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("id:openOriginal") &&
			app.Exists("text:这条来源没有提供正文摘要。点「打开原文」阅读全文。")
	})
}

func TestMobileDetailTextItemHidesCopyAndOpenLinks(t *testing.T) {
	title := "只有一条纯文本消息"
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "text-1", Kind: model.KindText,
				Title: title, Body: title, Author: "SID", Unread: true,
				SavedAt:  time.Date(2026, 6, 10, 22, 7, 0, 0, time.Local),
				SyncedAt: time.Date(2026, 6, 10, 22, 7, 0, 0, time.Local),
			}})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	app.Press("text:" + title)
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:starToggle") })
	if app.Exists("id:openOriginal") {
		t.Fatal("text-only item should not show 打开原文 on mobile")
	}
	if len(app.Query("role:button 复制链接")) != 0 {
		t.Fatal("text-only item should not show 复制链接 on mobile")
	}
	if app.Exists("text:这条来源没有提供正文摘要。点「打开原文」阅读全文。") {
		t.Fatal("text-only item should not show the missing-summary notice")
	}
}

func TestFilteringLargeListResetsScrollToTop(t *testing.T) {
	title := "跑题一下，今天试了试 qwen3-asr 的效果，0.7B 4bit，只占用1.2G内存，配合上gemini flash lite 润色/翻译/改写，中英文混杂输入我感觉已经不输typeless了，效果好到不敢相信，强推"
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			base := time.Date(2026, 6, 10, 22, 7, 0, 0, time.Local)
			items := []model.Item{
				{Source: model.SourceTelegram, ExternalID: "top-0", Kind: model.KindText, Title: "Top item A", Body: "body a", Unread: true, SavedAt: base.Add(time.Hour), SyncedAt: base},
				{Source: model.SourceTelegram, ExternalID: "top-1", Kind: model.KindText, Title: "Top item B", Body: "body b", Unread: true, SavedAt: base.Add(2 * time.Hour), SyncedAt: base},
				{Source: model.SourceTelegram, ExternalID: "asr-1", Kind: model.KindText, Title: title, Body: title, Author: "SID", Starred: true, Unread: true, SavedAt: base, SyncedAt: base},
			}
			for i := 0; i < 4094; i++ {
				items = append(items, model.Item{
					Source: model.SourceTelegram, ExternalID: fmt.Sprintf("fill-%d", i), Kind: model.KindText,
					Title: fmt.Sprintf("Filler item %d", i), Body: fmt.Sprintf("body %d", i), Unread: true,
					SavedAt: base.Add(-time.Duration(i+1) * time.Minute), SyncedAt: base,
				})
			}
			st.Upsert(items)
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1596, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Type("id:search", "q")
	app.Settle()
	matches := app.Query("id:items >> text:" + title)
	if len(matches) == 0 {
		t.Fatal("filtered row missing from list")
	}
	if y := matches[0].Bounds().Origin.Y; y > 250 {
		t.Fatalf("filtered row top = %v, want near the top of the list (blank space above)", y)
	}
}

func TestSelectingUnreadInLargeListKeepsRowsAtTop(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			base := time.Date(2026, 6, 10, 22, 7, 0, 0, time.Local)
			items := []model.Item{
				{Source: model.SourceTelegram, ExternalID: "top-0", Kind: model.KindText, Title: "Top item A", Body: "body a", Unread: true, SavedAt: base.Add(time.Hour), SyncedAt: base},
				{Source: model.SourceTelegram, ExternalID: "top-1", Kind: model.KindText, Title: "Top item B", Body: "body b", Unread: true, SavedAt: base.Add(2 * time.Hour), SyncedAt: base},
			}
			for i := 0; i < 4095; i++ {
				items = append(items, model.Item{
					Source: model.SourceTelegram, ExternalID: fmt.Sprintf("fill-%d", i), Kind: model.KindText,
					Title: fmt.Sprintf("Filler item %d", i), Body: fmt.Sprintf("body %d", i), Unread: true,
					SavedAt: base.Add(-time.Duration(i+1) * time.Minute), SyncedAt: base,
				})
			}
			st.Upsert(items)
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1596, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:items >> text:Top item B")
	app.WaitUntil(3*time.Second, func() bool {
		return len(app.Query("id:items >> text:Top item B")) == 0 && app.Exists("text:body b")
	})
	app.Settle()
	matches := app.Query("id:items >> text:Top item A")
	if len(matches) == 0 {
		t.Fatal("next unread row missing from list")
	}
	if y := matches[0].Bounds().Origin.Y; y > 250 {
		t.Fatalf("next unread row top = %v, want near the top of the list (blank space above)", y)
	}
}

func TestDesktopSettingsCloseButtonSitsAboveScroll(t *testing.T) {
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	closeBtn := app.Find("id:closeSettings").Bounds()
	scroll := app.Find("id:settingsScroll").Bounds()
	if closeBtn.Origin.Y+closeBtn.Size.Height > scroll.Origin.Y {
		t.Fatalf("close button %v overlaps scroll content %v", closeBtn, scroll)
	}
	app.Press("id:settingsTab-rss")
	waitText(t, app, "定时轮询")
	if app.Find("id:closeSettings").Bounds() != closeBtn {
		t.Fatal("close button should stay in the fixed pane header")
	}
	app.Press("id:closeSettings")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:settingsDialog") })
}
