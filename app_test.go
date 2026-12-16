package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"sync"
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
		os.Setenv("RAINDROP_TOKEN", "")
		os.Setenv("COLLECT_TELEGRAM_EXPORT", "")
		return m.Run()
	})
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
	want := settings{TelegramExportPath: "/tmp/telegram-export.json", TelegramAPIID: 123456, TelegramSyncCursor: 4821, TelegramSyncSeeded: true}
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
	if got != want {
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
	if err := saveSettings(path, settings{TelegramExportPath: "/tmp/export.json", TelegramAPIID: 42}); err != nil {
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
	want := settings{TelegramExportPath: "/tmp/export.json", TelegramAPIID: 42, TelegramSyncCursor: 99, TelegramSyncSeeded: true}
	if got != want {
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
