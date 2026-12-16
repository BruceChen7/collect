package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/sources"
)

const secretRaindropToken = "raindrop_token"

const (
	tokenStateNone        = "none"
	tokenStateSaved       = "saved"
	tokenStateEnv         = "env"
	tokenStateUnavailable = "unavailable"
	tokenStateError       = "error"
)

type feedSettings struct {
	URL          string `json:"url"`
	Title        string `json:"title,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

type settings struct {
	TelegramExportPath     string         `json:"telegram_export_path"`
	TelegramAPIID          int            `json:"telegram_api_id,omitempty"`
	TelegramSyncCursor     int            `json:"telegram_sync_cursor,omitempty"`
	TelegramSyncSeeded     bool           `json:"telegram_sync_seeded,omitempty"`
	Feeds                  []feedSettings `json:"feeds,omitempty"`
	FeedsSeeded            bool           `json:"feeds_seeded,omitempty"`
	RSSPollIntervalMinutes int            `json:"rss_poll_interval_minutes,omitempty"`
}

func feedSettingsFromSource(f sources.Feed) feedSettings {
	return feedSettings{URL: f.URL, Title: f.Title, ETag: f.ETag, LastModified: f.LastModified}
}

func sourceFeedFromSettings(f feedSettings) sources.Feed {
	return sources.Feed{URL: f.URL, Title: f.Title, ETag: f.ETag, LastModified: f.LastModified}
}

func (a *app) reloadFeedsFromDisk() error {
	s, err := loadSettings(filepath.Join(a.cx.DataDir(), "settings.json"))
	if err != nil {
		return err
	}
	a.cfg.Feeds = append([]feedSettings(nil), s.Feeds...)
	a.cfg.FeedsSeeded = s.FeedsSeeded
	if a.feedsSig != nil {
		a.feedsSig.Set(append([]feedSettings(nil), s.Feeds...))
	}
	return nil
}

var settingsMu sync.Mutex

func updateSettingsFile(path string, mut func(*settings)) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s, err := loadSettings(path)
	if err != nil {
		return err
	}
	mut(&s)
	return saveSettings(path, s)
}

func (a *app) updateSettings(mut func(*settings)) error {
	return updateSettingsFile(filepath.Join(a.cx.DataDir(), "settings.json"), mut)
}

func loadSettings(path string) (settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settings{}, nil
		}
		return settings{}, err
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, err
	}
	return s, nil
}

func saveSettings(path string, s settings) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func pickToken(env, secret string) string {
	if v := strings.TrimSpace(env); v != "" {
		return v
	}
	return strings.TrimSpace(secret)
}

func pickTelegramPath(env, saved string) string {
	if v := strings.TrimSpace(env); v != "" {
		return v
	}
	return strings.TrimSpace(saved)
}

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

func (a *app) openSettings() {
	a.tokenDraft.Set("")
	a.settingsOpen.Set(true)
	a.refreshTokenState()
	a.refreshTelegramState()
}

func (a *app) closeSettings() {
	a.tokenDraft.Set("")
	a.tgCodeDraft.Set("")
	a.tgPassDraft.Set("")
	a.rssURLDraft.Set("")
	a.rssTitleDraft.Set("")
	a.editing.Set(false)
	a.settingsOpen.Set(false)
}

func (a *app) setFeedback(msg string) {
	a.status.Set(msg)
	a.settingsMsg.Set(msg)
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
				a.setFeedback(msg)
				return
			}
			a.closeSettings()
			a.setFeedback("Raindrop token 已存入系统钥匙串，之后点「同步 Raindrop」即可使用。")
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
				a.setFeedback("清除 Raindrop token 失败：" + err.Error())
				return
			}
			a.setFeedback("已清除保存的 Raindrop token。")
		})
	}()
}

func validFeedURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *app) addFeed() {
	urlStr := strings.TrimSpace(a.rssURLDraft.Get())
	title := strings.TrimSpace(a.rssTitleDraft.Get())
	if urlStr == "" {
		return
	}
	if !validFeedURL(urlStr) {
		a.setFeedback("RSS 订阅无效：请输入 http/https 订阅地址。")
		return
	}
	for _, f := range a.feedsSig.Get() {
		if f.URL == urlStr {
			a.setFeedback("已订阅过：" + urlStr)
			return
		}
	}
	newFeed := feedSettings{URL: urlStr, Title: title}
	cx := a.cx
	go func() {
		added := false
		err := a.updateSettings(func(s *settings) {
			for _, f := range s.Feeds {
				if f.URL == urlStr {
					return
				}
			}
			s.Feeds = append(s.Feeds, newFeed)
			added = true
		})
		cx.Post(func() {
			if err != nil {
				a.setFeedback("添加订阅失败：" + err.Error())
				return
			}
			if rerr := a.reloadFeedsFromDisk(); rerr != nil {
				a.setFeedback("添加订阅失败：" + rerr.Error())
				return
			}
			if !added {
				a.setFeedback("已订阅过：" + urlStr)
				return
			}
			a.rssURLDraft.Set("")
			a.rssTitleDraft.Set("")
			a.setFeedback("已添加订阅：" + urlStr)
		})
	}()
}

func (a *app) deleteFeed(feedURL string) {
	cx := a.cx
	go func() {
		err := a.updateSettings(func(s *settings) {
			kept := s.Feeds[:0]
			for _, f := range s.Feeds {
				if f.URL != feedURL {
					kept = append(kept, f)
				}
			}
			s.Feeds = kept
		})
		cx.Post(func() {
			if err != nil {
				a.setFeedback("删除订阅失败：" + err.Error())
				return
			}
			if rerr := a.reloadFeedsFromDisk(); rerr != nil {
				a.setFeedback("删除订阅失败：" + rerr.Error())
				return
			}
			a.setFeedback("已删除订阅：" + feedURL)
		})
	}()
}

func (a *app) importFeeds(feeds []sources.Feed) {
	cx := a.cx
	go func() {
		added := 0
		duplicate := 0
		invalid := 0
		err := a.updateSettings(func(s *settings) {
			seen := make(map[string]bool, len(s.Feeds))
			for _, f := range s.Feeds {
				seen[f.URL] = true
			}
			for _, f := range feeds {
				trimmed := strings.TrimSpace(f.URL)
				if !validFeedURL(trimmed) {
					invalid++
					continue
				}
				if seen[trimmed] {
					duplicate++
					continue
				}
				seen[trimmed] = true
				f.URL = trimmed
				f.Title = strings.TrimSpace(f.Title)
				s.Feeds = append(s.Feeds, feedSettingsFromSource(f))
				added++
			}
		})
		cx.Post(func() {
			if err != nil {
				a.setFeedback("OPML 导入失败：" + err.Error())
				return
			}
			if rerr := a.reloadFeedsFromDisk(); rerr != nil {
				a.setFeedback("OPML 导入失败：" + rerr.Error())
				return
			}
			a.setFeedback(fmt.Sprintf("OPML 导入完成：新增 %d 条，重复跳过 %d 条，无效 %d 条。", added, duplicate, invalid))
		})
	}()
}

func (a *app) importOPMLBytes(data []byte) {
	cx := a.cx
	go func() {
		feeds, err := sources.ParseOPML(data)
		cx.Post(func() {
			if err != nil {
				a.setFeedback("OPML 导入失败：" + err.Error())
				return
			}
			a.importFeeds(feeds)
		})
	}()
}

func (a *app) importOPMLFile(path string) {
	cx := a.cx
	go func() {
		data, err := os.ReadFile(path)
		if err != nil {
			cx.Post(func() { a.setFeedback("OPML 导入失败：读取所选文件失败：" + err.Error()) })
			return
		}
		feeds, err := sources.ParseOPML(data)
		cx.Post(func() {
			if err != nil {
				a.setFeedback("OPML 导入失败：" + err.Error())
				return
			}
			a.importFeeds(feeds)
		})
	}()
}

func (a *app) pickOPML() {
	cx := a.cx
	cx.PickFiles(core.PickFilesOptions{
		Title:  "选择 OPML 文件",
		Button: "选择",
		Types:  []string{".opml", ".xml"},
	}, func(files []core.File, err error) {
		if err != nil {
			msg := "选择文件失败：" + err.Error()
			cx.Post(func() { a.setFeedback(msg) })
			return
		}
		if len(files) == 0 {
			return
		}
		f := files[0]
		if f.Temporary {
			rc, err := f.Open()
			if err != nil {
				msg := "OPML 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setFeedback(msg) })
				return
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				msg := "OPML 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setFeedback(msg) })
				return
			}
			cx.Post(func() { a.importOPMLBytes(data) })
			return
		}
		if f.Path == "" {
			msg := "OPML 导入失败：所选文件没有可读路径。"
			cx.Post(func() { a.setFeedback(msg) })
			return
		}
		path := f.Path
		cx.Post(func() { a.importOPMLFile(path) })
	})
}

func (a *app) saveRSSInterval() {
	text := strings.TrimSpace(a.rssIntervalDraft.Get())
	minutes, err := parsePollInterval(text)
	if err != nil {
		a.setFeedback("RSS 定时轮询保存失败：间隔必须是 0 或正整数分钟。")
		return
	}
	cx := a.cx
	go func() {
		err := a.updateSettings(func(s *settings) {
			s.RSSPollIntervalMinutes = minutes
		})
		cx.Post(func() {
			if err != nil {
				a.setFeedback("RSS 定时轮询保存失败：" + err.Error())
				return
			}
			a.cfg.RSSPollIntervalMinutes = minutes
			a.rssIntervalDraft.Set(strconv.Itoa(minutes))
			if minutes == 0 {
				a.setFeedback("RSS 定时轮询已关闭。")
				return
			}
			a.setFeedback("RSS 定时轮询已设为每 " + strconv.Itoa(minutes) + " 分钟。")
		})
	}()
}

func parsePollInterval(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > 10080 {
		return 0, fmt.Errorf("invalid interval %q", text)
	}
	return n, nil
}

func (a *app) exportOPML() {
	snapshot := append([]feedSettings(nil), a.feedsSig.Get()...)
	feeds := make([]sources.Feed, 0, len(snapshot))
	for _, f := range snapshot {
		feeds = append(feeds, sourceFeedFromSettings(f))
	}
	cx := a.cx
	cx.SaveFile(core.SaveOptions{Name: "collect-subscriptions.opml", MIME: "text/x-opml", Data: sources.BuildOPML(feeds)}, func(saved bool, path string, err error) {
		cx.Post(func() {
			switch {
			case err != nil:
				a.setFeedback("导出 OPML 失败：" + err.Error())
			case !saved:
				a.setFeedback("已取消导出 OPML。")
			case path != "":
				a.setFeedback("OPML 已导出：" + path)
			default:
				a.setFeedback("OPML 导出完成。")
			}
		})
	})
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
			cx.Post(func() { a.setFeedback(msg) })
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
				cx.Post(func() { a.setFeedback(msg) })
				return
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				msg := "Telegram 导入失败：读取所选文件失败：" + err.Error()
				cx.Post(func() { a.setFeedback(msg) })
				return
			}
			cx.Post(func() { a.importTelegramBytes(data, nil) })
			return
		}
		if f.Path == "" {
			msg := "Telegram 导入失败：所选文件没有可读路径。"
			cx.Post(func() { a.setFeedback(msg) })
			return
		}
		path := f.Path
		onSuccess := func(importMsg string) {
			a.cfg.TelegramExportPath = path
			a.telegramPath.Set(pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), path))
			go func() {
				if err := a.updateSettings(func(s *settings) { s.TelegramExportPath = path }); err != nil {
					cx.Post(func() {
						a.setFeedback(importMsg + "但记住导出路径失败：" + err.Error())
					})
				}
			}()
		}
		cx.Post(func() { a.importTelegramFile(path, onSuccess) })
	})
}

func (a *app) telegramLoginStateText() string {
	if a.telegramLoggedIn() && a.tgCredsSaved.Get() {
		return "已登录：同步时增量补齐 Saved Messages（打开 App 也会自动补齐一次）。"
	}
	switch a.tgStep.Get() {
	case tgStepCode:
		return "登录进行中：等待输入 Telegram 验证码。"
	case tgStepPassword:
		return "登录进行中：等待输入两步验证密码。"
	}
	if a.tgCredsSaved.Get() {
		return "api 凭据已保存。填手机号开始登录，验证码会发到你的 Telegram。"
	}
	if a.cfg.TelegramAPIID > 0 {
		return "api_id 已保存，但读不到 api_hash（系统钥匙串中未找到或无法访问）；请重新填写 api_hash 并保存。"
	}
	if a.telegramLoggedIn() {
		return "已登录会话存在，但 api_id/api_hash 不完整；请在下方补全并保存。"
	}
	return "先保存 api_id/api_hash，再用手机号登录。"
}

func (a *app) tokenStateText() string {
	switch a.tokenState.Get() {
	case tokenStateSaved:
		return "已存入系统钥匙串（不回显内容）。输入新 token 保存可替换。"
	case tokenStateEnv:
		if a.secretSaved.Get() {
			return "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串；钥匙串中也有一枚已保存的 token（清除它不影响环境变量）。"
		}
		return "启动环境变量 RAINDROP_TOKEN 生效中，优先于钥匙串。"
	case tokenStateUnavailable:
		return "当前平台没有可用的安全存储，token 只能走环境变量 RAINDROP_TOKEN。"
	case tokenStateError:
		return "读取系统钥匙串失败，请重试，或改用环境变量 RAINDROP_TOKEN。"
	default:
		return "尚未保存 token。填写后点「保存 token」存入系统钥匙串。"
	}
}

func (a *app) settingsDialog(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.Dialog{
		TestID:      "settingsDialog",
		Title:       "设置",
		Description: "凭据只存系统钥匙串，不写入普通存储；环境变量仅作开发覆盖，优先于钥匙串。",
		Open:        func() bool { return a.settingsOpen.Get() },
		OnOpenChange: func(open bool, _ base.Reason) {
			if open {
				a.tokenDraft.Set("")
				a.refreshTokenState()
				return
			}
			a.closeSettings()
		},
		Children: []core.Node{
			ui.ScrollView{
				TestID:       "settingsScroll",
				ContentStyle: core.Style{Gap: 12},
				Children: []core.Node{
					core.Show{
						When: func() bool { return a.settingsMsg.Get() != "" },
						Then: func(*core.Scope) core.Node {
							return txtf(cx, func() string { return a.settingsMsg.Get() }, 12, core.FontWeightNormal, colors.Muted)
						},
					},
					txt(cx, "Raindrop Test token", 13, core.FontWeightSemibold, colors.Text),
					ui.Input{
						TestID:      "raindropToken",
						Masked:      true,
						Placeholder: "粘贴 app.raindrop.io → Settings → Integrations 的 Test token",
						Value:       func() string { return a.tokenDraft.Get() },
						OnChange:    func(s string) { a.tokenDraft.Set(s) },
						OnFocus:     func() { a.editing.Set(true) },
						OnBlur:      func() { a.editing.Set(false) },
					},
					txtf(cx, func() string { return a.tokenStateText() }, 12, core.FontWeightNormal, colors.Muted),
					core.Show{
						When: func() bool { return a.secretSaved.Get() },
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								Text: "清除已保存的 token", Variant: ui.ButtonGhost, TestID: "clearToken",
								OnPress: a.clearRaindropToken,
							}
						},
					},
					core.View{Style: core.Style{Height: core.Pt(10)}},
					txt(cx, "Telegram 账号", 13, core.FontWeightSemibold, colors.Text),
					txtf(cx, func() string { return a.telegramLoginStateText() }, 12, core.FontWeightNormal, colors.Muted),
					core.Show{
						When: func() bool { return !a.telegramLoggedIn() || !a.tgCredsSaved.Get() },
						Then: func(*core.Scope) core.Node {
							return col(core.Style{Gap: 6},
								ui.Input{
									TestID:      "telegramApiID",
									Placeholder: "api_id（my.telegram.org → API development tools 申请）",
									Value:       func() string { return a.tgAPIIDDraft.Get() },
									OnChange:    func(s string) { a.tgAPIIDDraft.Set(s) },
									OnFocus:     func() { a.editing.Set(true) },
									OnBlur:      func() { a.editing.Set(false) },
								},
								ui.Input{
									TestID:      "telegramApiHash",
									Masked:      true,
									Placeholder: "api_hash",
									Value:       func() string { return a.tgAPIHashDraft.Get() },
									OnChange:    func(s string) { a.tgAPIHashDraft.Set(s) },
									OnFocus:     func() { a.editing.Set(true) },
									OnBlur:      func() { a.editing.Set(false) },
								},
								ui.Button{
									Text: "保存 api 凭据", Variant: ui.ButtonSecondary, TestID: "saveTelegramCreds",
									Disabled: func() bool { return strings.TrimSpace(a.tgAPIIDDraft.Get()) == "" },
									OnPress:  a.saveTelegramCreds,
								},
								ui.Input{
									TestID:      "telegramPhone",
									Placeholder: "手机号（含国家区号，如 +8613800000000）",
									Value:       func() string { return a.tgPhoneDraft.Get() },
									OnChange:    func(s string) { a.tgPhoneDraft.Set(s) },
									OnFocus:     func() { a.editing.Set(true) },
									OnBlur:      func() { a.editing.Set(false) },
								},
								core.Show{
									When: func() bool { return a.tgStep.Get() == tgStepIdle },
									Then: func(*core.Scope) core.Node {
										return ui.Button{
											Text: "开始登录（发送验证码）", Variant: ui.ButtonSecondary, Icon: lucide.Send,
											TestID:   "telegramLoginBtn",
											Disabled: func() bool { return strings.TrimSpace(a.tgPhoneDraft.Get()) == "" },
											OnPress:  a.startTelegramLogin,
										}
									},
								},
								core.Show{
									When: func() bool { return a.tgStep.Get() == tgStepCode },
									Then: func(*core.Scope) core.Node {
										return col(core.Style{Gap: 6},
											ui.Input{
												TestID:      "telegramCode",
												Placeholder: "Telegram 验证码",
												Value:       func() string { return a.tgCodeDraft.Get() },
												OnChange:    func(s string) { a.tgCodeDraft.Set(s) },
												OnFocus:     func() { a.editing.Set(true) },
												OnBlur:      func() { a.editing.Set(false) },
											},
											ui.Button{
												Text: "提交验证码", Variant: ui.ButtonPrimary, TestID: "submitTelegramCode",
												Disabled: func() bool { return strings.TrimSpace(a.tgCodeDraft.Get()) == "" },
												OnPress:  a.submitTelegramCode,
											},
										)
									},
								},
								core.Show{
									When: func() bool { return a.tgStep.Get() == tgStepPassword },
									Then: func(*core.Scope) core.Node {
										return col(core.Style{Gap: 6},
											ui.Input{
												TestID:      "telegramPassword",
												Masked:      true,
												Placeholder: "两步验证密码",
												Value:       func() string { return a.tgPassDraft.Get() },
												OnChange:    func(s string) { a.tgPassDraft.Set(s) },
												OnFocus:     func() { a.editing.Set(true) },
												OnBlur:      func() { a.editing.Set(false) },
											},
											ui.Button{
												Text: "提交密码", Variant: ui.ButtonPrimary, TestID: "submitTelegramPassword",
												Disabled: func() bool { return strings.TrimSpace(a.tgPassDraft.Get()) == "" },
												OnPress:  a.submitTelegramPassword,
											},
										)
									},
								},
								core.Show{
									When: func() bool { return a.tgStep.Get() != tgStepIdle },
									Then: func(*core.Scope) core.Node {
										return ui.Button{
											Text: "取消登录", Variant: ui.ButtonGhost, TestID: "cancelTelegramLogin",
											OnPress: a.cancelTelegramLogin,
										}
									},
								},
							)
						},
					},
					core.Show{
						When: func() bool { return a.tgSessionSaved.Get() },
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								Text: "退出 Telegram 登录", Variant: ui.ButtonGhost, TestID: "telegramLogout",
								OnPress: a.logoutTelegram,
							}
						},
					},
					core.View{Style: core.Style{Height: core.Pt(8)}},
					txt(cx, "或用导出文件导入（兜底）", 13, core.FontWeightSemibold, colors.Text),
					txtf(cx, func() string {
						if env := strings.TrimSpace(os.Getenv("COLLECT_TELEGRAM_EXPORT")); env != "" {
							return env + "（环境变量生效中）"
						}
						if p := a.telegramPath.Get(); p != "" {
							return p
						}
						return "未选择。用 tdl 从 Telegram 导出 Saved Messages 的 JSON 后在这里选择。"
					}, 12, core.FontWeightNormal, colors.Muted),
					ui.Button{
						Text: "选择导出文件…", Variant: ui.ButtonSecondary, Icon: lucide.FolderOpen,
						TestID:  "pickTelegram",
						OnPress: a.pickTelegramExport,
					},
					core.View{Style: core.Style{Height: core.Pt(10)}},
					txt(cx, "RSS 订阅", 13, core.FontWeightSemibold, colors.Text),
					txtf(cx, func() string {
						if n := len(a.feedsSig.Get()); n > 0 {
							return fmt.Sprintf("%d 个订阅", n)
						}
						return "还没有订阅"
					}, 12, core.FontWeightNormal, colors.Muted),
					core.Each(
						func() []feedSettings { return a.feedsSig.Get() },
						func(f feedSettings) string { return f.URL },
						func(cx2 *core.Scope, item func() feedSettings, index func() int) core.Node {
							idx := core.Untracked(cx2, index)
							return rowView(core.Style{Gap: 8, AlignItems: core.AlignCenter},
								col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
									txtf(cx2, func() string {
										f := item()
										if f.Title != "" {
											return f.Title
										}
										return f.URL
									}, 12.5, core.FontWeightSemibold, colors.Text),
									core.Show{
										When: func() bool {
											f := item()
											return f.Title != "" && f.Title != f.URL
										},
										Then: func(*core.Scope) core.Node {
											return txtf(cx2, func() string { return item().URL }, 11, core.FontWeightNormal, colors.Muted)
										},
									},
								),
								core.View{Style: core.Style{FlexGrow: 1}},
								ui.Button{
									Text: "删除", Variant: ui.ButtonGhost, TestID: fmt.Sprintf("deleteFeed-%d", idx),
									OnPress: func() { a.deleteFeed(item().URL) },
								},
							)
						}),
					ui.Input{
						TestID:      "newFeedURL",
						Placeholder: "feed URL，如 https://example.com/feed.xml",
						Value:       func() string { return a.rssURLDraft.Get() },
						OnChange:    func(s string) { a.rssURLDraft.Set(s) },
						OnFocus:     func() { a.editing.Set(true) },
						OnBlur:      func() { a.editing.Set(false) },
					},
					ui.Input{
						TestID:      "newFeedTitle",
						Placeholder: "标题（可选，留空用源自身标题）",
						Value:       func() string { return a.rssTitleDraft.Get() },
						OnChange:    func(s string) { a.rssTitleDraft.Set(s) },
						OnFocus:     func() { a.editing.Set(true) },
						OnBlur:      func() { a.editing.Set(false) },
					},
					ui.Button{
						Text: "添加订阅", Variant: ui.ButtonSecondary, TestID: "addFeedBtn",
						Disabled: func() bool { return strings.TrimSpace(a.rssURLDraft.Get()) == "" },
						OnPress:  a.addFeed,
					},
					ui.Button{
						Text: "导入 OPML…", Variant: ui.ButtonSecondary, TestID: "importOPML",
						OnPress: a.pickOPML,
					},
					ui.Button{
						Text: "导出 OPML", Variant: ui.ButtonSecondary, TestID: "exportOPML",
						OnPress: a.exportOPML,
					},
					ui.Input{
						TestID:      "rssInterval",
						Placeholder: "定时轮询间隔（分钟，0=关闭）",
						Value:       func() string { return a.rssIntervalDraft.Get() },
						OnChange:    func(s string) { a.rssIntervalDraft.Set(s) },
						OnFocus:     func() { a.editing.Set(true) },
						OnBlur:      func() { a.editing.Set(false) },
					},
					ui.Button{
						Text: "保存轮询间隔", Variant: ui.ButtonSecondary, TestID: "saveRSSInterval",
						OnPress: a.saveRSSInterval,
					},
				},
			},
		},
		Footer: []core.Node{
			ui.Button{
				Text: "关闭", Variant: ui.ButtonSecondary, TestID: "closeSettings",
				OnPress: a.closeSettings,
			},
			ui.Button{
				Text: "保存 token", Variant: ui.ButtonPrimary, TestID: "saveToken",
				Disabled: func() bool { return strings.TrimSpace(a.tokenDraft.Get()) == "" },
				OnPress:  func() { a.saveRaindropToken(a.tokenDraft.Get()) },
			},
		},
	}
}
