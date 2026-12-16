// Command collect is a local-first unified collector for Telegram Saved
// Messages, Raindrop bookmarks and RSS subscriptions. One Go codebase,
// native views on macOS and Android via NSGo.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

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

	tgSessionSaved  *core.Signal[bool]
	tgAuthorized    *core.Signal[bool]
	tgCredsSaved    *core.Signal[bool]
	tgStateSeq      int
	tgOpCancel      context.CancelFunc
	tgOpKind        string
	tgPendingLogout bool
	tgStep          *core.Signal[string]
	tgPhoneDraft    *core.Signal[string]
	tgCodeDraft     *core.Signal[string]
	tgPassDraft     *core.Signal[string]
	tgAPIIDDraft    *core.Signal[string]
	tgAPIHashDraft  *core.Signal[string]
	tgLogin         *telegramLogin
	tgAutoSynced    bool
	compact         *core.Memo[bool]
	filtered        *core.Memo[[]model.Item]
	selected        *core.Memo[*model.Item]

	feedMu    sync.Mutex
	feedState map[string]*sources.Feed
}

func Root(cx *core.Scope) core.Node {
	cx.SetTheme(newTheme())

	st, err := store.Open(filepath.Join(cx.DataDir(), "items.json"))
	if err != nil {
		st, _ = store.Open("")
	}
	if len(st.Items()) == 0 {
		st.Upsert(demoItems())
	}

	cfg, loadErr := loadSettings(filepath.Join(cx.DataDir(), "settings.json"))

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
		feedState:  map[string]*sources.Feed{},
	}
	a.settingsOpen = core.NewSignal(cx, false)
	a.settingsMsg = core.NewSignal(cx, "")
	a.tokenDraft = core.NewSignal(cx, "")
	a.tokenState = core.NewSignal(cx, tokenStateNone)
	a.secretSaved = core.NewSignal(cx, false)
	a.telegramPath = core.NewSignal(cx, pickTelegramPath(os.Getenv("COLLECT_TELEGRAM_EXPORT"), a.cfg.TelegramExportPath))
	a.tgSessionSaved = core.NewSignal(cx, false)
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
	if loadErr != nil {
		msg := "设置文件加载失败：" + loadErr.Error() + "，已按默认设置继续。"
		a.status.Set(msg)
		a.settingsMsg.Set(msg)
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

	a.refreshTokenState()
	a.refreshTelegramState()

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

func (a *app) refresh() { a.items.Set(a.st.Items()) }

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

func (a *app) setStatus(s string) { a.status.Set(s) }

func (a *app) syncAll() {
	a.syncRaindrop()
	a.syncRSS()
	a.syncTelegram()
}

func (a *app) syncRaindrop() {
	a.setStatus("正在同步 Raindrop…")
	cx := a.cx
	go func() {
		token, tokenErr := a.resolveRaindropToken()
		if token == "" {
			cx.Post(func() {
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

func (a *app) syncRSS() {
	a.setStatus("正在轮询 RSS…")
	cx := a.cx
	go func() {
		adapter := &sources.RSS{}
		var all []model.Item
		var firstErr error
		for _, f := range defaultFeeds {
			a.feedMu.Lock()
			state, ok := a.feedState[f.URL]
			if !ok {
				cp := f
				state = &cp
				a.feedState[f.URL] = state
			}
			a.feedMu.Unlock()
			items, err := adapter.Fetch(context.Background(), state)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			all = append(all, items...)
		}
		cx.Post(func() {
			if len(all) == 0 && firstErr != nil {
				a.setStatus("RSS 轮询失败：" + firstErr.Error())
				return
			}
			added := a.st.Upsert(all)
			a.refresh()
			a.setStatus(fmt.Sprintf("RSS 轮询完成：抓到 %d 条，新增 %d 条（无新内容时为 0）。", len(all), added))
		})
	}()
}

func (a *app) syncTelegram() {
	if a.tgSessionSaved.Get() {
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
	a.setStatus("正在导入 Telegram 导出文件…")
	cx := a.cx
	go func() {
		items, err := (sources.TelegramImport{Path: path}).Import(context.Background())
		cx.Post(func() { a.finishTelegramImport(items, err, onSuccess) })
	}()
}

func (a *app) importTelegramBytes(data []byte, onSuccess func(string)) {
	a.setStatus("正在导入 Telegram 导出文件…")
	cx := a.cx
	go func() {
		items, err := sources.ParseTelegramExport(data)
		cx.Post(func() { a.finishTelegramImport(items, err, onSuccess) })
	}()
}

func (a *app) finishTelegramImport(items []model.Item, err error, onSuccess func(string)) {
	if err != nil {
		a.setFeedback("Telegram 导入失败：" + err.Error())
		return
	}
	added := a.st.Upsert(items)
	a.refresh()
	msg := fmt.Sprintf("Telegram 导入完成：共 %d 条，新增 %d 条。", len(items), added)
	a.setFeedback(msg)
	if onSuccess != nil {
		onSuccess(msg)
	}
}
