package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/model"
	telegramsrc "collect/internal/sources/telegram"
	"collect/internal/store"
)

func TestCachedTelegramLinkThumbRecoveredOnStartup(t *testing.T) {
	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		_ = os.MkdirAll(filepath.Join(dataDir, "media"), 0o700)
		if err := os.WriteFile(filepath.Join(dataDir, "media", "telegram-10109.jpg"), []byte{0xff, 0xd8, 0xff, 0xd9}, 0o600); err != nil {
			t.Fatal(err)
		}
		if st, err := store.Open(filepath.Join(dataDir, "items.json")); err == nil {
			st.Upsert([]model.Item{{
				Source: model.SourceTelegram, ExternalID: "10109", Kind: model.KindLink,
				Title: "缓存链接预览", Body: "链接正文", URL: "https://x.com/a/status/10109", Unread: true,
				SavedAt: time.Unix(1700000100, 0), SyncedAt: time.Unix(1700000100, 0),
				Media: []model.Media{{MIME: "image/jpeg", Width: 2048, Height: 1152}},
			}})
			_ = st.Close()
		}
		_ = saveSettings(filepath.Join(dataDir, "settings.json"), settings{Feeds: []feedSettings{}, FeedsSeeded: true})
		return Root(cx)
	}
	app := nsgotest.Start(t, root, nsgotest.Size(1240, 800), nsgotest.Idiom(core.IdiomDesktop))
	waitText(t, app, "缓存链接预览")
	if dataDir == "" {
		t.Fatal("Root wrapper did not capture DataDir")
	}
	want := filepath.Join(dataDir, "media", "telegram-10109.jpg")
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "10109") == want })
	if got := storedMediaLocalPath(dataDir, "10109"); got != want {
		t.Fatalf("LocalPath = %q, want %q", got, want)
	}
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:itemImage") })
}

func TestTelegramLinkThumbDownloadsWhileSyncRuns(t *testing.T) {
	items := []model.Item{
		{
			Source: model.SourceRaindrop, ExternalID: "head-1", Kind: model.KindArticle,
			Title: "头条目", Body: "x", URL: "https://example.com/head", Unread: true,
			SavedAt: time.Unix(1700000000, 0), SyncedAt: time.Unix(1700000000, 0),
		},
		{
			Source: model.SourceTelegram, ExternalID: "10115", Kind: model.KindLink,
			Title: "Thilon on X", Body: "https://x.com/thilon/status/1", URL: "https://x.com/thilon/status/1", Unread: true,
			SavedAt: time.Unix(1700000200, 0), SyncedAt: time.Unix(1700000200, 0),
			Media: []model.Media{{MIME: "image/jpeg", Width: 2048, Height: 1152}},
		},
	}
	syncEntered := make(chan struct{})
	releaseSync := make(chan struct{})
	var enteredOnce sync.Once
	live := func(ctx context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
		enteredOnce.Do(func() { close(syncEntered) })
		select {
		case <-releaseSync:
		case <-ctx.Done():
		}
		return nil, watermark, nil
	}
	t.Cleanup(func() {
		select {
		case <-releaseSync:
		default:
			close(releaseSync)
		}
	})
	app, dataDir := startTelegramSessionApp(t, items, live, func(ctx context.Context, _ int, _ string, _ *telegramsrc.EncryptedSessionStorage, _ int) ([]byte, error) {
		select {
		case <-syncEntered:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
			return []byte{0x89, 'P', 'N', 'G'}, nil
		}
	})
	select {
	case <-syncEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("telegram sync did not start")
	}
	app.WaitUntil(3*time.Second, func() bool { return storedMediaLocalPath(dataDir, "10115") != "" })
	if got := storedMediaLocalPath(dataDir, "10115"); got == "" {
		t.Fatal("link thumbnail was not downloaded while sync was running")
	}
}

func TestTelegramSyncDoesNotWaitForReconcile(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	app, _ := startTelegramReconcileTestApp(t, func(string) []model.Item {
		base := time.Unix(1700000000, 0)
		return []model.Item{
			{Source: model.SourceTelegram, ExternalID: "101", Kind: model.KindText, Title: "旧标题", Body: "old", Unread: true, SavedAt: base, SyncedAt: base},
			{Source: model.SourceTelegram, ExternalID: "102", Kind: model.KindText, Title: "将被移除", Body: "bye", Unread: true, SavedAt: base, SyncedAt: base},
		}
	}, func(context.Context, int, string, *telegramsrc.EncryptedSessionStorage, []model.Item) (telegramsrc.TelegramReconcile, error) {
		close(entered)
		<-release
		return telegramsrc.TelegramReconcile{
			Updated: []model.Item{{
				Source: model.SourceTelegram, ExternalID: "101", Kind: model.KindText,
				Title: "新标题", Body: "new", Container: "Telegram Saved Messages",
			}},
			Deleted: []string{"telegram:102"},
		}, nil
	})
	app.WaitUntil(3*time.Second, func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	waitText(t, app, "Telegram 同步完成：共 0 条，新增 0 条。")
	close(release)
	waitText(t, app, "Telegram 同步完成：共 0 条，新增 0 条，更新 1 条，移除 1 条。")
}
