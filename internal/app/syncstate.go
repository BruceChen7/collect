package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/syncstate"
	settingsui "collect/internal/ui/settings"
)

var autoStateSyncOnLaunch = true

var errSyncKeyMismatch = errors.New("sync key mismatch")

type syncView struct {
	Configured bool
	HasKey     bool
	HasURL     bool
	Busy       bool
	Pending    int
	LastSync   time.Time
	Hash       string
	Error      string
}

func (v syncView) railStatus() string {
	if v.Busy {
		return "同步中"
	}
	if !v.Configured {
		return "未配置"
	}
	if v.Error != "" {
		return "同步失败"
	}
	return "已配置"
}

func (v syncView) title() string { return "多端状态同步" }

func (v syncView) statusText() string {
	if v.Busy {
		return "正在同步多端状态…"
	}
	if !v.Configured {
		return "未配置：填写 Cloudflare Worker 地址与同步密钥（两台设备填同一个密钥），保存后可立即同步。只同步星标、已读与删除状态，不同步正文、设置与来源凭据。"
	}
	last := "尚未同步"
	if !v.LastSync.IsZero() {
		last = "上次同步 " + v.LastSync.Local().Format("2006-01-02 15:04")
	}
	s := fmt.Sprintf("已配置：%s · 待推送 %d 条。启动 App 时自动同步，也可随时点「立即同步」；只同步星标、已读与删除状态。", last, v.Pending)
	if v.Error != "" {
		s += " 最近错误：" + v.Error
	}
	return s
}

func (v syncView) pill() (string, settingsui.TokenTone) {
	switch {
	case v.Busy:
		return "同步中", settingsui.TokenToneNeutral
	case !v.Configured:
		return "未配置", settingsui.TokenToneNeutral
	case v.Error != "":
		return "同步失败", settingsui.TokenToneDanger
	default:
		return "已配置", settingsui.TokenToneAccent
	}
}

func (a *app) setSyncFeedback(msg string) {
	a.setPaneFeedback(settingsui.PaneSync, msg)
}

func (a *app) syncSettingsView() settingsui.SyncView {
	v := a.syncView.Get()
	v.Pending = len(a.st.SyncPending())
	v.LastSync = a.st.SyncLastSyncAt()
	label, tone := v.pill()
	return settingsui.SyncView{
		StatusText: v.statusText(),
		RailStatus: v.railStatus(),
		PillLabel:  label,
		PillTone:   tone,
		Busy:       v.Busy,
		Configured: v.Configured,
		HasKey:     v.HasKey,
		HasURL:     v.HasURL,
		Pending:    v.Pending,
		Hash:       v.Hash,
	}
}

func (a *app) refreshSyncState() {
	a.syncSeq++
	seq := a.syncSeq
	cx := a.cx
	go func() {
		key, ok, _ := cx.Secrets().Get(secretSyncKey)
		key = strings.TrimSpace(key)
		hash := ""
		if ok && key != "" {
			if creds, err := syncstate.Derive(key); err == nil {
				hash = creds.AuthHash
			}
		}
		cx.Post(func() {
			if seq != a.syncSeq {
				return
			}
			v := a.syncView.Get()
			v.HasKey = ok && key != ""
			v.HasURL = strings.TrimSpace(a.cfg.SyncWorkerURL) != ""
			v.Configured = v.HasKey && v.HasURL
			v.Hash = hash
			v.Pending = len(a.st.SyncPending())
			v.LastSync = a.st.SyncLastSyncAt()
			a.syncView.Set(v)
			a.tryAutoSyncStates()
		})
	}()
}

func (a *app) onSyncForeground() {
	v := a.syncView.Get()
	if v.Configured && !v.Busy {
		a.syncStates(true)
	}
}

func (a *app) tryAutoSyncStates() {
	if !autoStateSyncOnLaunch || a.syncAutoTried {
		return
	}
	v := a.syncView.Get()
	if !v.Configured || v.Busy {
		return
	}
	a.syncAutoTried = true
	a.syncStates(true)
}

func (a *app) saveSyncConfig() {
	urlRaw := strings.TrimSpace(a.syncURLDraft.Get())
	if urlRaw != "" {
		u, err := url.Parse(urlRaw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			a.setSyncFeedback("多端同步保存失败：Worker 地址需为 http(s) URL。")
			return
		}
		urlRaw = strings.TrimRight(u.String(), "/")
	}
	keyRaw := strings.TrimSpace(a.syncKeyDraft.Get())
	canonicalKey := ""
	if keyRaw != "" {
		k, err := syncstate.NormalizeKey(keyRaw)
		if err != nil {
			a.setSyncFeedback("多端同步保存失败：同步密钥需为 32 字节 Base64（点「生成密钥」可生成）。")
			return
		}
		canonicalKey = k
	}
	cx := a.cx
	go func() {
		if canonicalKey != "" {
			if err := cx.Secrets().Set(secretSyncKey, canonicalKey); err != nil {
				msg := "多端同步保存失败：保存密钥到系统钥匙串失败：" + err.Error()
				cx.Post(func() { a.setSyncFeedback(msg) })
				return
			}
		}
		cx.Post(func() {
			a.cfg.SyncWorkerURL = urlRaw
			a.syncURLDraft.Set(urlRaw)
			a.syncKeyDraft.Set("")
			persistErr := a.updateSettings(func(s *settings) { s.SyncWorkerURL = urlRaw })
			a.refreshSyncState()
			if persistErr != nil {
				a.setSyncFeedback("多端同步保存失败：设置写入失败：" + persistErr.Error())
				return
			}
			a.setSyncFeedback("已保存多端同步配置。")
		})
	}()
}

func (a *app) generateSyncKey() {
	key, err := syncstate.GenerateKey()
	if err != nil {
		a.setSyncFeedback("生成同步密钥失败：" + err.Error())
		return
	}
	a.syncKeyDraft.Set(key)
	a.setSyncFeedback("已生成新的同步密钥：保存后写入钥匙串；点「复制同步密钥」复制到另一台设备。")
}

func (a *app) copySyncText(text, okMsg string) {
	cx := a.cx
	cx.WriteClipboardItems([]core.ClipboardItem{{
		Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte(text)}},
	}}, func(err error) {
		if err != nil {
			a.setSyncFeedback("复制失败：" + err.Error())
			return
		}
		a.setSyncFeedback(okMsg)
	})
}

func (a *app) copySyncKey() {
	if draft := strings.TrimSpace(a.syncKeyDraft.Get()); draft != "" {
		norm, err := syncstate.NormalizeKey(draft)
		if err != nil {
			a.setSyncFeedback("复制同步密钥失败：密钥格式无效。")
			return
		}
		a.copySyncText(norm, "已复制同步密钥到剪贴板；在另一台设备粘贴同一密钥并保存。")
		return
	}
	cx := a.cx
	go func() {
		key, ok, err := cx.Secrets().Get(secretSyncKey)
		cx.Post(func() {
			if err != nil || !ok || strings.TrimSpace(key) == "" {
				a.setSyncFeedback("还没有保存的同步密钥；先点「生成密钥」并保存。")
				return
			}
			a.copySyncText(strings.TrimSpace(key), "已复制同步密钥到剪贴板；在另一台设备粘贴同一密钥并保存。")
		})
	}()
}

func (a *app) copySyncHash() {
	v := a.syncView.Get()
	if strings.TrimSpace(v.Hash) == "" {
		a.setSyncFeedback("先保存同步密钥，再复制 Worker 配置哈希。")
		return
	}
	a.copySyncText(v.Hash, "已复制 Worker 配置哈希；填到 Cloudflare Worker 环境变量 AUTH_TOKEN_SHA256。")
}

func (a *app) clearSyncConfig() {
	if a.syncView.Get().Busy {
		a.setSyncFeedback("多端同步正在进行中，完成后再清除配置。")
		return
	}
	cx := a.cx
	go func() {
		err := cx.Secrets().Delete(secretSyncKey)
		cx.Post(func() {
			if err != nil {
				a.setSyncFeedback("清除多端同步配置失败：" + err.Error())
				return
			}
			a.cfg.SyncWorkerURL = ""
			a.syncURLDraft.Set("")
			a.syncKeyDraft.Set("")
			persistErr := a.updateSettings(func(s *settings) { s.SyncWorkerURL = "" })
			resetErr := a.st.ResetSyncLink()
			a.refreshSyncState()
			if persistErr != nil {
				a.setSyncFeedback("清除多端同步配置失败：设置写入失败：" + persistErr.Error())
				return
			}
			if resetErr != nil {
				a.setSyncFeedback("清除多端同步配置失败：本地同步元数据写入失败：" + resetErr.Error())
				return
			}
			a.setSyncFeedback("已清除多端同步配置（本地状态保留）。")
		})
	}()
}

func (a *app) syncStates(auto bool) {
	v := a.syncView.Get()
	if v.Busy {
		if !auto {
			a.setSyncFeedback("多端同步正在进行中。")
		}
		return
	}
	urlBase := strings.TrimSpace(a.cfg.SyncWorkerURL)
	if urlBase == "" || !v.HasKey {
		if !auto {
			a.setSyncFeedback("多端同步未配置：先填写 Worker 地址与同步密钥并保存。")
		}
		return
	}
	v.Busy = true
	a.syncView.Set(v)
	if !auto {
		a.setSyncFeedback("正在同步多端状态…")
	}
	cx := a.cx
	go func() {
		fail := func(err error) {
			cx.Post(func() { a.finishSyncStates(syncRunOutcome{auto: auto, err: err}) })
		}
		key, ok, err := cx.Secrets().Get(secretSyncKey)
		if err != nil || !ok || strings.TrimSpace(key) == "" {
			fail(errors.New("未配置同步密钥（钥匙串中找不到），请重新填写并保存"))
			return
		}
		creds, err := syncstate.Derive(strings.TrimSpace(key))
		if err != nil {
			fail(err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		client := &syncstate.Client{BaseURL: urlBase, AuthToken: creds.AuthToken, HTTP: &http.Client{Timeout: 30 * time.Second}}
		deviceID, err := a.st.SyncDeviceID()
		if err != nil {
			fail(err)
			return
		}
		batches, newCursor, err := client.Pull(ctx, a.st.SyncPullCursor())
		if err != nil {
			fail(err)
			return
		}
		var remoteOps []syncstate.Op
		for _, b := range batches {
			if b.DeviceID == deviceID {
				continue
			}
			plain, err := syncstate.Decrypt(creds.EncKey, syncAAD(b.DeviceID, b.Seq), b.Nonce, b.Ciphertext)
			if err != nil {
				fail(fmt.Errorf("%w: %v", errSyncKeyMismatch, err))
				return
			}
			var payload syncstate.BatchPayload
			if err := json.Unmarshal(plain, &payload); err != nil {
				fail(fmt.Errorf("远端数据格式无效：%w", err))
				return
			}
			remoteOps = append(remoteOps, payload.Ops...)
		}
		changed := a.st.ApplyRemoteOps(remoteOps)
		if !a.st.SyncBootstrapped() {
			ops := syncstate.SnapshotOps(a.st.SyncStates())
			if err := a.pushSyncOps(ctx, client, creds, deviceID, ops, true); err != nil {
				fail(err)
				return
			}
			if err := a.st.MarkSyncBootstrapped(); err != nil {
				fail(err)
				return
			}
		}
		pending := a.st.SyncPending()
		if err := a.pushSyncOps(ctx, client, creds, deviceID, pending, false); err != nil {
			fail(err)
			return
		}
		if err := a.st.SetSyncProgress(newCursor, time.Now()); err != nil {
			fail(err)
			return
		}
		cx.Post(func() {
			a.finishSyncStates(syncRunOutcome{auto: auto, changed: changed})
		})
	}()
}

type syncRunOutcome struct {
	auto    bool
	changed bool
	err     error
}

const syncBatchLimit = 200

func syncAAD(deviceID string, seq int64) string {
	return fmt.Sprintf("%s|%d", deviceID, seq)
}

func (a *app) pushSyncOps(ctx context.Context, client *syncstate.Client, creds syncstate.Credentials, deviceID string, ops []syncstate.Op, snapshot bool) error {
	for start := 0; start < len(ops); start += syncBatchLimit {
		end := start + syncBatchLimit
		if end > len(ops) {
			end = len(ops)
		}
		payload := syncstate.BatchPayload{Snapshot: snapshot, Ops: ops[start:end]}
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		seq := a.st.SyncPushSeq() + 1
		if err := a.st.AdvanceSyncPushSeq(seq); err != nil {
			return err
		}
		nonce, ciphertext, err := syncstate.Encrypt(creds.EncKey, syncAAD(deviceID, seq), data)
		if err != nil {
			return err
		}
		if err := client.Push(ctx, syncstate.Batch{DeviceID: deviceID, Seq: seq, Nonce: nonce, Ciphertext: ciphertext}); err != nil {
			return err
		}
		if !snapshot {
			if err := a.st.AckSyncPending(end - start); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *app) finishSyncStates(res syncRunOutcome) {
	v := a.syncView.Get()
	v.Busy = false
	v.Pending = len(a.st.SyncPending())
	v.LastSync = a.st.SyncLastSyncAt()
	if res.err != nil {
		v.Error = res.err.Error()
		a.syncView.Set(v)
		a.setSyncFeedback(syncErrorText(res.err))
		return
	}
	v.Error = ""
	a.syncView.Set(v)
	if res.changed {
		a.refresh()
		a.reconcileSelection()
	}
	if !res.auto || res.changed || v.Pending > 0 {
		a.setSyncFeedback("多端同步完成。")
	}
}

func syncErrorText(err error) string {
	if errors.Is(err, errSyncKeyMismatch) {
		return "多端同步失败：同步密钥不匹配，无法解密远端数据（确认两台设备填的是同一个密钥）。"
	}
	if errors.Is(err, syncstate.ErrUnauthorized) {
		return "多端同步鉴权失败：Worker 里的 AUTH_TOKEN_SHA256 与当前同步密钥不匹配。"
	}
	return "多端同步失败：" + err.Error()
}
