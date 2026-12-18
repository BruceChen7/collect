package app

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

const secretRaindropToken = "raindrop_token"

const (
	secretYouTubeRefreshToken       = "youtube_refresh_token"
	secretYouTubeCustomClientSecret = "youtube_custom_client_secret"
	secretSyncKey                   = "sync_key"
)

const (
	tokenStateNone        = "none"
	tokenStateSaved       = "saved"
	tokenStateEnv         = "env"
	tokenStateUnavailable = "unavailable"
	tokenStateError       = "error"
)

func (a *app) secretExists() (bool, error) {
	_, ok, err := a.cx.Secrets().Get(secretRaindropToken)
	return ok, err
}

func (a *app) tokenStateNow() (string, bool, error) {
	saved, err := a.secretExists()
	if strings.TrimSpace(os.Getenv("RAINDROP_TOKEN")) != "" {
		return tokenStateEnv, saved, err
	}
	switch {
	case err != nil && errors.Is(err, core.ErrSecretsUnavailable):
		return tokenStateUnavailable, false, err
	case err != nil:
		return tokenStateError, false, err
	case saved:
		return tokenStateSaved, true, nil
	default:
		return tokenStateNone, false, nil
	}
}

func (a *app) resolveRaindropToken() (string, error) {
	env := os.Getenv("RAINDROP_TOKEN")
	if strings.TrimSpace(env) != "" {
		return pickToken(env, ""), nil
	}
	v, ok, err := a.cx.Secrets().Get(secretRaindropToken)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return pickToken(env, v), nil
}

func (a *app) refreshTokenState() {
	a.tokenSeq++
	seq := a.tokenSeq
	cx := a.cx
	go func() {
		state, saved, _ := a.tokenStateNow()
		cx.Post(func() {
			if seq != a.tokenSeq {
				return
			}
			a.tokenState.Set(state)
			a.secretSaved.Set(saved)
		})
	}()
}

func (a *app) saveRaindropToken(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	cx := a.cx
	go func() {
		err := cx.Secrets().Set(secretRaindropToken, value)
		state, saved, _ := a.tokenStateNow()
		cx.Post(func() {
			a.tokenSeq++
			a.tokenState.Set(state)
			a.secretSaved.Set(saved)
			if err != nil {
				msg := "Raindrop token 保存失败：" + err.Error()
				if errors.Is(err, core.ErrSecretsUnavailable) {
					msg += "（当前平台没有安全存储，请用环境变量 RAINDROP_TOKEN。）"
				}
				a.setRaindropFeedback(msg)
				return
			}
			a.tokenDraft.Set("")
			a.setRaindropFeedback("Raindrop token 已存入系统钥匙串，之后点「同步 Raindrop」即可使用。")
		})
	}()
}

func (a *app) clearRaindropToken() {
	cx := a.cx
	go func() {
		err := cx.Secrets().Delete(secretRaindropToken)
		state, saved, _ := a.tokenStateNow()
		cx.Post(func() {
			a.tokenSeq++
			a.tokenState.Set(state)
			a.secretSaved.Set(saved)
			if err != nil {
				a.setRaindropFeedback("清除 Raindrop token 失败：" + err.Error())
				return
			}
			a.setRaindropFeedback("已清除保存的 Raindrop token。")
		})
	}()
}

func (a *app) pickTelegramExport() {
	cx := a.cx
	cx.PickFiles(core.PickFilesOptions{
		Title:  "选择 Telegram 导出 JSON",
		Button: "选择",
		Types:  []string{".json"},
	}, func(files []core.File, err error) {
		if err != nil {
			msg := "选择文件失败：" + err.Error()
			cx.Post(func() { a.setTelegramFeedback(msg) })
			return
		}
		if len(files) == 0 {
			return
		}
		f := files[0]
		if f.Temporary {
			rc, err := f.Open()
			if err != nil {
				msg := "Telegram 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setTelegramFeedback(msg) })
				return
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				msg := "Telegram 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setTelegramFeedback(msg) })
				return
			}
			cx.Post(func() { a.importTelegramBytes(data, nil) })
			return
		}
		if f.Path == "" {
			msg := "Telegram 导入失败：所选文件没有可读路径。"
			cx.Post(func() { a.setTelegramFeedback(msg) })
			return
		}
		path := f.Path
		onSuccess := func(importMsg string) {
			a.cfg.TelegramExportPath = path
			a.telegramPath.Set(pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), path))
			go func() {
				if err := a.updateSettings(func(s *settings) { s.TelegramExportPath = path }); err != nil {
					cx.Post(func() {
						a.setTelegramFeedback(importMsg + "但记住导出路径失败：" + err.Error())
					})
				}
			}()
		}
		cx.Post(func() { a.importTelegramFile(path, onSuccess) })
	})
}
