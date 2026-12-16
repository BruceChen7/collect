package main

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

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"

	"collect/internal/model"
	"collect/internal/sources"
)

const (
	secretTelegramAPIHash    = "telegram_api_hash"
	secretTelegramSessionKey = "telegram_session_key"

	tgStepIdle     = "idle"
	tgStepCode     = "code"
	tgStepPassword = "password"
	tgStepDone     = "done"

	tgOpLogin  = "login"
	tgOpLogout = "logout"
	tgOpSync   = "sync"
	tgOpThumb  = "thumb"

	telegramOpTimeout       = 10 * time.Minute
	telegramThumbTimeout    = 60 * time.Second
	telegramThumbMaxBytes   = 4 << 20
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

func (a *app) telegramSessionKey(create bool) ([]byte, error) {
	v, ok, err := a.cx.Secrets().Get(secretTelegramSessionKey)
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
	if err := a.cx.Secrets().Set(secretTelegramSessionKey, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, err
	}
	return key, nil
}

func (a *app) telegramStorageAt(sessionPath string, createKey bool) (*sources.EncryptedSessionStorage, error) {
	key, err := a.telegramSessionKey(createKey)
	if err != nil {
		return nil, err
	}
	if len(key) == 0 {
		return nil, errors.New("telegram session key missing")
	}
	return sources.NewEncryptedSessionStorage(sessionPath, key)
}

func (a *app) telegramHash() (string, error) {
	hash, ok, err := a.cx.Secrets().Get(secretTelegramAPIHash)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(hash) == "" {
		return "", errors.New("api_hash 未设置：先在「设置」填写 my.telegram.org 申请的 api_id/api_hash")
	}
	return strings.TrimSpace(hash), nil
}

func (a *app) telegramStateNow(apiID int, sessionPath string) (saved, creds bool) {
	if sources.TelegramSessionFileExists(sessionPath) {
		if v, ok, err := a.cx.Secrets().Get(secretTelegramSessionKey); err == nil && ok {
			if decoded, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(v)); derr == nil && len(decoded) == 32 {
				if storage, serr := sources.NewEncryptedSessionStorage(sessionPath, decoded); serr == nil {
					if _, lerr := storage.LoadSession(context.Background()); lerr == nil {
						saved = true
					}
				}
			}
		}
	}
	if apiID > 0 {
		if v, ok, err := a.cx.Secrets().Get(secretTelegramAPIHash); err == nil && ok && strings.TrimSpace(v) != "" {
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
			a.tryAutoSyncTelegram()
		})
	}()
}

func (a *app) tryAutoSyncTelegram() {
	if a.tgSessionSaved.Get() && !a.tgAutoSynced && a.syncTelegramLive() {
		a.tgAutoSynced = true
	}
}

func (a *app) beginTelegramOp(kind string) (context.Context, bool) {
	if a.busyTelegram.Get() || a.tgOpCancel != nil || a.tgLogin != nil {
		a.setFeedback("Telegram 操作正在进行中，请等待当前操作完成或取消后再试。")
		return nil, false
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if kind == tgOpThumb {
		ctx, cancel = context.WithTimeout(context.Background(), telegramThumbTimeout)
	} else if kind == tgOpSync || kind == tgOpLogout {
		ctx, cancel = context.WithTimeout(context.Background(), telegramOpTimeout)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	a.tgOpCancel = cancel
	a.tgOpKind = kind
	return ctx, true
}

func (a *app) finishTelegramOp() {
	if a.tgOpKind == tgOpSync || a.tgOpKind == tgOpThumb {
		a.busyTelegram.Set(false)
	}
	a.tgOpCancel = nil
	a.tgOpKind = ""
	a.tgLogin = nil
	if a.tgPendingLogout {
		a.tgPendingLogout = false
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
	a.setFeedback("正在同步 Telegram（增量补齐 Saved Messages）…")
	cx := a.cx
	cfgSnap := a.cfg
	apiID := cfgSnap.TelegramAPIID
	cursor := cfgSnap.TelegramSyncCursor
	sessionPath := a.telegramSessionPath()
	if !cfgSnap.TelegramSyncSeeded {
		seed := sources.TelegramWatermark(a.st.Items())
		if err := a.updateSettings(func(s *settings) {
			s.TelegramSyncCursor = seed
			s.TelegramSyncSeeded = true
		}); err != nil {
			a.setFeedback("Telegram 同步失败：保存同步游标失败：" + err.Error())
			a.finishTelegramOp()
			return true
		}
		a.cfg.TelegramSyncCursor = seed
		a.cfg.TelegramSyncSeeded = true
		cursor = seed
	}
	go func() {
		items, newCursor, err := a.fetchTelegramCatchUp(ctx, apiID, sessionPath, cursor)
		cx.Post(func() {
			added := 0
			if len(items) > 0 {
				added = a.st.Upsert(items)
				a.refresh()
			}
			switch {
			case err == nil:
				a.tgAuthorized.Set(true)
				a.tgStep.Set(tgStepDone)
				a.setFeedback(fmt.Sprintf("Telegram 同步完成：共 %d 条，新增 %d 条。", len(items), added))
				go func() {
					if serr := a.updateSettings(func(s *settings) {
						s.TelegramSyncCursor = newCursor
						s.TelegramSyncSeeded = true
					}); serr != nil {
						cx.Post(func() {
							a.setFeedback(fmt.Sprintf("Telegram 同步完成：共 %d 条，新增 %d 条，但同步游标未持久化：%v（下次同步会重新补齐）。", len(items), added, serr))
							a.finishTelegramOp()
							a.maybeDownloadSelectedThumb()
						})
						return
					}
					cx.Post(func() {
						a.cfg.TelegramSyncCursor = newCursor
						a.cfg.TelegramSyncSeeded = true
						a.finishTelegramOp()
						a.maybeDownloadSelectedThumb()
					})
				}()
				return
			case errors.Is(err, errTelegramNotLoggedIn):
				a.tgStateSeq++
				a.tgAuthorized.Set(false)
				a.tgSessionSaved.Set(false)
				a.tgStep.Set(tgStepIdle)
				a.tgAutoSynced = false
				a.setFeedback("Telegram 同步失败：登录会话已失效，请在「设置」里重新登录，或改用导出文件导入。")
			default:
				a.tgStep.Set(tgStepIdle)
				msg := "Telegram 同步失败：" + err.Error()
				if len(items) > 0 {
					msg += fmt.Sprintf("（已保留本次拉到的 %d 条，下次同步会补齐剩余）", len(items))
				}
				a.setFeedback(msg)
			}
			a.finishTelegramOp()
			a.maybeDownloadSelectedThumb()
		})
	}()
	return true
}

var telegramLiveFetch func(ctx context.Context, apiID int, apiHash string, storage *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) = telegramLiveCatchUp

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

func telegramLiveCatchUp(ctx context.Context, apiID int, apiHash string, storage *sources.EncryptedSessionStorage, watermark int) ([]model.Item, int, error) {
	client := telegram.NewClient(apiID, apiHash, telegram.Options{SessionStorage: storage, NoUpdates: true})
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
		fetch := func(fctx context.Context, minID, offsetID, limit int) (sources.TelegramHistoryPage, error) {
			resp, err := api.MessagesGetHistory(fctx, &tg.MessagesGetHistoryRequest{
				Peer: &tg.InputPeerSelf{}, MinID: minID, OffsetID: offsetID, Limit: limit,
			})
			if err != nil {
				return sources.TelegramHistoryPage{}, err
			}
			msgs, rawCount, pageMinID := telegramHistoryMessages(resp)
			return sources.TelegramHistoryPage{Messages: msgs, RawCount: rawCount, MinID: pageMinID}, nil
		}
		var cerr error
		items, newCursor, cerr = sources.CatchUpTelegram(ctx, fetch, watermark, 100, time.Now(), nil)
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
		a.setFeedback("Telegram 登录失败：先填手机号（带国家区号，如 +86…）。")
		return
	}
	if a.tgLogin != nil {
		a.setFeedback("Telegram 登录已在进行中。")
		return
	}
	if a.cfg.TelegramAPIID <= 0 {
		a.setFeedback("Telegram 登录失败：先在上方保存 api_id/api_hash。")
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpLogin)
	if !ok {
		return
	}
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	login := &telegramLogin{cancel: a.tgOpCancel, codeCh: make(chan string, 1), passCh: make(chan string, 1)}
	a.tgLogin = login
	a.tgStep.Set(tgStepIdle)
	a.setFeedback("正在连接 Telegram 并发送登录验证码…")
	cx := a.cx
	go func() {
		hash, herr := a.telegramHash()
		if herr != nil {
			cx.Post(func() {
				a.setFeedback("Telegram 登录失败：" + herr.Error())
				a.finishTelegramOp()
			})
			return
		}
		storage, serr := a.telegramStorageAt(sessionPath, true)
		if serr != nil {
			cx.Post(func() {
				a.setFeedback("Telegram 登录失败：保存登录会话失败：" + serr.Error())
				a.finishTelegramOp()
			})
			return
		}
		client := telegram.NewClient(apiID, hash, telegram.Options{SessionStorage: storage, NoUpdates: true})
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
					cx.Post(func() { a.setFeedback(msg) })
				}
				prompt := err == nil
				switch state.(type) {
				case auth.Ready:
					return nil
				case auth.WaitCode:
					cx.Post(func() {
						a.tgStep.Set(tgStepCode)
						if prompt {
							a.setFeedback("登录验证码已发送，请输入收到的验证码。")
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
							a.setFeedback("该账号开启了两步验证，请输入两步验证密码。")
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
		cx.Post(func() {
			if runErr != nil {
				if ctx.Err() == nil {
					a.setFeedback("Telegram 登录失败：" + runErr.Error())
				}
				a.tgStep.Set(tgStepIdle)
			} else {
				a.tgStep.Set(tgStepDone)
				a.tgCodeDraft.Set("")
				a.tgPassDraft.Set("")
				a.tgAuthorized.Set(true)
				a.refreshTelegramState()
				a.setFeedback("Telegram 登录成功。点「同步」或下次打开时将增量补齐 Saved Messages。")
			}
			a.finishTelegramOp()
		})
	}()
}

func (a *app) submitTelegramCode() {
	code := strings.TrimSpace(a.tgCodeDraft.Get())
	if code == "" {
		return
	}
	if a.tgLogin == nil {
		a.setFeedback("当前没有进行中的 Telegram 登录。")
		return
	}
	select {
	case a.tgLogin.codeCh <- code:
		a.tgCodeDraft.Set("")
	default:
		a.setFeedback("验证码已提交，等待处理中。")
	}
}

func (a *app) submitTelegramPassword() {
	pw := a.tgPassDraft.Get()
	if strings.TrimSpace(pw) == "" {
		return
	}
	if a.tgLogin == nil {
		a.setFeedback("当前没有进行中的 Telegram 登录。")
		return
	}
	select {
	case a.tgLogin.passCh <- pw:
		a.tgPassDraft.Set("")
	default:
		a.setFeedback("密码已提交，等待处理中。")
	}
}

func (a *app) cancelTelegramLogin() {
	if a.tgLogin != nil {
		a.tgLogin.cancel()
	}
	a.tgStep.Set(tgStepIdle)
	a.setFeedback("已取消 Telegram 登录。")
}

func (a *app) logoutTelegram() {
	if a.tgOpKind == tgOpLogout {
		a.setFeedback("退出登录已在进行中")
		return
	}
	if a.tgOpCancel != nil || a.tgLogin != nil {
		if a.tgOpKind != tgOpSync && a.tgOpKind != tgOpLogin {
			a.setFeedback("Telegram 操作正在进行中，请等待当前操作完成或取消后再试。")
			return
		}
		if a.tgOpCancel != nil {
			a.tgOpCancel()
		}
		if a.tgLogin != nil && a.tgLogin.cancel != nil {
			a.tgLogin.cancel()
		}
		a.tgPendingLogout = true
		a.setFeedback("正在取消当前 Telegram 操作，完成后将退出 Telegram 登录…")
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpLogout)
	if !ok {
		return
	}
	a.setFeedback("正在退出 Telegram 登录…")
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	go func() { a.runTelegramLogout(ctx, apiID, sessionPath) }()
}

func (a *app) executePendingLogout() {
	ctx, ok := a.beginTelegramOp(tgOpLogout)
	if !ok {
		return
	}
	a.setFeedback("正在退出 Telegram 登录…")
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	sessionPath := a.telegramSessionPath()
	go func() {
		saved, _ := a.telegramStateNow(apiID, sessionPath)
		if !saved {
			cx.Post(func() {
				a.tgStateSeq++
				a.tgSessionSaved.Set(false)
				a.tgAuthorized.Set(false)
				a.tgAutoSynced = false
				a.tgStep.Set(tgStepIdle)
				a.setFeedback("已退出 Telegram 登录（本机会话已清除）。")
				a.finishTelegramOp()
			})
			return
		}
		a.runTelegramLogout(ctx, apiID, sessionPath)
	}()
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
			} else {
				client := telegram.NewClient(apiID, hash, telegram.Options{SessionStorage: storage, NoUpdates: true})
				runErr := client.Run(ctx, func(ctx context.Context) error {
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
				if runErr != nil {
					serverErr = runErr
				}
			}
		}
		if serverErr != nil {
			msg := fmt.Sprintf("服务器登出失败：%v。本机会话仍保留，请重试。", serverErr)
			cx.Post(func() {
				a.setFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		if removeErr := os.Remove(sessionPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			msg := fmt.Sprintf("删除本地 Telegram 会话文件失败：%v。", removeErr)
			cx.Post(func() {
				a.setFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		if delErr := a.cx.Secrets().Delete(secretTelegramSessionKey); delErr != nil {
			msg := fmt.Sprintf("删除本地 Telegram 会话密钥失败：%v。", delErr)
			cx.Post(func() {
				a.setFeedback(msg)
				a.refreshTelegramState()
				a.finishTelegramOp()
			})
			return
		}
		cx.Post(func() {
			a.tgStateSeq++
			a.tgSessionSaved.Set(false)
			a.tgAuthorized.Set(false)
			a.tgAutoSynced = false
			a.tgStep.Set(tgStepIdle)
			if serverSkipped {
				a.setFeedback("已退出 Telegram 登录，本机会话已删除（服务器端登出已跳过：api 凭据不可用，仅删除本机会话）。")
			} else {
				a.setFeedback("已退出 Telegram 登录，本机会话已删除。")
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
		a.setFeedback("Telegram api 凭据保存失败：api_id 必须是正整数（见 my.telegram.org → API development tools）。")
		return
	}
	if hash == "" && !a.tgCredsSaved.Get() {
		a.setFeedback("Telegram api 凭据保存失败：先填 api_hash。")
		return
	}
	cx := a.cx
	go func() {
		if hash != "" {
			if err := cx.Secrets().Set(secretTelegramAPIHash, hash); err != nil {
				cx.Post(func() { a.setFeedback("Telegram api_hash 保存失败：" + err.Error()) })
				return
			}
		}
		cx.Post(func() {
			a.cfg.TelegramAPIID = apiID
			a.tgAPIIDDraft.Set(strconv.Itoa(apiID))
			a.tgAPIHashDraft.Set("")
			go func() {
				if err := a.updateSettings(func(s *settings) { s.TelegramAPIID = apiID }); err != nil {
					cx.Post(func() { a.setFeedback("api_id 已生效，但持久化失败：" + err.Error()) })
				}
			}()
			a.refreshTelegramState()
			a.setFeedback("Telegram api 凭据已保存（api_hash 在系统钥匙串中）。")
		})
	}()
}

func (a *app) maybeDownloadSelectedThumb() {
	if it := a.selected.Get(); it != nil {
		a.maybeDownloadTelegramThumb(*it)
	}
}

func (a *app) maybeDownloadTelegramThumb(it model.Item) {
	if it.Source != model.SourceTelegram || len(it.Media) == 0 || it.Media[0].LocalPath != "" {
		return
	}
	if it.Kind != model.KindImage && it.Kind != model.KindVideo {
		return
	}
	if a.tgThumbBusy || a.busyTelegram.Get() || a.tgOpCancel != nil || a.tgLogin != nil {
		return
	}
	if !sources.TelegramSessionFileExists(a.telegramSessionPath()) {
		return
	}
	ctx, ok := a.beginTelegramOp(tgOpThumb)
	if !ok {
		return
	}
	a.busyTelegram.Set(true)
	a.tgThumbBusy = true
	cx := a.cx
	apiID := a.cfg.TelegramAPIID
	key := it.Key()
	extID := it.ExternalID
	go func() {
		path, err := a.downloadTelegramThumbnail(ctx, apiID, extID)
		cx.Post(func() {
			a.tgThumbBusy = false
			a.finishTelegramOp()
			if err != nil {
				if errors.Is(err, errTelegramNotLoggedIn) {
					a.tgSessionSaved.Set(false)
					a.tgAuthorized.Set(false)
					a.tgStep.Set(tgStepIdle)
				}
			} else if a.st.SetMediaLocalPath(key, path) {
				a.refresh()
			}
			a.tryAutoSyncTelegram()
		})
	}()
}

var telegramThumbFetch func(ctx context.Context, apiID int, apiHash string, storage *sources.EncryptedSessionStorage, msgID int) ([]byte, error) = telegramLiveThumbFetch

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

func telegramLiveThumbFetch(ctx context.Context, apiID int, apiHash string, storage *sources.EncryptedSessionStorage, msgID int) ([]byte, error) {
	client := telegram.NewClient(apiID, apiHash, telegram.Options{SessionStorage: storage, NoUpdates: true})
	var data []byte
	runErr := client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			return errTelegramNotLoggedIn
		}
		resp, err := client.API().MessagesGetMessages(ctx, []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}})
		if err != nil {
			return err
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
		loc, ok := sources.TelegramThumbLocation(found)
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

func (a *app) downloadTelegramThumbnail(ctx context.Context, apiID int, externalID string) (string, error) {
	if apiID <= 0 {
		return "", errors.New("telegram api_id missing")
	}
	msgID, err := strconv.Atoi(externalID)
	if err != nil {
		return "", err
	}
	hash, ok, err := a.cx.Secrets().Get(secretTelegramAPIHash)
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
		return "", fmt.Errorf("telegram thumbnail size %d out of range", len(data))
	}
	dir := filepath.Join(a.cx.DataDir(), "media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "telegram-"+strconv.Itoa(msgID)+".jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
