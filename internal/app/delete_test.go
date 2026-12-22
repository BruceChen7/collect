package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/model"
	telegramsrc "collect/internal/sources/telegram"
	"collect/internal/store"
)

func TestCanDeleteTelegramRemote(t *testing.T) {
	cases := []struct {
		name     string
		item     model.Item
		loggedIn bool
		want     bool
	}{
		{name: "telegram logged in", item: model.Item{Source: model.SourceTelegram, ExternalID: "42"}, loggedIn: true, want: true},
		{name: "telegram trimmed id", item: model.Item{Source: model.SourceTelegram, ExternalID: " 42 "}, loggedIn: true, want: true},
		{name: "telegram logged out", item: model.Item{Source: model.SourceTelegram, ExternalID: "42"}, loggedIn: false, want: false},
		{name: "other source", item: model.Item{Source: model.SourceRaindrop, ExternalID: "42"}, loggedIn: true, want: false},
		{name: "non numeric id", item: model.Item{Source: model.SourceTelegram, ExternalID: "abc"}, loggedIn: true, want: false},
		{name: "zero id", item: model.Item{Source: model.SourceTelegram, ExternalID: "0"}, loggedIn: true, want: false},
		{name: "negative id", item: model.Item{Source: model.SourceTelegram, ExternalID: "-5"}, loggedIn: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canDeleteTelegramRemote(tc.item, tc.loggedIn); got != tc.want {
				t.Fatalf("canDeleteTelegramRemote = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTelegramDeleteRequest(t *testing.T) {
	req := telegramDeleteRequest([]int{401, 402})
	if !req.Revoke {
		t.Fatal("delete request should set Revoke")
	}
	if len(req.ID) != 2 || req.ID[0] != 401 || req.ID[1] != 402 {
		t.Fatalf("delete request ids = %v", req.ID)
	}
}

func TestTelegramDeleteUnavailableReason(t *testing.T) {
	item := model.Item{Source: model.SourceTelegram, ExternalID: "401"}
	if got := telegramDeleteUnavailableReason(item, false); got != "当前未登录 Telegram，只能删除本机副本；删除后无法恢复。" {
		t.Fatalf("logged-out reason = %q", got)
	}
	if got := telegramDeleteUnavailableReason(item, true); got != "该条目没有可删除的 Telegram 消息 ID，只能删除本机副本；删除后无法恢复。" {
		t.Fatalf("invalid-id reason = %q", got)
	}
}

func stubTelegramDelete(t *testing.T, fn func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, ids []int) error) {
	t.Helper()
	orig := telegramDeleteMessages
	telegramDeleteMessages = fn
	t.Cleanup(func() { telegramDeleteMessages = orig })
}

func offlineTelegramLive(_ context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
	return nil, watermark, errors.New("offline")
}

func failingTelegramThumb(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, int) ([]byte, error) {
	return nil, errors.New("stub thumb")
}

func startTelegramDeleteApp(t *testing.T, items []model.Item) (*nsgotest.App, string) {
	t.Helper()
	app, dataDir := startTelegramSessionApp(t, items, offlineTelegramLive, failingTelegramThumb)
	waitText(t, app, "Telegram 同步失败：offline")
	return app, dataDir
}

func writeCachedThumb(t *testing.T, dataDir, extID string) string {
	t.Helper()
	mediaDir := filepath.Join(dataDir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(mediaDir, "telegram-"+extID+".jpg")
	if err := os.WriteFile(path, []byte("thumb"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDeleteTelegramRemoteSuccessRemovesLocalAndThumb(t *testing.T) {
	var mu sync.Mutex
	var gotIDs []int
	var gotAPIID int
	stubTelegramDelete(t, func(_ context.Context, apiID int, _ string, _ *telegramsrc.EncryptedSessionStorage, ids []int) error {
		mu.Lock()
		defer mu.Unlock()
		gotAPIID = apiID
		gotIDs = append(gotIDs, ids...)
		return nil
	})
	items := []model.Item{{
		Source: model.SourceTelegram, ExternalID: "401", Kind: model.KindImage,
		Title: "TG 远程删除条目", Body: "tg body", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
		Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
	}}
	app, dataDir := startTelegramDeleteApp(t, items)
	writeCachedThumb(t, dataDir, "401")
	waitText(t, app, "TG 远程删除条目")
	app.Press("id:deleteItem")
	waitText(t, app, "删除 Telegram 消息")
	if !app.Exists("id:deleteLocalOnly") || !app.Exists("id:deleteLocalAndTelegram") {
		t.Fatal("telegram delete dialog missing remote choices")
	}
	app.Press("id:deleteLocalAndTelegram")
	waitText(t, app, "已从 Telegram 删除消息并移除本地条目。")
	mu.Lock()
	ids := append([]int(nil), gotIDs...)
	apiID := gotAPIID
	mu.Unlock()
	if apiID != 123456 {
		t.Fatalf("apiID = %d, want 123456", apiID)
	}
	if len(ids) != 1 || ids[0] != 401 {
		t.Fatalf("delete ids = %v, want [401]", ids)
	}
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		return len(st.Items()) == 0
	})
	if _, err := os.Stat(filepath.Join(dataDir, "media", "telegram-401.jpg")); !os.IsNotExist(err) {
		t.Fatalf("cached thumb still exists: %v", err)
	}
	waitText(t, app, "还没有选中条目")
}

func TestDeleteTelegramRemoteFailureKeepsLocalItem(t *testing.T) {
	stubTelegramDelete(t, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []int) error {
		return errors.New("boom")
	})
	items := []model.Item{{
		Source: model.SourceTelegram, ExternalID: "402", Kind: model.KindImage,
		Title: "TG 远程失败条目", Body: "tg body", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
		Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
	}}
	app, dataDir := startTelegramDeleteApp(t, items)
	writeCachedThumb(t, dataDir, "402")
	waitText(t, app, "TG 远程失败条目")
	app.Press("id:deleteItem")
	waitText(t, app, "删除 Telegram 消息")
	app.Press("id:deleteLocalAndTelegram")
	waitText(t, app, "Telegram 消息删除失败：boom；本地条目已保留。")
	st, err := store.Open(filepath.Join(dataDir, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	if items := st.Items(); len(items) != 1 || items[0].ExternalID != "402" {
		t.Fatalf("store items after failed remote delete = %+v", items)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "media", "telegram-402.jpg")); err != nil {
		t.Fatalf("cached thumb removed on failure: %v", err)
	}
	waitText(t, app, "TG 远程失败条目")
}

func TestDeleteTelegramSessionExpiredKeepsLocalItem(t *testing.T) {
	stubTelegramDelete(t, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []int) error {
		return errTelegramNotLoggedIn
	})
	items := []model.Item{{
		Source: model.SourceTelegram, ExternalID: "403", Kind: model.KindText,
		Title: "TG 会话失效条目", Body: "tg body", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
	}}
	app, _ := startTelegramDeleteApp(t, items)
	waitText(t, app, "TG 会话失效条目")
	app.Press("id:deleteItem")
	waitText(t, app, "删除 Telegram 消息")
	app.Press("id:deleteLocalAndTelegram")
	waitText(t, app, "Telegram 登录会话已失效，未删除本地条目；请重新登录后再试。")
	waitText(t, app, "TG 会话失效条目")
	waitText(t, app, "导入 Telegram 导出")
}

func TestDeleteTelegramLocalOnlyDoesNotCallRemote(t *testing.T) {
	var calls atomic.Int32
	stubTelegramDelete(t, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []int) error {
		calls.Add(1)
		return nil
	})
	items := []model.Item{{
		Source: model.SourceTelegram, ExternalID: "404", Kind: model.KindImage,
		Title: "TG 仅本地删除条目", Body: "tg body", Unread: true,
		SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
		Media: []model.Media{{MIME: "image/jpeg", Width: 90, Height: 90}},
	}}
	app, dataDir := startTelegramDeleteApp(t, items)
	writeCachedThumb(t, dataDir, "404")
	waitText(t, app, "TG 仅本地删除条目")
	app.Press("id:deleteItem")
	waitText(t, app, "删除 Telegram 消息")
	app.Press("id:deleteLocalOnly")
	waitText(t, app, "已删除条目。")
	if calls.Load() != 0 {
		t.Fatalf("remote delete called %d times, want 0", calls.Load())
	}
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		return len(st.Items()) == 0
	})
	if _, err := os.Stat(filepath.Join(dataDir, "media", "telegram-404.jpg")); !os.IsNotExist(err) {
		t.Fatalf("cached thumb still exists after local delete: %v", err)
	}
}

func TestDeleteTelegramWithoutLoginOnlyOffersLocal(t *testing.T) {
	root := func(cx *core.Scope) core.Node {
		dataDir := cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "405", Kind: model.KindText,
				Title: "TG 未登录删除条目", Body: "tg body", Unread: true,
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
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
	waitText(t, app, "COLLECT")
	waitText(t, app, "TG 未登录删除条目")
	app.Press("id:deleteItem")
	waitText(t, app, "删除条目")
	waitText(t, app, "当前未登录 Telegram，只能删除本机副本；删除后无法恢复。")
	if app.Exists("id:deleteLocalAndTelegram") {
		t.Fatal("remote delete option shown without login")
	}
	if app.Exists("id:deleteLocalOnly") {
		t.Fatal("telegram choice shown without remote availability")
	}
	app.Press("id:deleteConfirm")
	waitText(t, app, "已删除条目。")
	waitText(t, app, "还没有选中条目")
}

func TestDeleteNonTelegramMobileCancelAndConfirm(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(dataDir, 0o755)
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{
				{
					Source: model.SourceRaindrop, ExternalID: "del-1", Kind: model.KindLink,
					Title: "删除测试条目", Body: "a", URL: "https://example.com/del", Unread: true,
					SavedAt: time.Unix(1700000200, 0), SyncedAt: time.Unix(1700000200, 0),
				},
				{
					Source: model.SourceRSS, ExternalID: "keep-1", Kind: model.KindArticle,
					Title: "保留条目", Body: "b", URL: "https://example.com/keep", FeedURL: "https://example.com/feed.xml", Unread: true,
					SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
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
	app := nsgotest.Start(t, root, nsgotest.Size(390, 844))
	waitText(t, app, "收件箱")
	waitText(t, app, "删除测试条目")
	app.Press("text:删除测试条目")
	waitText(t, app, "收藏时间（来源侧）")

	app.Press("id:deleteItem")
	waitText(t, app, "删除条目")
	app.Key("Escape")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:deleteDialog") })
	st, err := store.Open(filepath.Join(dataDir, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	if items := st.Items(); len(items) != 2 {
		t.Fatalf("store items after escape cancel = %d, want 2", len(items))
	}

	app.Press("id:deleteItem")
	waitText(t, app, "删除条目")
	app.Press("id:deleteCancel")
	app.WaitUntil(3*time.Second, func() bool { return !app.Exists("id:deleteDialog") })
	if items := st.Items(); len(items) != 2 {
		t.Fatalf("store items after button cancel = %d, want 2", len(items))
	}

	app.Press("id:deleteItem")
	waitText(t, app, "删除条目")
	app.Press("id:deleteConfirm")
	waitText(t, app, "保留条目")
	waitText(t, app, "keep-1")
	app.WaitUntil(3*time.Second, func() bool {
		st, err := store.Open(filepath.Join(dataDir, "items.json"))
		if err != nil {
			return false
		}
		defer st.Close()
		items := st.Items()
		return len(items) == 1 && items[0].ExternalID == "keep-1"
	})
}

func TestShouldSeedDemoItems(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	if !shouldSeedDemoItems(path) {
		t.Fatal("missing store file should seed demo items")
	}
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if shouldSeedDemoItems(path) {
		t.Fatal("existing empty store must not reseed demo items")
	}
}
