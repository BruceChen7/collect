package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gotdtelegram "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"rsc.io/qr"

	"collect/internal/model"
	telegramsrc "collect/internal/sources/telegram"
	"collect/internal/store"
)

const (
	secretTelegramAPIHash    = "telegram_api_hash"
	secretTelegramSessionKey = "telegram_session_key"

	telegramOpTimeout        = 10 * time.Minute
	telegramDeleteTimeout    = 60 * time.Second
	telegramThumbTimeout     = 2 * time.Minute
	telegramThumbMaxBytes    = 32 << 20
	telegramOriginalTimeout  = 2 * time.Minute
	telegramOriginalMaxBytes = 32 << 20
	telegramReconcileTimeout = 3 * time.Minute
)

var errTelegramNotLoggedIn = errors.New("telegram: not logged in")

type telegramLogin struct {
	cancel context.CancelFunc
	codeCh chan string
	passCh chan string
}

func (a *app) telegramSessionPath() string {
	return filepath.Join(a.cx.DataDir(), "telegram.session")
}

func telegramThumbPath(mediaDir string, msgID int) string {
	return filepath.Join(mediaDir, "telegram-"+strconv.Itoa(msgID)+".jpg")
}

func telegramOriginalPath(mediaDir string, msgID int, mime string) string {
	ext := ".jpg"
	switch {
	case strings.HasPrefix(mime, "image/png"):
		ext = ".png"
	case strings.HasPrefix(mime, "image/webp"):
		ext = ".webp"
	case strings.HasPrefix(mime, "image/gif"):
		ext = ".gif"
	}
	return filepath.Join(mediaDir, "telegram-"+strconv.Itoa(msgID)+"-full"+ext)
}

func isTelegramOriginalPath(path string) bool {
	return strings.Contains(filepath.Base(path), "-full.")
}

func telegramOriginalMediaEligible(it model.Item) bool {
	if it.Source != model.SourceTelegram || len(it.Media) == 0 {
		return false
	}
	if it.Kind != model.KindImage && it.Kind != model.KindLink {
		return false
	}
	return strings.HasPrefix(it.Media[0].MIME, "image/")
}

func telegramOriginalEligible(it model.Item) bool {
	if !telegramOriginalMediaEligible(it) {
		return false
	}
	return it.Media[0].LocalPath != "" && !isTelegramOriginalPath(it.Media[0].LocalPath)
}

func telegramMediaPath(mediaDir string, msgID int, it model.Item) string {
	if telegramOriginalMediaEligible(it) {
		return telegramOriginalPath(mediaDir, msgID, it.Media[0].MIME)
	}
	return telegramThumbPath(mediaDir, msgID)
}

func cachedTelegramThumbPath(mediaDir string, it model.Item) string {
	if !telegramThumbMediaEligible(it) || it.Media[0].LocalPath != "" {
		return ""
	}
	msgID, err := strconv.Atoi(it.ExternalID)
	if err != nil || msgID <= 0 {
		return ""
	}
	path := telegramThumbPath(mediaDir, msgID)
	if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Size() > 0 {
		return path
	}
	return ""
}

func reconcileCachedTelegramThumbs(st *store.Store, mediaDir string) {
	paths := map[string]string{}
	for _, it := range st.Items() {
		if path := cachedTelegramThumbPath(mediaDir, it); path != "" {
			paths[it.Key()] = path
		}
	}
	if len(paths) > 0 {
		st.SetMediaLocalPaths(paths)
	}
}

func (a *app) telegramSessionKey(create bool) ([]byte, error) {
	v, ok, err := a.secrets.Get(secretTelegramSessionKey)
	if err != nil {
		return nil, err
	}
	if ok {
		if decoded, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(v)); derr == nil && len(decoded) == 32 {
			return decoded, nil
		}
		if !create {
			return nil, nil
		}
	} else if !create {
		return nil, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := a.secrets.Set(secretTelegramSessionKey, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, err
	}
	return key, nil
}

func (a *app) telegramStorageAt(sessionPath string, createKey bool) (*telegramsrc.EncryptedSessionStorage, error) {
	key, err := a.telegramSessionKey(createKey)
	if err != nil {
		return nil, err
	}
	if len(key) == 0 {
		return nil, errors.New("telegram session key missing")
	}
	storage, err := telegramsrc.NewEncryptedSessionStorage(sessionPath, key)
	if err != nil {
		return nil, err
	}
	if createKey {
		if err := clearUnreadableTelegramSession(sessionPath, storage); err != nil {
			return nil, err
		}
	}
	return storage, nil
}

func clearUnreadableTelegramSession(sessionPath string, storage *telegramsrc.EncryptedSessionStorage) error {
	if _, err := storage.LoadSession(context.Background()); err == nil {
		return nil
	}
	if err := os.Remove(sessionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (a *app) telegramHash() (string, error) {
	hash, ok, err := a.secrets.Get(secretTelegramAPIHash)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(hash) == "" {
		return "", errors.New("api_hash 未设置：先在「设置」填写 my.telegram.org 申请的 api_id/api_hash")
	}
	return strings.TrimSpace(hash), nil
}

func (a *app) telegramStateNow(apiID int, sessionPath string) (saved, creds bool) {
	if telegramsrc.TelegramSessionFileExists(sessionPath) {
		if v, ok, err := a.secrets.Get(secretTelegramSessionKey); err == nil && ok {
			if decoded, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(v)); derr == nil && len(decoded) == 32 {
				if storage, serr := telegramsrc.NewEncryptedSessionStorage(sessionPath, decoded); serr == nil {
					if _, lerr := storage.LoadSession(context.Background()); lerr == nil {
						saved = true
					}
				}
			}
		}
	}
	if apiID > 0 {
		if v, ok, err := a.secrets.Get(secretTelegramAPIHash); err == nil && ok && strings.TrimSpace(v) != "" {
			creds = true
		}
	}
	return saved, creds
}

func (a *app) refreshTelegramState() {
	a.tgStateSeq++
	seq := a.tgStateSeq
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	cx := a.cx
	go func() {
		saved, creds := a.telegramStateNow(apiID, sessionPath)
		cx.Post(func() {
			if seq != a.tgStateSeq {
				return
			}
			a.tgSessionSaved.Set(saved)
			a.tgCredsSaved.Set(creds)
			if saved {
				a.tgAuthorized.Set(true)
			}
			a.tryAutoSyncTelegram()
			a.startTelegramThumbPrefetch()
		})
	}()
}

func (a *app) telegramAccount() telegramAccount {
	return telegramAccount{
		sessionSaved: a.tgSessionSaved.Get(),
		authorized:   a.tgAuthorized.Get(),
		credsSaved:   a.tgCredsSaved.Get(),
		apiID:        a.cfg.TelegramAPIID,
		step:         a.tgStep.Get(),
	}
}

func (a *app) telegramLoggedIn() bool {
	return a.telegramAccount().loggedIn()
}

func (a *app) invalidateTelegramSession() {
	a.tgStateSeq++
	a.tgSessionSaved.Set(false)
	a.tgAuthorized.Set(false)
	a.tgAutoSynced = false
	a.tgStep.Set(tgStepIdle)
}

func (a *app) tryAutoSyncTelegram() {
	if a.tgSessionSaved.Get() && !a.tgAutoSynced && a.syncTelegramLive() {
		a.tgAutoSynced = true
	}
}

func (a *app) beginTelegramOp(kind tgOpKind) (context.Context, bool) {
	if a.tgOp.blocks(a.busyTelegram.Get()) {
		a.setTelegramFeedback("Telegram 操作正在进行中，请等待当前操作完成或取消后再试。")
		return nil, false
	}
	var ctx context.Context
	var cancel context.CancelFunc
	switch kind {
	case tgOpSync, tgOpLogout:
		ctx, cancel = context.WithTimeout(context.Background(), telegramOpTimeout)
	case tgOpDelete:
		ctx, cancel = context.WithTimeout(context.Background(), telegramDeleteTimeout)
	default:
		ctx, cancel = context.WithCancel(context.Background())
	}
	if kind != tgOpSync {
		a.cancelTelegramThumb()
	}
	a.cancelTelegramPrefetch()
	a.cancelTelegramOriginal()
	a.cancelTelegramReconcile()
	a.tgOp.begin(kind, cancel)
	return ctx, true
}

func (a *app) cancelTelegramThumb() {
	if a.tgThumbCancel != nil {
		a.tgThumbCancel()
		a.tgThumbCancel = nil
	}
	a.tgThumbBusy = false
	a.tgThumbKey = ""
	a.tgThumbSeq++
}

func (a *app) cancelTelegramPrefetch() {
	if a.tgPrefetchCancel != nil {
		a.tgPrefetchCancel()
		a.tgPrefetchCancel = nil
	}
	a.tgPrefetchBusy = false
	a.tgPrefetchSeq++
}

func (a *app) cancelTelegramOriginal() {
	if a.tgOriginalCancel != nil {
		a.tgOriginalCancel()
		a.tgOriginalCancel = nil
	}
	a.tgOriginalBusy.Set(false)
	a.tgOriginalKey.Set("")
	a.tgOriginalSeq++
	a.tgOriginalErrKey.Set("")
	a.tgOriginalErrMsg.Set("")
}

func (a *app) canLoadTelegramOriginal(it model.Item) bool {
	if !telegramOriginalEligible(it) {
		return false
	}
	if !a.telegramLoggedIn() || !telegramsrc.TelegramSessionFileExists(a.telegramSessionPath()) {
		return false
	}
	return !a.tgOp.blocks(a.busyTelegram.Get())
}

func (a *app) loadSelectedOriginal() {
	it := a.selected.Get()
	if it == nil || !a.canLoadTelegramOriginal(*it) {
		return
	}
	key := it.Key()
	if a.tgOriginalBusy.Get() && a.tgOriginalKey.Get() == key {
		return
	}
	a.cancelTelegramOriginal()
	a.tgOriginalSeq++
	seq := a.tgOriginalSeq
	ctx, cancel := context.WithTimeout(context.Background(), telegramOriginalTimeout)
	a.tgOriginalCancel = cancel
	a.tgOriginalBusy.Set(true)
	a.tgOriginalKey.Set(key)
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	extID := it.ExternalID
	mime := it.Media[0].MIME
	go func() {
		path, err := a.downloadTelegramOriginal(ctx, apiID, extID, mime)
		cx.Post(func() {
			if seq != a.tgOriginalSeq {
				return
			}
			cancel()
			a.tgOriginalBusy.Set(false)
			a.tgOriginalKey.Set("")
			a.tgOriginalCancel = nil
			if err != nil {
				if errors.Is(err, errTelegramNotLoggedIn) {
					a.invalidateTelegramSession()
				}
				if !errors.Is(err, context.Canceled) {
					a.tgOriginalErrKey.Set(key)
					a.tgOriginalErrMsg.Set("加载原图失败：" + err.Error())
				}
				return
			}
			if a.st.SetMediaLocalPath(key, path) {
				a.refresh()
			}
		})
	}()
}

func (a *app) finishTelegramOp() {
	if a.tgOp.kind == tgOpSync {
		a.busyTelegram.Set(false)
	}
	if a.tgOp.finish() {
		a.executePendingLogout()
	}
}

func (a *app) syncTelegramLive() bool {
	if a.busyTelegram.Get() {
		return false
	}
	ctx, ok := a.beginTelegramOp(tgOpSync)
	if !ok {
		return false
	}
	a.busyTelegram.Set(true)
	a.setTelegramFeedback("正在同步 Telegram（增量补齐 Saved Messages）…")
	cx := a.cx
	cfgSnap := a.cfg
	apiID := cfgSnap.TelegramAPIID
	cursor := telegramCursor{value: cfgSnap.TelegramSyncCursor, seeded: cfgSnap.TelegramSyncSeeded}
	sessionPath := a.telegramSessionPath()
	if cursor.needsSeed() {
		cursor = cursor.seededAt(telegramsrc.TelegramWatermark(a.st.Items()))
		if err := a.updateSettings(func(s *settings) {
			s.TelegramSyncCursor = cursor.value
			s.TelegramSyncSeeded = cursor.seeded
		}); err != nil {
			a.setTelegramFeedback("Telegram 同步失败：保存同步游标失败：" + err.Error())
			a.finishTelegramOp()
			return true
		}
		a.cfg.TelegramSyncCursor = cursor.value
		a.cfg.TelegramSyncSeeded = cursor.seeded
	}
	go func() {
		existing := a.st.Items()
		items, newCursor, err := a.fetchTelegramCatchUp(ctx, apiID, sessionPath, cursor.watermark())
		if errors.Is(err, errTelegramNotLoggedIn) {
			_ = os.Remove(sessionPath)
		}
		added := 0
		if len(items) > 0 {
			added = a.st.Upsert(items)
		}
		cx.Post(func() {
			if added > 0 {
				a.refresh()
			}
			switch {
			case err == nil:
				next := cursor.advanced(newCursor)
				a.tgAuthorized.Set(true)
				a.tgStep.Set(tgStepDone)
				a.setTelegramFeedback("Telegram 同步完成：" + telegramSyncCounts(len(items), added, 0, 0) + "。")
				a.startXPreviewEnrichment()
				go func() {
					if serr := a.updateSettings(func(s *settings) {
						s.TelegramSyncCursor = next.value
						s.TelegramSyncSeeded = next.seeded
					}); serr != nil {
						cx.Post(func() {
							a.setTelegramFeedback(fmt.Sprintf("Telegram 同步完成：%s，但同步游标未持久化：%v（下次同步会重新补齐）。", telegramSyncCounts(len(items), added, 0, 0), serr))
							a.finishTelegramOp()
							a.maybeDownloadSelectedThumb()
							a.startTelegramThumbPrefetch()
						})
						return
					}
					cx.Post(func() {
						a.cfg.TelegramSyncCursor = next.value
						a.cfg.TelegramSyncSeeded = next.seeded
						a.finishTelegramOp()
						a.maybeDownloadSelectedThumb()
						a.startTelegramThumbPrefetch()
						a.startTelegramReconcile(apiID, sessionPath, existing, len(items), added)
					})
				}()
				return
			case errors.Is(err, errTelegramNotLoggedIn):
				a.invalidateTelegramSession()
				a.setTelegramFeedback("Telegram 同步失败：登录会话已失效，请在「设置」里重新登录，或改用导出文件导入。")
			default:
				a.tgStep.Set(tgStepIdle)
				msg := "Telegram 同步失败：" + err.Error()
				if len(items) > 0 {
					msg += fmt.Sprintf("（已保留本次拉到的 %d 条，下次同步会补齐剩余）", len(items))
				}
				a.setTelegramFeedback(msg)
			}
			if len(items) > 0 {
				a.startXPreviewEnrichment()
			}
			a.finishTelegramOp()
			a.maybeDownloadSelectedThumb()
			if len(items) > 0 {
				a.startTelegramThumbPrefetch()
			}
		})
	}()
	return true
}

func (a *app) cancelTelegramReconcile() {
	if a.tgReconcileCancel != nil {
		a.tgReconcileCancel()
		a.tgReconcileCancel = nil
	}
	a.tgReconcileSeq++
}

func (a *app) startTelegramReconcile(apiID int, sessionPath string, existing []model.Item, fetched, added int) {
	a.cancelTelegramReconcile()
	seq := a.tgReconcileSeq
	ctx, cancel := context.WithTimeout(context.Background(), telegramReconcileTimeout)
	a.tgReconcileCancel = cancel
	cx := a.cx
	go func() {
		recon, err := a.reconcileTelegram(ctx, apiID, sessionPath, existing)
		cx.Post(func() {
			if seq != a.tgReconcileSeq {
				return
			}
			cancel()
			a.tgReconcileCancel = nil
			if err != nil {
				a.setTelegramSyncFeedback("Telegram 同步完成：" + telegramSyncCounts(fetched, added, 0, 0) + "。" + telegramReconcileWarning(err))
				return
			}
			updated, removed := a.applyTelegramReconcile(existing, recon)
			if updated > 0 || removed > 0 {
				a.refresh()
				if removed > 0 {
					a.reconcileSelection()
				}
			}
			a.setTelegramSyncFeedback("Telegram 同步完成：" + telegramSyncCounts(fetched, added, updated, removed) + "。")
		})
	}()
}

func telegramSyncCounts(fetched, added, updated, removed int) string {
	s := fmt.Sprintf("共 %d 条，新增 %d 条", fetched, added)
	if updated > 0 {
		s += fmt.Sprintf("，更新 %d 条", updated)
	}
	if removed > 0 {
		s += fmt.Sprintf("，移除 %d 条", removed)
	}
	return s
}

func telegramReconcileWarning(err error) string {
	if err == nil {
		return ""
	}
	return "（消息对账失败：" + err.Error() + "）"
}

func (a *app) applyTelegramReconcile(existing []model.Item, recon telegramsrc.TelegramReconcile) (updated, removed int) {
	oldMedia := map[string]string{}
	for _, it := range existing {
		if len(it.Media) > 0 && it.Media[0].LocalPath != "" {
			oldMedia[it.Key()] = it.Media[0].LocalPath
		}
	}
	mediaDir := filepath.Join(a.cx.DataDir(), "media") + string(filepath.Separator)
	removeCached := func(key string) {
		if p := oldMedia[key]; strings.HasPrefix(p, mediaDir) {
			_ = os.Remove(p)
		}
	}
	for _, key := range recon.MediaChanged {
		removeCached(key)
		a.st.SetMediaLocalPath(key, "")
	}
	if len(recon.Updated) > 0 {
		a.st.Upsert(recon.Updated)
		updated = len(recon.Updated)
	}
	for _, key := range recon.Deleted {
		removeCached(key)
		if _, ok := a.st.DeleteItem(key); ok {
			removed++
		}
	}
	return updated, removed
}

func (a *app) reconcileTelegram(ctx context.Context, apiID int, sessionPath string, existing []model.Item) (telegramsrc.TelegramReconcile, error) {
	var out telegramsrc.TelegramReconcile
	hasTelegram := false
	for _, it := range existing {
		if it.Source != model.SourceTelegram {
			continue
		}
		if id, err := strconv.Atoi(it.ExternalID); err == nil && id > 0 {
			hasTelegram = true
			break
		}
	}
	if !hasTelegram {
		return out, nil
	}
	if apiID <= 0 {
		return out, errors.New("telegram api_id missing")
	}
	hash, err := a.telegramHash()
	if err != nil {
		return out, err
	}
	storage, err := a.telegramStorageAt(sessionPath, false)
	if err != nil {
		return out, err
	}
	return telegramReconcile(ctx, apiID, strings.TrimSpace(hash), storage, existing)
}

var telegramReconcile func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, existing []model.Item) (telegramsrc.TelegramReconcile, error) = telegramLiveReconcile

func telegramLiveReconcile(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, existing []model.Item) (telegramsrc.TelegramReconcile, error) {
	var ids []int
	for _, it := range existing {
		if it.Source != model.SourceTelegram {
			continue
		}
		if id, err := strconv.Atoi(it.ExternalID); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return telegramsrc.TelegramReconcile{}, nil
	}
	msgs, err := telegramMessagesByID(ctx, apiID, apiHash, storage, ids)
	if err != nil {
		return telegramsrc.TelegramReconcile{}, err
	}
	return telegramsrc.ReconcileTelegram(existing, msgs, time.Now()), nil
}

var telegramMessagesByID func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, ids []int) (map[int]*tg.Message, error) = telegramLiveMessagesByID

func telegramLiveMessagesByID(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, ids []int) (map[int]*tg.Message, error) {
	if len(ids) == 0 {
		return map[int]*tg.Message{}, nil
	}
	minExisting := ids[0]
	for _, id := range ids[1:] {
		if id < minExisting {
			minExisting = id
		}
	}
	var out map[int]*tg.Message
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		api := client.API()
		fetch := func(fctx context.Context, _, offsetID, limit int) (telegramsrc.TelegramHistoryPage, error) {
			resp, err := api.MessagesGetHistory(fctx, &tg.MessagesGetHistoryRequest{
				Peer: &tg.InputPeerSelf{}, OffsetID: offsetID, Limit: limit,
			})
			if err != nil {
				return telegramsrc.TelegramHistoryPage{}, err
			}
			msgs, rawCount, pageMinID := telegramHistoryMessages(resp)
			return telegramsrc.TelegramHistoryPage{Messages: msgs, RawCount: rawCount, MinID: pageMinID}, nil
		}
		out, err = telegramsrc.ScanTelegramHistory(ctx, fetch, minExisting, 100, nil)
		return err
	})
	if runErr != nil {
		return nil, runErr
	}
	return out, nil
}

var telegramLiveFetch func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) = telegramLiveCatchUp

var telegramDeleteMessages func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, ids []int) error = telegramLiveDeleteMessages

func telegramDeleteRequest(ids []int) *tg.MessagesDeleteMessagesRequest {
	return &tg.MessagesDeleteMessagesRequest{Revoke: true, ID: ids}
}

func telegramLiveDeleteMessages(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, ids []int) error {
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	return client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		_, err = client.API().MessagesDeleteMessages(ctx, telegramDeleteRequest(ids))
		return err
	})
}

func (a *app) fetchTelegramCatchUp(ctx context.Context, apiID int, sessionPath string, watermark int) ([]model.Item, int, error) {
	if apiID <= 0 {
		return nil, watermark, errors.New("api_id 未设置：先在「设置」填写 my.telegram.org 申请的 api_id/api_hash")
	}
	apiHash, err := a.telegramHash()
	if err != nil {
		return nil, watermark, err
	}
	storage, err := a.telegramStorageAt(sessionPath, false)
	if err != nil {
		return nil, watermark, err
	}
	return telegramLiveFetch(ctx, apiID, apiHash, storage, watermark)
}

func telegramLiveCatchUp(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	var items []model.Item
	newCursor := watermark
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		api := client.API()
		fetch := func(fctx context.Context, minID, offsetID, limit int) (telegramsrc.TelegramHistoryPage, error) {
			resp, err := api.MessagesGetHistory(fctx, &tg.MessagesGetHistoryRequest{
				Peer: &tg.InputPeerSelf{}, MinID: minID, OffsetID: offsetID, Limit: limit,
			})
			if err != nil {
				return telegramsrc.TelegramHistoryPage{}, err
			}
			msgs, rawCount, pageMinID := telegramHistoryMessages(resp)
			return telegramsrc.TelegramHistoryPage{Messages: msgs, RawCount: rawCount, MinID: pageMinID}, nil
		}
		var cerr error
		items, newCursor, cerr = telegramsrc.CatchUpTelegram(ctx, fetch, watermark, 100, time.Now(), nil)
		return cerr
	})
	if runErr != nil {
		return items, watermark, runErr
	}
	return items, newCursor, nil
}

func telegramHistoryMessages(resp tg.MessagesMessagesClass) ([]*tg.Message, int, int) {
	var classes []tg.MessageClass
	switch v := resp.(type) {
	case *tg.MessagesMessages:
		classes = v.Messages
	case *tg.MessagesMessagesSlice:
		classes = v.Messages
	case *tg.MessagesChannelMessages:
		classes = v.Messages
	}
	out := make([]*tg.Message, 0, len(classes))
	minID := 0
	for _, c := range classes {
		if c == nil {
			continue
		}
		if id := c.GetID(); id > 0 && (minID == 0 || id < minID) {
			minID = id
		}
		if m, ok := c.(*tg.Message); ok {
			out = append(out, m)
		}
	}
	return out, len(classes), minID
}

func (a *app) startTelegramLogin() {
	phone := strings.TrimSpace(a.tgPhoneDraft.Get())
	if phone == "" {
		a.setTelegramFeedback("Telegram 登录失败：先填手机号（带国家区号，如 +86…）。")
		return
	}
	if a.tgOp.login != nil {
		a.setTelegramFeedback("Telegram 登录已在进行中。")
		return
	}
	if a.cfg.TelegramAPIID <= 0 {
		a.setTelegramFeedback("Telegram 登录失败：先在上方保存 api_id/api_hash。")
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpLogin)
	if !ok {
		return
	}
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	login := &telegramLogin{cancel: a.tgOp.cancel, codeCh: make(chan string, 1), passCh: make(chan string, 1)}
	a.tgOp.setLogin(login)
	a.tgStep.Set(tgStepIdle)
	a.setTelegramFeedback("正在连接 Telegram 并发送登录验证码…")
	cx := a.cx
	go func() {
		hash, herr := a.telegramHash()
		if herr != nil {
			cx.Post(func() {
				a.setTelegramFeedback("Telegram 登录失败：" + herr.Error())
				a.finishTelegramOp()
			})
			return
		}
		storage, serr := a.telegramStorageAt(sessionPath, true)
		if serr != nil {
			cx.Post(func() {
				a.setTelegramFeedback("Telegram 登录失败：保存登录会话失败：" + serr.Error())
				a.finishTelegramOp()
			})
			return
		}
		client := gotdtelegram.NewClient(apiID, hash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
		runErr := client.Run(ctx, func(ctx context.Context) error {
			sess := auth.NewSession(client.Auth(), phone, auth.SessionOptions{})
			state, err := sess.Start(ctx)
			for {
				if err != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if state == nil {
						return err
					}
					msg := "Telegram 验证失败：" + err.Error()
					cx.Post(func() { a.setTelegramFeedback(msg) })
				}
				prompt := err == nil
				switch state.(type) {
				case auth.Ready:
					return nil
				case auth.WaitCode:
					cx.Post(func() {
						a.tgStep.Set(tgStepCode)
						if prompt {
							a.setTelegramFeedback("登录验证码已发送，请输入收到的验证码。")
						}
					})
					select {
					case code := <-login.codeCh:
						state, err = sess.Code(ctx, code)
					case <-ctx.Done():
						return ctx.Err()
					}
				case auth.WaitPassword:
					cx.Post(func() {
						a.tgStep.Set(tgStepPassword)
						if prompt {
							a.setTelegramFeedback("该账号开启了两步验证，请输入两步验证密码。")
						}
					})
					state, err = sess.Password(ctx, func(pctx context.Context, p *tg.AccountPassword) (*tg.InputCheckPasswordSRP, error) {
						select {
						case pw := <-login.passCh:
							return auth.PasswordHashFor([]byte(pw))(pctx, p)
						case <-pctx.Done():
							return nil, pctx.Err()
						}
					})
				default:
					return fmt.Errorf("当前验证方式不受支持（%T），请改用官方 Telegram 客户端登录后通过导出文件导入", state)
				}
			}
		})
		if runErr != nil {
			_ = os.Remove(sessionPath)
		}
		a.finishTelegramLogin(ctx, runErr)
	}()
}

func (a *app) finishTelegramLogin(ctx context.Context, runErr error) {
	cx := a.cx
	cx.Post(func() {
		a.tgQRImage.Set("")
		if runErr != nil {
			if ctx.Err() == nil {
				a.setTelegramFeedback("Telegram 登录失败：" + runErr.Error())
			}
			a.tgStep.Set(tgStepIdle)
		} else {
			a.tgStep.Set(tgStepDone)
			a.tgCodeDraft.Set("")
			a.tgPassDraft.Set("")
			a.tgAuthorized.Set(true)
			a.refreshTelegramState()
			a.setTelegramFeedback("Telegram 登录成功。点「同步」或下次打开时将增量补齐 Saved Messages。")
		}
		a.finishTelegramOp()
		a.maybeDownloadSelectedThumb()
		a.startTelegramThumbPrefetch()
	})
}

func (a *app) startTelegramQRLogin() {
	if a.tgOp.login != nil {
		a.setTelegramFeedback("Telegram 登录已在进行中。")
		return
	}
	if a.cfg.TelegramAPIID <= 0 {
		a.setTelegramFeedback("Telegram 登录失败：先在上方保存 api_id/api_hash。")
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpLogin)
	if !ok {
		return
	}
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	login := &telegramLogin{cancel: a.tgOp.cancel, codeCh: make(chan string, 1), passCh: make(chan string, 1)}
	a.tgOp.setLogin(login)
	a.tgQRImage.Set("")
	a.tgStep.Set(tgStepIdle)
	a.setTelegramFeedback("正在连接 Telegram 并生成登录二维码…")
	cx := a.cx
	go func() {
		hash, herr := a.telegramHash()
		if herr != nil {
			a.finishTelegramLogin(ctx, herr)
			return
		}
		storage, serr := a.telegramStorageAt(sessionPath, true)
		if serr != nil {
			a.finishTelegramLogin(ctx, fmt.Errorf("保存登录会话失败：%w", serr))
			return
		}
		runErr := telegramQRAuth(ctx, apiID, hash, storage,
			func(dataURL string) error {
				cx.Post(func() {
					if ctx.Err() != nil {
						return
					}
					a.tgQRImage.Set(dataURL)
					a.tgStep.Set(tgStepQR)
					a.setTelegramFeedback("用已登录的 Telegram 扫描二维码（Telegram → 设置 → 设备 → 关联设备）。")
				})
				return nil
			},
			func(pctx context.Context) (string, error) {
				cx.Post(func() {
					a.tgStep.Set(tgStepPassword)
					a.setTelegramFeedback("该账号开启了两步验证，请输入两步验证密码。")
				})
				select {
				case pw := <-login.passCh:
					return pw, nil
				case <-pctx.Done():
					return "", pctx.Err()
				}
			},
		)
		if runErr != nil {
			_ = os.Remove(sessionPath)
		}
		a.finishTelegramLogin(ctx, runErr)
	}()
}

var telegramQRAuth func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, show func(string) error, password func(context.Context) (string, error)) error = telegramLiveQRAuth

func telegramLiveQRAuth(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, show func(string) error, password func(context.Context) (string, error)) error {
	dispatcher := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(dispatcher)
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, UpdateHandler: dispatcher})
	return client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if st.Authorized {
			return nil
		}
		q := qrlogin.NewQR(client.API(), apiID, apiHash, qrlogin.Options{Migrate: client.MigrateTo, Password: password})
		_, err = q.Auth(ctx, loggedIn, func(_ context.Context, token qrlogin.Token) error {
			dataURL, err := telegramQRDataURL(token)
			if err != nil {
				return err
			}
			return show(dataURL)
		})
		return err
	})
}

func telegramQRDataURL(token qrlogin.Token) (string, error) {
	code, err := qr.Encode(token.URL(), qr.M)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}

func (a *app) submitTelegramCode() {
	code := strings.TrimSpace(a.tgCodeDraft.Get())
	if code == "" {
		return
	}
	if a.tgOp.login == nil {
		a.setTelegramFeedback("当前没有进行中的 Telegram 登录。")
		return
	}
	select {
	case a.tgOp.login.codeCh <- code:
		a.tgCodeDraft.Set("")
	default:
		a.setTelegramFeedback("验证码已提交，等待处理中。")
	}
}

func (a *app) submitTelegramPassword() {
	pw := a.tgPassDraft.Get()
	if strings.TrimSpace(pw) == "" {
		return
	}
	if a.tgOp.login == nil {
		a.setTelegramFeedback("当前没有进行中的 Telegram 登录。")
		return
	}
	select {
	case a.tgOp.login.passCh <- pw:
		a.tgPassDraft.Set("")
	default:
		a.setTelegramFeedback("密码已提交，等待处理中。")
	}
}

func (a *app) cancelTelegramLogin() {
	a.tgOp.cancelLogin()
	a.tgQRImage.Set("")
	a.tgStep.Set(tgStepIdle)
	a.setTelegramFeedback("已取消 Telegram 登录。")
}

func (a *app) logoutTelegram() {
	switch a.tgOp.planLogout() {
	case logoutAlreadyRunning:
		a.setTelegramFeedback("退出登录已在进行中")
		return
	case logoutBlocked:
		a.setTelegramFeedback("Telegram 操作正在进行中，请等待当前操作完成或取消后再试。")
		return
	case logoutCancelThenStart:
		a.tgOp.requestCancelAndLogout()
		a.setTelegramFeedback("正在取消当前 Telegram 操作，完成后将退出 Telegram 登录…")
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpLogout)
	if !ok {
		return
	}
	a.setTelegramFeedback("正在退出 Telegram 登录…")
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	go func() { a.runTelegramLogout(ctx, apiID, sessionPath) }()
}

func (a *app) executePendingLogout() {
	ctx, ok := a.beginTelegramOp(tgOpLogout)
	if !ok {
		return
	}
	a.setTelegramFeedback("正在退出 Telegram 登录…")
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	go func() {
		saved, _ := a.telegramStateNow(apiID, sessionPath)
		if !saved {
			cx.Post(func() {
				a.invalidateTelegramSession()
				a.setTelegramFeedback("已退出 Telegram 登录（本机会话已清除）。")
				a.finishTelegramOp()
			})
			return
		}
		a.runTelegramLogout(ctx, apiID, sessionPath)
	}()
}

var telegramLogoutServer func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage) error = telegramLiveLogout

func telegramLiveLogout(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage) error {
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	return client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return nil
		}
		_, err = client.API().AuthLogOut(ctx)
		return err
	})
}

func (a *app) runTelegramLogout(ctx context.Context, apiID int, sessionPath string) {
	cx := a.cx
	func() {
		hash, herr := a.telegramHash()
		serverSkipped := apiID <= 0 || herr != nil
		var serverErr error
		if !serverSkipped {
			storage, serr := a.telegramStorageAt(sessionPath, false)
			if serr != nil {
				serverErr = serr
			} else if runErr := telegramLogoutServer(ctx, apiID, hash, storage); runErr != nil {
				serverErr = runErr
			}
		}
		if serverErr != nil {
			msg := fmt.Sprintf("服务器登出失败：%v。本机会话仍保留，请重试。", serverErr)
			cx.Post(func() {
				a.setTelegramFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		if removeErr := os.Remove(sessionPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			msg := fmt.Sprintf("删除本地 Telegram 会话文件失败：%v。", removeErr)
			cx.Post(func() {
				a.setTelegramFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		if delErr := a.secrets.Delete(secretTelegramSessionKey); delErr != nil {
			msg := fmt.Sprintf("删除本地 Telegram 会话密钥失败：%v。", delErr)
			cx.Post(func() {
				a.setTelegramFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		cx.Post(func() {
			a.invalidateTelegramSession()
			if serverSkipped {
				a.setTelegramFeedback("已退出 Telegram 登录，本机会话已删除（服务器端登出已跳过：api 凭据不可用，仅删除本机会话）。")
			} else {
				a.setTelegramFeedback("已退出 Telegram 登录，本机会话已删除。")
			}
			a.finishTelegramOp()
		})
	}()
}

func (a *app) saveTelegramCreds() {
	idText := strings.TrimSpace(a.tgAPIIDDraft.Get())
	hash := strings.TrimSpace(a.tgAPIHashDraft.Get())
	apiID, err := strconv.Atoi(idText)
	if err != nil || apiID <= 0 {
		a.setTelegramFeedback("Telegram api 凭据保存失败：api_id 必须是正整数（见 my.telegram.org → API development tools）。")
		return
	}
	if hash == "" && !a.tgCredsSaved.Get() {
		a.setTelegramFeedback("Telegram api 凭据保存失败：先填 api_hash。")
		return
	}
	cx := a.cx
	go func() {
		if hash != "" {
			if err := a.secrets.Set(secretTelegramAPIHash, hash); err != nil {
				cx.Post(func() { a.setTelegramFeedback("Telegram api_hash 保存失败：" + err.Error()) })
				return
			}
		}
		cx.Post(func() {
			a.cfg.TelegramAPIID = apiID
			a.tgAPIIDDraft.Set(strconv.Itoa(apiID))
			a.tgAPIHashDraft.Set("")
			a.tgCredsSaved.Set(true)
			a.tgEditingCreds.Set(false)
			go func() {
				if err := a.updateSettings(func(s *settings) { s.TelegramAPIID = apiID }); err != nil {
					cx.Post(func() { a.setTelegramFeedback("api_id 已生效，但持久化失败：" + err.Error()) })
				}
			}()
			a.refreshTelegramState()
			a.setTelegramFeedback("Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
		})
	}()
}

func (a *app) maybeDownloadSelectedThumb() {
	it := a.selected.Get()
	if it == nil {
		return
	}
	a.maybeDownloadTelegramThumb(*it)
	a.maybeUpgradeTelegramOriginal(*it)
}

func (a *app) maybeUpgradeTelegramOriginal(it model.Item) {
	if !telegramOriginalEligible(it) {
		return
	}
	msgID, err := strconv.Atoi(it.ExternalID)
	if err != nil || msgID <= 0 {
		return
	}
	mediaDir := filepath.Join(a.cx.DataDir(), "media")
	if it.Media[0].LocalPath != telegramThumbPath(mediaDir, msgID) {
		return
	}
	if a.tgOriginalErrKey.Get() == it.Key() {
		return
	}
	if !a.canLoadTelegramOriginal(it) {
		return
	}
	a.loadSelectedOriginal()
}

func telegramThumbMediaEligible(it model.Item) bool {
	if it.Source != model.SourceTelegram || len(it.Media) == 0 {
		return false
	}
	if it.Kind == model.KindImage || it.Kind == model.KindVideo {
		return true
	}
	return it.Kind == model.KindLink && strings.HasPrefix(it.Media[0].MIME, "image/")
}

func telegramThumbEligible(it model.Item) bool {
	return telegramThumbMediaEligible(it) && it.Media[0].LocalPath == "" && it.Media[0].URL == ""
}

func (a *app) maybeDownloadTelegramThumb(it model.Item) {
	if !telegramThumbEligible(it) {
		return
	}
	if a.tgOp.blocksThumb() {
		return
	}
	if !telegramsrc.TelegramSessionFileExists(a.telegramSessionPath()) {
		return
	}
	key := it.Key()
	if a.tgThumbBusy && a.tgThumbKey == key {
		return
	}
	a.cancelTelegramThumb()
	a.cancelTelegramPrefetch()
	a.tgThumbSeq++
	seq := a.tgThumbSeq
	ctx, cancel := context.WithTimeout(context.Background(), telegramThumbTimeout)
	a.tgThumbCancel = cancel
	a.tgThumbBusy = true
	a.tgThumbKey = key
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	go func() {
		path, err := a.downloadTelegramThumbnail(ctx, apiID, it)
		cx.Post(func() {
			if seq != a.tgThumbSeq {
				return
			}
			cancel()
			a.tgThumbBusy = false
			a.tgThumbKey = ""
			a.tgThumbCancel = nil
			if err != nil {
				if errors.Is(err, errTelegramNotLoggedIn) {
					a.invalidateTelegramSession()
				}
			} else if a.st.SetMediaLocalPath(key, path) {
				a.refresh()
			}
			a.tryAutoSyncTelegram()
			a.startTelegramThumbPrefetch()
		})
	}()
}

func (a *app) thumbPrefetchCandidates() []model.Item {
	var out []model.Item
	for _, it := range a.st.Items() {
		if !telegramThumbEligible(it) {
			continue
		}
		if id, err := strconv.Atoi(it.ExternalID); err != nil || id <= 0 {
			continue
		}
		out = append(out, it)
	}
	return out
}

var telegramThumbFetchMany func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgIDs []int) (map[int][]byte, error) = telegramLiveThumbFetchMany

func telegramLiveThumbFetchMany(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgIDs []int) (map[int][]byte, error) {
	out := map[int][]byte{}
	if len(msgIDs) == 0 {
		return out, nil
	}
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		for start := 0; start < len(msgIDs); start += 25 {
			end := min(start+25, len(msgIDs))
			chunk := msgIDs[start:end]
			input := make([]tg.InputMessageClass, 0, len(chunk))
			for _, id := range chunk {
				input = append(input, &tg.InputMessageID{ID: id})
			}
			var resp tg.MessagesMessagesClass
			for retries := 0; ; retries++ {
				resp, err = client.API().MessagesGetMessages(ctx, input)
				if err == nil {
					break
				}
				d, ok := tgerr.AsFloodWait(err)
				if !ok || retries >= 5 {
					return err
				}
				wait := min(d+time.Second, 120*time.Second)
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				}
			}
			msgs, _, _ := telegramHistoryMessages(resp)
			byID := make(map[int]*tg.Message, len(msgs))
			for _, m := range msgs {
				if m != nil {
					byID[m.ID] = m
				}
			}
			for _, id := range chunk {
				m := byID[id]
				if m == nil {
					continue
				}
				loc, ok := telegramsrc.TelegramThumbLocation(m)
				if !ok {
					continue
				}
				w := &limitedThumbWriter{limit: telegramThumbMaxBytes}
				if _, err := client.Download(loc).Stream(ctx, w); err != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					continue
				}
				if w.buf.Len() > 0 {
					out[id] = append([]byte(nil), w.buf.Bytes()...)
				}
			}
		}
		return nil
	})
	return out, runErr
}

func (a *app) startTelegramThumbPrefetch() {
	if a.tgPrefetchBusy || a.tgThumbBusy || a.tgOp.blocks(a.busyTelegram.Get()) {
		return
	}
	if !a.telegramLoggedIn() || !telegramsrc.TelegramSessionFileExists(a.telegramSessionPath()) {
		return
	}
	candidates := a.thumbPrefetchCandidates()
	if len(candidates) == 0 {
		return
	}
	a.tgPrefetchSeq++
	seq := a.tgPrefetchSeq
	ctx, cancel := context.WithCancel(a.cx.Context())
	a.tgPrefetchCancel = cancel
	a.tgPrefetchBusy = true
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	mediaDir := filepath.Join(a.cx.DataDir(), "media")
	go func() {
		var runErr error
		hash, herr := a.telegramHash()
		if herr != nil {
			runErr = herr
		} else if storage, serr := a.telegramStorageAt(sessionPath, false); serr != nil {
			runErr = serr
		} else {
			const batchSize = 50
			for start := 0; start < len(candidates); start += batchSize {
				if ctx.Err() != nil {
					return
				}
				end := min(start+batchSize, len(candidates))
				chunk := candidates[start:end]
				ids := make([]int, 0, len(chunk))
				byID := make(map[int]model.Item, len(chunk))
				for _, it := range chunk {
					id, err := strconv.Atoi(it.ExternalID)
					if err != nil || id <= 0 {
						continue
					}
					ids = append(ids, id)
					byID[id] = it
				}
				data, err := telegramThumbFetchMany(ctx, apiID, hash, storage, ids)
				if len(data) > 0 {
					batchPaths := map[string]string{}
					if mkerr := os.MkdirAll(mediaDir, 0o700); mkerr == nil {
						for id, bytes := range data {
							if len(bytes) == 0 || len(bytes) > telegramThumbMaxBytes {
								continue
							}
							it, ok := byID[id]
							if !ok {
								continue
							}
							path := telegramMediaPath(mediaDir, id, it)
							if werr := os.WriteFile(path, bytes, 0o600); werr != nil {
								continue
							}
							batchPaths[it.Key()] = path
						}
					}
					if len(batchPaths) > 0 {
						cx.Post(func() {
							if seq != a.tgPrefetchSeq {
								return
							}
							if a.st.SetMediaLocalPaths(batchPaths) > 0 {
								a.refresh()
							}
						})
					}
				}
				if err != nil {
					runErr = err
					break
				}
			}
		}
		cx.Post(func() {
			if seq != a.tgPrefetchSeq {
				return
			}
			cancel()
			a.tgPrefetchBusy = false
			a.tgPrefetchCancel = nil
			if errors.Is(runErr, errTelegramNotLoggedIn) {
				a.invalidateTelegramSession()
			}
		})
	}()
}

var telegramThumbFetch func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) = telegramLiveThumbFetch

type limitedThumbWriter struct {
	buf   bytes.Buffer
	limit int64
}

func (w *limitedThumbWriter) Write(p []byte) (int, error) {
	if int64(w.buf.Len())+int64(len(p)) > w.limit {
		return 0, fmt.Errorf("telegram thumbnail exceeds %d bytes", w.limit)
	}
	return w.buf.Write(p)
}

func telegramLiveThumbFetch(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	var data []byte
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		var resp tg.MessagesMessagesClass
		for retries := 0; ; retries++ {
			resp, err = client.API().MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}})
			if err == nil {
				break
			}
			d, ok := tgerr.AsFloodWait(err)
			if !ok || retries >= 5 {
				return err
			}
			wait := min(d+time.Second, 120*time.Second)
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
		msgs, _, _ := telegramHistoryMessages(resp)
		var found *tg.Message
		for _, m := range msgs {
			if m.ID == msgID {
				found = m
				break
			}
		}
		if found == nil {
			return errors.New("telegram message not found")
		}
		loc, ok := telegramsrc.TelegramThumbLocation(found)
		if !ok {
			return errors.New("telegram message has no downloadable thumbnail")
		}
		w := &limitedThumbWriter{limit: telegramThumbMaxBytes}
		if _, err := client.Download(loc).Stream(ctx, w); err != nil {
			return err
		}
		if w.buf.Len() == 0 {
			return errors.New("telegram thumbnail empty")
		}
		data = w.buf.Bytes()
		return nil
	})
	if runErr != nil {
		return nil, runErr
	}
	return data, nil
}

var telegramOriginalFetch func(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) = telegramLiveOriginalFetch

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int64
	what  string
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if int64(w.buf.Len())+int64(len(p)) > w.limit {
		return 0, fmt.Errorf("telegram %s exceeds %d bytes", w.what, w.limit)
	}
	return w.buf.Write(p)
}

func telegramLiveOriginalFetch(ctx context.Context, apiID int, apiHash string, storage *telegramsrc.EncryptedSessionStorage, msgID int) ([]byte, error) {
	client := gotdtelegram.NewClient(apiID, apiHash, gotdtelegram.Options{SessionStorage: storage, NoUpdates: true})
	var data []byte
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		var resp tg.MessagesMessagesClass
		for retries := 0; ; retries++ {
			resp, err = client.API().MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}})
			if err == nil {
				break
			}
			d, ok := tgerr.AsFloodWait(err)
			if !ok || retries >= 5 {
				return err
			}
			wait := min(d+time.Second, 120*time.Second)
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
		msgs, _, _ := telegramHistoryMessages(resp)
		var found *tg.Message
		for _, m := range msgs {
			if m.ID == msgID {
				found = m
				break
			}
		}
		if found == nil {
			return errors.New("telegram message not found")
		}
		loc, ok := telegramsrc.TelegramOriginalLocation(found)
		if !ok {
			return errors.New("telegram message has no downloadable original")
		}
		w := &limitedBuffer{limit: telegramOriginalMaxBytes, what: "original"}
		if _, err := client.Download(loc).Stream(ctx, w); err != nil {
			return err
		}
		if w.buf.Len() == 0 {
			return errors.New("telegram original empty")
		}
		data = w.buf.Bytes()
		return nil
	})
	if runErr != nil {
		return nil, runErr
	}
	return data, nil
}

func (a *app) downloadTelegramOriginal(ctx context.Context, apiID int, externalID, mime string) (string, error) {
	if apiID <= 0 {
		return "", errors.New("telegram api_id missing")
	}
	msgID, err := strconv.Atoi(externalID)
	if err != nil || msgID <= 0 {
		return "", errors.New("telegram message id invalid")
	}
	hash, ok, err := a.secrets.Get(secretTelegramAPIHash)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(hash) == "" {
		return "", errors.New("telegram api_hash missing")
	}
	storage, err := a.telegramStorageAt(a.telegramSessionPath(), false)
	if err != nil {
		return "", err
	}
	data, err := telegramOriginalFetch(ctx, apiID, strings.TrimSpace(hash), storage, msgID)
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > telegramOriginalMaxBytes {
		return "", fmt.Errorf("telegram original size %d out of range", len(data))
	}
	dir := filepath.Join(a.cx.DataDir(), "media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := telegramOriginalPath(dir, msgID, mime)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (a *app) downloadTelegramThumbnail(ctx context.Context, apiID int, it model.Item) (string, error) {
	if apiID <= 0 {
		return "", errors.New("telegram api_id missing")
	}
	msgID, err := strconv.Atoi(it.ExternalID)
	if err != nil {
		return "", err
	}
	hash, ok, err := a.secrets.Get(secretTelegramAPIHash)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(hash) == "" {
		return "", errors.New("telegram api_hash missing")
	}
	storage, err := a.telegramStorageAt(a.telegramSessionPath(), false)
	if err != nil {
		return "", err
	}
	data, err := telegramThumbFetch(ctx, apiID, strings.TrimSpace(hash), storage, msgID)
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > telegramThumbMaxBytes {
		return "", fmt.Errorf("telegram media size %d out of range", len(data))
	}
	dir := filepath.Join(a.cx.DataDir(), "media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := telegramMediaPath(dir, msgID, it)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
