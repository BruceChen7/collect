// Command collect is a local-first unified collector for Telegram Saved
// Messages, Raindrop bookmarks and RSS subscriptions. One Go codebase,
// native views on macOS and Android via NSGo.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	"collect/internal/sources"
	"collect/internal/store"
)

func main() {
	nsgo.Run(Root, nsgo.WindowSize(1240, 800))
}

// app holds all UI state. Signals are the source of truth for the view;
// the store file is the source of truth across launches. Workers never
// touch signals directly: they finish with cx.Post.
type app struct {
	cx *core.Scope
	st *store.Store

	cfg settings

	items        *core.Signal[[]model.Item]
	filter       *core.Signal[string] // "" = all sources
	chip         *core.Signal[string] // unread | star | all | archived
	query        *core.Signal[string]
	sel          *core.Signal[string] // selected item Key
	detailOpen   *core.Signal[bool]   // compact layout: showing detail page
	editing      *core.Signal[bool]   // search field focused (guards j/k/s)
	status       *core.Signal[string]
	settingsOpen *core.Signal[bool]
	settingsMsg  *core.Signal[string]
	tokenDraft   *core.Signal[string]
	tokenState   *core.Signal[string]
	secretSaved  *core.Signal[bool]
	telegramPath *core.Signal[string]
	tokenSeq     int

	tgSessionSaved   *core.Signal[bool]
	tgAuthorized     *core.Signal[bool]
	tgCredsSaved     *core.Signal[bool]
	tgStateSeq       int
	tgOpCancel       context.CancelFunc
	tgOpKind         string
	tgPendingLogout  bool
	tgStep           *core.Signal[string]
	tgPhoneDraft     *core.Signal[string]
	tgCodeDraft      *core.Signal[string]
	tgPassDraft      *core.Signal[string]
	tgAPIIDDraft     *core.Signal[string]
	tgAPIHashDraft   *core.Signal[string]
	tgLogin          *telegramLogin
	tgAutoSynced     bool
	tgThumbBusy      bool
	tgThumbKey       string
	tgThumbCancel    context.CancelFunc
	tgThumbSeq       int
	tgPrefetchCancel context.CancelFunc
	tgPrefetchSeq    int
	tgPrefetchBusy   bool
	xPreviewBusy     bool
	xPreviewTried    map[string]bool
	rssLastSync      time.Time
	rssIntervalDraft *core.Signal[string]
	busyRaindrop     *core.Signal[bool]
	busyRSS          *core.Signal[bool]
	busyTelegram     *core.Signal[bool]
	searchRef        *core.Ref
	compact          *core.Memo[bool]
	filtered         *core.Memo[[]model.Item]
	selected         *core.Memo[*model.Item]

	feedsSig      *core.Signal[[]feedSettings]
	rssURLDraft   *core.Signal[string]
	rssTitleDraft *core.Signal[string]
	rssBusy       bool
}

var autoRSSOnLaunch = true

func Root(cx *core.Scope) core.Node {
	cx.SetTheme(newTheme())

	st, err := store.Open(filepath.Join(cx.DataDir(), "items.json"))
	if err != nil {
		st, _ = store.Open("")
	}
	if len(st.Items()) == 0 {
		st.Upsert(demoItems())
	}
	reconcileCachedTelegramThumbs(st, filepath.Join(cx.DataDir(), "media"))

	cfg, loadErr := loadSettings(filepath.Join(cx.DataDir(), "settings.json"))
	needsFeedSeed := !cfg.FeedsSeeded
	if needsFeedSeed {
		cfg.Feeds = make([]feedSettings, 0, len(defaultFeeds))
		for _, f := range defaultFeeds {
			cfg.Feeds = append(cfg.Feeds, feedSettingsFromSource(f))
		}
		cfg.FeedsSeeded = true
	}

	a := &app{
		cx:         cx,
		st:         st,
		cfg:        cfg,
		items:      core.NewSignalFunc(cx, st.Items(), func(_, _ []model.Item) bool { return false }),
		filter:     core.NewSignal(cx, ""),
		chip:       core.NewSignal(cx, "unread"),
		query:      core.NewSignal(cx, ""),
		sel:        core.NewSignal(cx, ""),
		detailOpen: core.NewSignal(cx, false),
		editing:    core.NewSignal(cx, false),
		status:     core.NewSignal(cx, "就绪：本机数据，未连接任何来源时显示演示条目。"),
	}
	a.feedsSig = core.NewSignalFunc(cx, append([]feedSettings(nil), a.cfg.Feeds...), func(_, _ []feedSettings) bool { return false })
	var feedSeedErr error
	if needsFeedSeed {
		feedSeedErr = a.updateSettings(func(s *settings) {
			seen := make(map[string]bool, len(s.Feeds))
			for _, f := range s.Feeds {
				seen[f.URL] = true
			}
			for _, f := range defaultFeeds {
				fs := feedSettingsFromSource(f)
				if !seen[fs.URL] {
					s.Feeds = append(s.Feeds, fs)
					seen[fs.URL] = true
				}
			}
			s.FeedsSeeded = true
		})
		if feedSeedErr == nil {
			if err := a.reloadFeedsFromDisk(); err != nil {
				feedSeedErr = err
			}
		}
	}
	a.rssURLDraft = core.NewSignal(cx, "")
	a.rssTitleDraft = core.NewSignal(cx, "")
	a.settingsOpen = core.NewSignal(cx, false)
	a.settingsMsg = core.NewSignal(cx, "")
	a.tokenDraft = core.NewSignal(cx, "")
	a.tokenState = core.NewSignal(cx, tokenStateNone)
	a.secretSaved = core.NewSignal(cx, false)
	a.telegramPath = core.NewSignal(cx, pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), a.cfg.TelegramExportPath))
	a.tgSessionSaved = core.NewSignal(cx, false)
	a.rssIntervalDraft = core.NewSignal(cx, "0")
	a.busyRaindrop = core.NewSignal(cx, false)
	a.busyRSS = core.NewSignal(cx, false)
	a.busyTelegram = core.NewSignal(cx, false)
	a.searchRef = &core.Ref{}
	if a.cfg.RSSPollIntervalMinutes > 0 {
		a.rssIntervalDraft.Set(fmt.Sprint(a.cfg.RSSPollIntervalMinutes))
	}
	a.tgAuthorized = core.NewSignal(cx, false)
	a.tgCredsSaved = core.NewSignal(cx, false)
	a.tgStep = core.NewSignal(cx, tgStepIdle)
	a.tgPhoneDraft = core.NewSignal(cx, "")
	a.tgCodeDraft = core.NewSignal(cx, "")
	a.tgPassDraft = core.NewSignal(cx, "")
	a.tgAPIIDDraft = core.NewSignal(cx, "")
	a.tgAPIHashDraft = core.NewSignal(cx, "")
	if a.cfg.TelegramAPIID > 0 {
		a.tgAPIIDDraft.Set(fmt.Sprint(a.cfg.TelegramAPIID))
	}
	feedbackMsg := ""
	if loadErr != nil {
		feedbackMsg = "设置文件加载失败：" + loadErr.Error() + "，已按默认设置继续。"
	}
	if feedSeedErr != nil {
		if feedbackMsg != "" {
			feedbackMsg += " "
		}
		feedbackMsg += "订阅列表初始化失败：" + feedSeedErr.Error() + "，已按默认订阅继续。"
	}
	if feedbackMsg != "" {
		a.status.Set(feedbackMsg)
		a.settingsMsg.Set(feedbackMsg)
	}
	if items := st.Items(); len(items) > 0 {
		a.sel.Set(items[0].Key())
	}

	a.compact = core.NewMemo(cx, func() bool {
		w := cx.Env().Window().Width
		return w > 0 && w < 760
	})
	a.filtered = core.NewMemoFunc(cx, func() []model.Item {
		return filterItems(a.items.Get(), a.filter.Get(), a.chip.Get(), a.query.Get())
	}, func(_, _ []model.Item) bool { return false })
	a.selected = core.NewMemo(cx, func() *model.Item {
		key := a.sel.Get()
		for _, it := range a.items.Get() {
			if it.Key() == key {
				cp := it
				return &cp
			}
		}
		if vis := a.filtered.Get(); len(vis) > 0 {
			cp := vis[0]
			return &cp
		}
		return nil
	})

	cx.OnKey("j", func() {
		if !a.editing.Get() {
			a.moveSelection(1)
		}
	})
	cx.OnKey("k", func() {
		if !a.editing.Get() {
			a.moveSelection(-1)
		}
	})
	cx.OnKey("s", func() {
		if !a.editing.Get() {
			a.toggleStar()
		}
	})
	cx.OnKey("mod+k", func() {
		a.searchRef.Focus()
	})

	a.refreshTokenState()
	a.refreshTelegramState()
	a.startXPreviewEnrichment()
	if it := a.selected.Get(); it != nil {
		a.maybeDownloadTelegramThumb(*it)
	}
	if autoRSSOnLaunch {
		a.syncRSS(true)
	}
	if autoRSSOnLaunch {
		done := cx.Context().Done()
		go a.rssPollLoop(done)
	}

	return core.View{
		Style: fillStyle,
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.compact.Get() },
				Then: func(cx *core.Scope) core.Node { return a.mobileRoot(cx) },
				Else: func(cx *core.Scope) core.Node { return a.desktopRoot(cx) },
			},
			a.settingsDialog(cx),
		},
	}
}

func filterItems(items []model.Item, source, chip, query string) []model.Item {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []model.Item
	for _, it := range items {
		if source != "" && string(it.Source) != source {
			continue
		}
		if chip == "archived" {
			if !it.Archived() {
				continue
			}
		} else {
			if it.Archived() {
				continue
			}
			switch chip {
			case "unread":
				if !it.Unread {
					continue
				}
			case "star":
				if !it.Starred {
					continue
				}
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(it.Title+" "+it.Body+" "+it.URL+" "+strings.Join(it.Tags, " ")), q) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func (a *app) desktopRoot(cx *core.Scope) core.Node {
	return rowView(fillStyle,
		a.sidebarView(cx),
		divider(cx),
		a.listPaneView(cx),
		divider(cx),
		a.detailView(cx, false),
	)
}

func (a *app) mobileRoot(cx *core.Scope) core.Node {
	return core.Show{
		When: func() bool { return a.detailOpen.Get() && a.selected.Get() != nil },
		Then: func(cx *core.Scope) core.Node { return a.detailView(cx, true) },
		Else: func(cx *core.Scope) core.Node { return a.mobileListView(cx) },
	}
}

func (a *app) refresh() {
	a.items.Set(a.st.Items())
	a.maybeDownloadSelectedThumb()
}

func (a *app) selectKey(key string) {
	if key == "" {
		return
	}
	a.sel.Set(key)
	a.detailOpen.Set(true)
	a.st.MarkRead(key)
	a.refresh()
}

func (a *app) moveSelection(delta int) {
	vis := a.filtered.Get()
	if len(vis) == 0 {
		return
	}
	cur := -1
	for i, it := range vis {
		if it.Key() == a.sel.Get() {
			cur = i
			break
		}
	}
	nxt := cur + delta
	if cur < 0 {
		nxt = 0
	}
	if nxt < 0 {
		nxt = 0
	}
	if nxt >= len(vis) {
		nxt = len(vis) - 1
	}
	a.selectKey(vis[nxt].Key())
}

func (a *app) toggleStar() {
	key := a.sel.Get()
	if key == "" {
		return
	}
	a.st.ToggleStar(key)
	a.refresh()
}

func (a *app) toggleArchive() {
	it := a.selected.Get()
	if it == nil {
		return
	}
	a.st.SetArchived(it.Key(), !it.Archived())
	a.refresh()
}

func (a *app) openOriginal() {
	it := a.selected.Get()
	if it == nil || it.URL == "" {
		a.status.Set("这条没有原文链接（消息 / 本地文件类条目请回来源查看）。")
		return
	}
	a.cx.OpenURL(it.URL, func(opened bool) {
		if !opened {
			a.status.Set("没有能打开该链接的应用。")
		}
	})
}

func copyLinkFeedback(url string, err error) string {
	if err != nil {
		return "复制链接失败：" + err.Error()
	}
	return "已复制链接：" + url
}

func (a *app) copySelectedLink() {
	it := a.selected.Get()
	if it == nil || it.URL == "" {
		a.setFeedback("这条没有可复制的链接（消息/本地类条目请回来源查看）。")
		return
	}
	url := it.URL
	a.cx.WriteClipboardItems([]core.ClipboardItem{{
		Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte(url)}},
	}}, func(err error) {
		a.setFeedback(copyLinkFeedback(url, err))
	})
}

func (a *app) setStatus(s string) { a.status.Set(s) }

func (a *app) syncAll() {
	a.syncRaindrop()
	a.syncRSS(false)
	a.syncTelegram()
}

func (a *app) syncRaindrop() {
	if a.busyRaindrop.Get() {
		return
	}
	a.busyRaindrop.Set(true)
	a.setStatus("正在同步 Raindrop…")
	cx := a.cx
	go func() {
		token, tokenErr := a.resolveRaindropToken()
		if token == "" {
			cx.Post(func() {
				a.busyRaindrop.Set(false)
				if errors.Is(tokenErr, core.ErrSecretsUnavailable) {
					a.setStatus("Raindrop 未同步：当前平台没有安全存储，请用环境变量 RAINDROP_TOKEN 启动后点同步。")
					return
				}
				a.setStatus("Raindrop 未同步：在「设置」里填 Test token 存入钥匙串，或在启动环境设置 RAINDROP_TOKEN 后点同步。")
			})
			return
		}
		items, err := (&sources.Raindrop{Token: token}).Sync(context.Background())
		cx.Post(func() {
			a.busyRaindrop.Set(false)
			if err != nil {
				a.setStatus("Raindrop 同步失败：" + err.Error())
				return
			}
			added := a.st.Upsert(items)
			a.refresh()
			a.setStatus(fmt.Sprintf("Raindrop 同步完成：共 %d 条，新增 %d 条。", len(items), added))
		})
	}()
}

var defaultFeeds = []sources.Feed{
	{URL: "https://hnrss.org/frontpage", Title: "Hacker News"},
	{URL: "https://github.com/nsgo-dev/nsgo/releases.atom", Title: "NSGo Releases"},
}

type feedValidators struct {
	etag         string
	lastModified string
}

func rssPollDue(last time.Time, intervalMinutes int, now time.Time) bool {
	if intervalMinutes <= 0 {
		return false
	}
	if last.IsZero() {
		return true
	}
	return now.Sub(last) >= time.Duration(intervalMinutes)*time.Minute
}

func (a *app) rssPollLoop(done <-chan struct{}) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			a.cx.Post(func() {
				if rssPollDue(a.rssLastSync, a.cfg.RSSPollIntervalMinutes, time.Now()) {
					a.syncRSS(true)
				}
			})
		}
	}
}

func (a *app) syncRSS(auto bool) {
	snapshot := append([]feedSettings(nil), a.feedsSig.Get()...)
	if len(snapshot) == 0 {
		if !auto {
			a.setFeedback("RSS 未同步：还没有订阅，在「设置」里添加或导入 OPML。")
		}
		return
	}
	if a.rssBusy {
		if !auto {
			a.setFeedback("RSS 同步已在进行中。")
		}
		return
	}
	a.rssBusy = true
	a.busyRSS.Set(true)
	a.rssLastSync = time.Now()
	if !auto {
		a.setStatus("正在轮询 RSS…")
	}
	cx := a.cx
	go func() {
		adapter := &sources.RSS{HTTP: &http.Client{Timeout: 30 * time.Second}, ExtractFullText: true}
		var all []model.Item
		var firstErr error
		failures := 0
		validators := map[string]feedValidators{}
		for _, f := range snapshot {
			state := sourceFeedFromSettings(f)
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			items, err := adapter.Fetch(ctx, &state)
			cancel()
			if err != nil {
				failures++
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			validators[f.URL] = feedValidators{etag: state.ETag, lastModified: state.LastModified}
			all = append(all, items...)
		}
		cx.Post(func() {
			if len(all) == 0 && failures == len(snapshot) && firstErr != nil {
				a.rssBusy = false
				a.busyRSS.Set(false)
				a.setFeedback("RSS 轮询失败：" + firstErr.Error())
				return
			}
			added := a.st.Upsert(all)
			a.refresh()
			msg := fmt.Sprintf("RSS 轮询完成：抓到 %d 条，新增 %d 条（无新内容时为 0）。", len(all), added)
			if failures > 0 {
				msg += fmt.Sprintf(" 其中 %d 个订阅失败。", failures)
			}
			if len(validators) == 0 {
				a.rssBusy = false
				a.busyRSS.Set(false)
				if !auto || added > 0 || failures > 0 {
					a.setFeedback(msg)
				}
				return
			}
			go func() {
				err := a.updateSettings(func(s *settings) {
					for i := range s.Feeds {
						if v, ok := validators[s.Feeds[i].URL]; ok {
							s.Feeds[i].ETag = v.etag
							s.Feeds[i].LastModified = v.lastModified
						}
					}
				})
				cx.Post(func() {
					a.rssBusy = false
					a.busyRSS.Set(false)
					persistFailed := false
					if err != nil {
						msg += "但校验器未持久化：" + err.Error()
						persistFailed = true
						_ = a.reloadFeedsFromDisk()
					} else if rerr := a.reloadFeedsFromDisk(); rerr != nil {
						msg += "但校验器未持久化：" + rerr.Error()
						persistFailed = true
					}
					if !auto || persistFailed || added > 0 || failures > 0 {
						a.setFeedback(msg)
					}
				})
			}()
		})
	}()
}

func (a *app) syncTelegram() {
	if a.telegramLoggedIn() {
		a.syncTelegramLive()
		return
	}
	path := pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), a.cfg.TelegramExportPath)
	if path == "" {
		a.setFeedback("Telegram 未同步：在「设置」里登录 Telegram 账号后点同步增量补齐 Saved Messages，或用 tdl 导出 JSON 后在设置里选择导出文件导入。")
		return
	}
	a.importTelegramFile(path, nil)
}

func (a *app) importTelegramFile(path string, onSuccess func(string)) {
	if a.busyTelegram.Get() || a.tgOpCancel != nil || a.tgLogin != nil {
		a.setFeedback("Telegram 同步/导入已在进行中。")
		return
	}
	a.setStatus("正在导入 Telegram 导出文件…")
	a.busyTelegram.Set(true)
	cx := a.cx
	go func() {
		items, err := (sources.TelegramImport{Path: path}).Import(context.Background())
		cx.Post(func() { a.finishTelegramImport(items, err, onSuccess) })
	}()
}

func (a *app) importTelegramBytes(data []byte, onSuccess func(string)) {
	if a.busyTelegram.Get() || a.tgOpCancel != nil || a.tgLogin != nil {
		a.setFeedback("Telegram 同步/导入已在进行中。")
		return
	}
	a.setStatus("正在导入 Telegram 导出文件…")
	a.busyTelegram.Set(true)
	cx := a.cx
	go func() {
		items, err := sources.ParseTelegramExport(data)
		cx.Post(func() { a.finishTelegramImport(items, err, onSuccess) })
	}()
}

func (a *app) finishTelegramImport(items []model.Item, err error, onSuccess func(string)) {
	a.busyTelegram.Set(false)
	a.refreshTelegramState()
	if err != nil {
		a.setFeedback("Telegram 导入失败：" + err.Error())
		return
	}
	added := a.st.Upsert(items)
	a.refresh()
	a.startXPreviewEnrichment()
	msg := fmt.Sprintf("Telegram 导入完成：共 %d 条，新增 %d 条。", len(items), added)
	a.setFeedback(msg)
	if onSuccess != nil {
		onSuccess(msg)
	}
}
