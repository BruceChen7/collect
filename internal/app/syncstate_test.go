package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"collect/internal/syncstate"
)

type fakeSyncWorker struct {
	mu           sync.Mutex
	authToken    string
	unauthorized bool
	rows         []syncstate.Batch
	nextID       int64
	received     []syncstate.Batch
}

func (f *fakeSyncWorker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/v1/batches" {
		http.NotFound(w, r)
		return
	}
	if f.unauthorized || r.Header.Get("Authorization") != "Bearer "+f.authToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	switch r.Method {
	case http.MethodGet:
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		var out []syncstate.Batch
		for _, b := range f.rows {
			if b.ID > after {
				out = append(out, b)
			}
		}
		cursor := after
		if len(out) > 0 {
			cursor = out[len(out)-1].ID
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"batches": out, "cursor": cursor})
	case http.MethodPost:
		var b syncstate.Batch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.received = append(f.received, b)
		dup := false
		for _, old := range f.rows {
			if old.DeviceID == b.DeviceID && old.Seq == b.Seq {
				dup = true
				break
			}
		}
		if !dup {
			f.nextID++
			b.ID = f.nextID
			f.rows = append(f.rows, b)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeSyncWorker) seedBatch(t *testing.T, deviceID string, seq int64, creds syncstate.Credentials, payload syncstate.BatchPayload) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	nonce, ct, err := syncstate.Encrypt(creds.EncKey, deviceID+"|"+strconv.FormatInt(seq, 10), data)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.rows = append(f.rows, syncstate.Batch{ID: f.nextID, DeviceID: deviceID, Seq: seq, Nonce: nonce, Ciphertext: ct})
}

func (f *fakeSyncWorker) batches() []syncstate.Batch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]syncstate.Batch(nil), f.rows...)
}

func (f *fakeSyncWorker) posted() []syncstate.Batch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]syncstate.Batch(nil), f.received...)
}

func decryptBatch(t *testing.T, creds syncstate.Credentials, b syncstate.Batch) syncstate.BatchPayload {
	t.Helper()
	plain, err := syncstate.Decrypt(creds.EncKey, b.DeviceID+"|"+strconv.FormatInt(b.Seq, 10), b.Nonce, b.Ciphertext)
	if err != nil {
		t.Fatalf("decrypt batch %+v: %v", b, err)
	}
	var payload syncstate.BatchPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func openSyncPane(t *testing.T, app *nsgotest.App) {
	t.Helper()
	app.Press("id:settingsButton")
	waitText(t, app, "Raindrop Test token")
	app.Press("id:settingsTab-sync")
	waitText(t, app, "Worker 地址")
}

func containsText(app *nsgotest.App, substr string) bool {
	for _, s := range app.Texts() {
		if strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

func waitContainsText(t *testing.T, app *nsgotest.App, substr string) {
	t.Helper()
	app.WaitUntil(3*time.Second, func() bool { return containsText(app, substr) })
}

func TestSyncSettingsConfigureCopyAndClear(t *testing.T) {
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
	openSyncPane(t, app)
	waitText(t, app, "未配置")
	if app.Enabled("id:syncNow") {
		t.Fatal("sync now should be disabled before configuration")
	}

	app.Press("id:syncGenerateKey")
	app.Press("id:syncCopyKey")
	var key string
	app.WaitUntil(3*time.Second, func() bool {
		if n, err := syncstate.NormalizeKey(app.Clipboard); err == nil && len(n) == 43 {
			key = n
			return true
		}
		return false
	})
	app.Type("id:syncWorkerURL", "https://sync.example.com/")
	app.Press("id:syncSave")
	waitText(t, app, "已保存多端同步配置。")
	creds, err := syncstate.Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(3*time.Second, func() bool { return app.Enabled("id:syncNow") })
	var storedKey string
	for _, v := range app.Secrets.Items() {
		storedKey = v
	}
	if storedKey != key {
		t.Fatalf("stored key = %q, want %q", storedKey, key)
	}
	s, err := loadSettings(filepath.Join(dataDir, "settings.json"))
	if err != nil || s.SyncWorkerURL != "https://sync.example.com" {
		t.Fatalf("settings sync url = %q, err=%v", s.SyncWorkerURL, err)
	}
	app.Press("id:syncCopyHash")
	app.WaitUntil(3*time.Second, func() bool { return app.Clipboard == creds.AuthHash })
	app.Press("id:syncCopyKey")
	app.WaitUntil(3*time.Second, func() bool { return app.Clipboard == key })
	waitContainsText(t, app, "Worker 配置哈希")

	app.Press("id:syncClear")
	waitText(t, app, "已清除多端同步配置（本地状态保留）。")
	waitText(t, app, "未配置")
	s, err = loadSettings(filepath.Join(dataDir, "settings.json"))
	if err != nil || s.SyncWorkerURL != "" {
		t.Fatalf("settings sync url after clear = %q, err=%v", s.SyncWorkerURL, err)
	}
	for _, v := range app.Secrets.Items() {
		if v == key {
			t.Fatal("sync key should be deleted from keychain")
		}
	}
}

func TestSyncManualPullsRemoteStateAndPushesLocalOps(t *testing.T) {
	key, err := syncstate.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := syncstate.Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	worker := &fakeSyncWorker{authToken: creds.AuthToken}
	srv := httptest.NewServer(worker)
	defer srv.Close()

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
	openSyncPane(t, app)
	app.Type("id:syncWorkerURL", srv.URL)
	app.Type("id:syncKey", key)
	app.Press("id:syncSave")
	waitText(t, app, "已保存多端同步配置。")
	app.WaitUntil(3*time.Second, func() bool { return app.Enabled("id:syncNow") })

	worker.seedBatch(t, "other-device", 1, creds, syncstate.BatchPayload{Ops: []syncstate.Op{
		{Key: "telegram:4821", Kind: syncstate.OpStar, At: 1000},
		{Key: "telegram:4755", Kind: syncstate.OpRead, At: 1001},
		{Key: "raindrop:77879001", Kind: syncstate.OpDelete, At: 1002},
	}})
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	waitContainsText(t, app, "待推送 0 条")
	app.Press("id:closeSettings")

	app.Press("id:chipTabs >> text:星标")
	waitText(t, app, "本周值得一读：把 RSS 当作整个互联网的通知层")
	app.Press("id:chipTabs >> text:未读")
	app.WaitUntil(3*time.Second, func() bool {
		return !hasExactText(app, "在京都拍的清晨照片（自己发的图片消息）")
	})
	app.Press("id:chipTabs >> text:全部")
	app.WaitUntil(3*time.Second, func() bool {
		return !hasExactText(app, "How I organize my read-later system — 15 分钟演讲视频")
	})

	app.Press("text:在京都拍的清晨照片（自己发的图片消息）")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:starToggle") })
	app.Press("id:starToggle")
	app.Press("id:settingsButton")
	app.Press("id:settingsTab-sync")
	waitText(t, app, "Worker 地址")
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	waitContainsText(t, app, "待推送 0 条")

	posted := worker.posted()
	var local *syncstate.Batch
	for i := range posted {
		if posted[i].DeviceID != "other-device" {
			b := posted[i]
			local = &b
		}
	}
	if local == nil {
		t.Fatalf("no batch posted by local device: %+v", posted)
	}
	payload := decryptBatch(t, creds, *local)
	found := false
	for _, op := range payload.Ops {
		if op.Key == "telegram:4755" && op.Kind == syncstate.OpStar {
			found = true
		}
	}
	if !found {
		t.Fatalf("posted ops missing local star: %+v", payload)
	}
	app.WaitUntil(3*time.Second, func() bool {
		raw, err := os.ReadFile(filepath.Join(dataDir, "items.sync.json"))
		if err != nil {
			return false
		}
		var stored map[string]any
		if err := json.Unmarshal(raw, &stored); err != nil {
			return false
		}
		_, hasPending := stored["pending"]
		return !hasPending
	})
	if worker.batches()[0].DeviceID != "other-device" {
		t.Fatal("seed batch missing")
	}
}

func TestSyncAutoOnLaunchPullsRemoteState(t *testing.T) {
	key, err := syncstate.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := syncstate.Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	worker := &fakeSyncWorker{authToken: creds.AuthToken}
	worker.seedBatch(t, "other-device", 1, creds, syncstate.BatchPayload{Ops: []syncstate.Op{
		{Key: "telegram:4821", Kind: syncstate.OpStar, At: 2000},
	}})
	srv := httptest.NewServer(worker)
	defer srv.Close()

	oldAuto := autoStateSyncOnLaunch
	autoStateSyncOnLaunch = true
	t.Cleanup(func() { autoStateSyncOnLaunch = oldAuto })

	root := func(cx *core.Scope) core.Node {
		if err := saveSettings(filepath.Join(cx.DataDir(), "settings.json"), settings{SyncWorkerURL: srv.URL}); err != nil {
			t.Fatal(err)
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"sync_key": key}),
	)
	waitText(t, app, "COLLECT")
	app.WaitUntil(3*time.Second, func() bool { return app.Exists("id:starCount") && app.Find("id:starCount").Text == "4" })
}

func TestSyncErrorsUnauthorizedAndKeyMismatch(t *testing.T) {
	key, _ := syncstate.GenerateKey()
	creds, _ := syncstate.Derive(key)
	otherKey, _ := syncstate.GenerateKey()
	otherCreds, _ := syncstate.Derive(otherKey)
	worker := &fakeSyncWorker{authToken: creds.AuthToken, unauthorized: true}
	srv := httptest.NewServer(worker)
	defer srv.Close()

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
	)
	waitText(t, app, "COLLECT")
	openSyncPane(t, app)
	app.Type("id:syncWorkerURL", srv.URL)
	app.Type("id:syncKey", key)
	app.Press("id:syncSave")
	waitText(t, app, "已保存多端同步配置。")
	app.WaitUntil(3*time.Second, func() bool { return app.Enabled("id:syncNow") })
	app.Press("id:syncNow")
	waitText(t, app, "多端同步鉴权失败：Worker 里的 AUTH_TOKEN_SHA256 与当前同步密钥不匹配。")
	waitContainsText(t, app, "同步失败")

	worker.mu.Lock()
	worker.unauthorized = false
	worker.mu.Unlock()
	worker.seedBatch(t, "other-device", 1, otherCreds, syncstate.BatchPayload{Ops: []syncstate.Op{
		{Key: "telegram:4821", Kind: syncstate.OpStar, At: 3000},
	}})
	app.Press("id:syncNow")
	waitText(t, app, "多端同步失败：同步密钥不匹配，无法解密远端数据（确认两台设备填的是同一个密钥）。")
}

func TestSyncViewStatusHelpers(t *testing.T) {
	v := syncView{}
	if v.railStatus() != "未配置" {
		t.Fatalf("unconfigured view = %+v", v)
	}
	if label, _ := v.pill(); label != "未配置" {
		t.Fatalf("unconfigured pill = %q", label)
	}
	cfg := syncView{Configured: true, Pending: 2, LastSync: time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)}
	if cfg.railStatus() != "已配置" {
		t.Fatalf("configured rail = %q", cfg.railStatus())
	}
	label, tone := cfg.pill()
	if label != "已配置" || tone == 0 {
		t.Fatalf("configured pill = %q %v", label, tone)
	}
	if !strings.Contains(cfg.statusText(), "待推送 2 条") {
		t.Fatalf("statusText = %q", cfg.statusText())
	}
	busy := syncView{Configured: true, Busy: true}
	if busy.railStatus() != "同步中" || !strings.Contains(busy.statusText(), "正在同步") {
		t.Fatalf("busy view = %+v", busy)
	}
	if !strings.Contains(cfg.statusText(), "上次同步") {
		t.Fatalf("last sync missing: %q", cfg.statusText())
	}
	if got := syncErrorText(syncstate.ErrUnauthorized); !strings.Contains(got, "鉴权失败") {
		t.Fatalf("unauthorized text = %q", got)
	}
	if got := syncErrorText(errSyncKeyMismatch); !strings.Contains(got, "密钥不匹配") {
		t.Fatalf("mismatch text = %q", got)
	}
	if got := syncErrorText(url.EscapeError("x")); !strings.Contains(got, "多端同步失败") {
		t.Fatalf("generic text = %q", got)
	}
}

func TestSyncRepairsStaleOwnFeedSubscriptions(t *testing.T) {
	key, err := syncstate.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := syncstate.Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	worker := &fakeSyncWorker{authToken: creds.AuthToken}
	worker.seedBatch(t, "my-device", 1, creds, syncstate.BatchPayload{FeedOps: []syncstate.FeedOp{
		{URL: "https://old.example/feed.xml", Title: "Old Feed", Kind: syncstate.FeedSubscribe, At: 1000},
		{URL: "https://kept.example/feed.xml", Title: "Kept Feed", Kind: syncstate.FeedSubscribe, At: 1001},
	}})
	srv := httptest.NewServer(worker)
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := saveSettings(filepath.Join(dataDir, "settings.json"), settings{
			FeedsSeeded:   true,
			SyncWorkerURL: srv.URL,
			Feeds: []feedSettings{
				{URL: "https://kept.example/feed.xml", Title: "Kept Feed"},
			},
		}); err != nil {
			t.Fatal(err)
		}
		syncFile, err := json.Marshal(map[string]any{
			"seeded":       true,
			"bootstrapped": true,
			"device_id":    "my-device",
			"push_seq":     1,
			"pull_cursor":  1,
			"feed_seeded":  true,
			"feed_states": map[string]any{
				"https://kept.example/feed.xml": map[string]any{"subscribed": true, "title": "Kept Feed", "at": 1001},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "items.sync.json"), syncFile, 0o600); err != nil {
			t.Fatal(err)
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"sync_key": key}),
	)
	waitText(t, app, "COLLECT")
	openSyncPane(t, app)
	app.WaitUntil(3*time.Second, func() bool { return app.Enabled("id:syncNow") })
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	waitContainsText(t, app, "待推送 0 条")

	foundUnsub := false
	for _, b := range worker.posted() {
		if b.DeviceID != "my-device" {
			continue
		}
		payload := decryptBatch(t, creds, b)
		for _, op := range payload.FeedOps {
			if op.URL == "https://old.example/feed.xml" && op.Kind == syncstate.FeedUnsubscribe {
				foundUnsub = true
			}
			if op.URL == "https://kept.example/feed.xml" && op.Kind == syncstate.FeedUnsubscribe {
				t.Fatalf("kept feed should not be unsubscribed: %+v", payload.FeedOps)
			}
		}
	}
	if !foundUnsub {
		t.Fatalf("posted batches missing stale feed unsubscribe: %+v", worker.posted())
	}

	app.WaitUntil(3*time.Second, func() bool {
		raw, err := os.ReadFile(filepath.Join(dataDir, "items.sync.json"))
		if err != nil {
			return false
		}
		var stored map[string]any
		if err := json.Unmarshal(raw, &stored); err != nil {
			return false
		}
		return stored["feed_history_checked"] == true
	})
}

func TestSyncRSSFeedsPullApplyPushAndUnsubscribe(t *testing.T) {
	key, err := syncstate.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := syncstate.Derive(key)
	if err != nil {
		t.Fatal(err)
	}
	worker := &fakeSyncWorker{authToken: creds.AuthToken}
	worker.seedBatch(t, "other-device", 1, creds, syncstate.BatchPayload{FeedOps: []syncstate.FeedOp{
		{URL: "https://remote.example/feed.xml", Title: "Remote Feed", Kind: syncstate.FeedSubscribe, At: 1000},
	}})
	srv := httptest.NewServer(worker)
	defer srv.Close()

	var dataDir string
	root := func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		if err := saveSettings(filepath.Join(cx.DataDir(), "settings.json"), settings{FeedsSeeded: true, SyncWorkerURL: srv.URL}); err != nil {
			t.Fatal(err)
		}
		return Root(cx)
	}
	app := nsgotest.Start(t, root,
		nsgotest.Size(1240, 800),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Secrets(map[string]string{"sync_key": key}),
	)
	waitText(t, app, "COLLECT")
	openSyncPane(t, app)
	app.WaitUntil(3*time.Second, func() bool { return app.Enabled("id:syncNow") })

	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	settingsPath := filepath.Join(dataDir, "settings.json")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == "https://remote.example/feed.xml" && f.Title == "Remote Feed" {
				return true
			}
		}
		return false
	})

	app.Press("id:settingsTab-rss")
	waitText(t, app, "Remote Feed")
	app.Type("id:newFeedURL", "https://local.example/feed.xml")
	app.Type("id:newFeedTitle", "Local Feed")
	app.Press("id:addFeedBtn")
	waitText(t, app, "已添加订阅：https://local.example/feed.xml")
	app.Press("id:settingsTab-sync")
	waitText(t, app, "Worker 地址")
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	waitContainsText(t, app, "待推送 0 条")

	posted := worker.posted()
	foundSub := false
	for _, b := range posted {
		if b.DeviceID == "other-device" {
			continue
		}
		payload := decryptBatch(t, creds, b)
		for _, op := range payload.FeedOps {
			if op.URL == "https://local.example/feed.xml" && op.Kind == syncstate.FeedSubscribe && op.Title == "Local Feed" {
				foundSub = true
			}
		}
	}
	if !foundSub {
		t.Fatalf("posted batches missing local feed subscribe: %+v", posted)
	}

	app.Press("id:settingsTab-rss")
	waitText(t, app, "Local Feed")
	app.Press("id:deleteFeed-1")
	waitText(t, app, "已删除订阅：https://local.example/feed.xml")
	app.Press("id:settingsTab-sync")
	waitText(t, app, "Worker 地址")
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	posted = worker.posted()
	foundUnsub := false
	for _, b := range posted {
		if b.DeviceID == "other-device" {
			continue
		}
		payload := decryptBatch(t, creds, b)
		for _, op := range payload.FeedOps {
			if op.URL == "https://local.example/feed.xml" && op.Kind == syncstate.FeedUnsubscribe {
				foundUnsub = true
			}
		}
	}
	if !foundUnsub {
		t.Fatalf("posted batches missing local feed unsubscribe: %+v", posted)
	}

	worker.seedBatch(t, "other-device", 2, creds, syncstate.BatchPayload{FeedOps: []syncstate.FeedOp{
		{URL: "https://remote.example/feed.xml", Kind: syncstate.FeedUnsubscribe, At: 5000},
	}})
	app.Press("id:syncNow")
	waitText(t, app, "多端同步完成。")
	app.WaitUntil(3*time.Second, func() bool {
		s, err := loadSettings(settingsPath)
		if err != nil {
			return false
		}
		for _, f := range s.Feeds {
			if f.URL == "https://remote.example/feed.xml" {
				return false
			}
		}
		return len(s.Feeds) == 0
	})
}
