// Command collect is a local-first unified collector for Telegram Saved
// Messages, Raindrop bookmarks and RSS subscriptions. One Go codebase,
// native views on macOS and Android via NSGo.
package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	"collect/internal/store"
	detailui "collect/internal/ui/detail"
	"collect/internal/ui/kit"
	listui "collect/internal/ui/list"
	settingsui "collect/internal/ui/settings"
	sidebarui "collect/internal/ui/sidebar"
	uitheme "collect/internal/ui/theme"
)

// app holds all UI state. Signals are the source of truth for the view;
// the store file is the source of truth across launches. Workers never
// touch signals directly: they finish with cx.Post.
type app struct {
	cx      *core.Scope
	secrets secretStore
	st      *store.Store

	cfg settings

	items           *core.Signal[[]model.Item]
	chip            *core.Signal[string] // unread | star | all
	query           *core.Signal[string]
	sel             *core.Signal[string] // selected item Key
	detailOpen      *core.Signal[bool]   // compact layout: showing detail page
	deleteOpen      *core.Signal[bool]
	deleteCandidate *core.Signal[*model.Item]
	editing         *core.Signal[bool] // search field focused (guards j/k/s)
	status          *core.Signal[string]
	settingsOpen    *core.Signal[bool]
	settingsPane    *core.Signal[string]
	settingsMsg     *core.Signal[string]
	settingsMsgPane *core.Signal[string]
	rssFeedMsg      *core.Signal[string]
	rssIntervalMsg  *core.Signal[string]
	updateAuto      *core.Signal[bool]
	updateAutoReady bool
	updateChecking  *core.Signal[bool]
	tokenDraft      *core.Signal[string]
	tokenState      *core.Signal[string]
	secretSaved     *core.Signal[bool]
	telegramPath    *core.Signal[string]
	tokenSeq        int

	tgSessionSaved      *core.Signal[bool]
	tgAuthorized        *core.Signal[bool]
	tgCredsSaved        *core.Signal[bool]
	tgEditingCreds      *core.Signal[bool]
	tgStateSeq          int
	tgOp                telegramOpState
	tgStep              *core.Signal[tgStep]
	tgPhoneDraft        *core.Signal[string]
	tgCodeDraft         *core.Signal[string]
	tgPassDraft         *core.Signal[string]
	tgAPIIDDraft        *core.Signal[string]
	tgAPIHashDraft      *core.Signal[string]
	tgAutoSynced        bool
	tgThumbBusy         bool
	tgThumbKey          string
	tgThumbCancel       context.CancelFunc
	tgThumbSeq          int
	tgOriginalBusy      *core.Signal[bool]
	tgOriginalKey       *core.Signal[string]
	tgOriginalErrKey    *core.Signal[string]
	tgOriginalErrMsg    *core.Signal[string]
	tgOriginalCancel    context.CancelFunc
	tgOriginalSeq       int
	tgQRImage           *core.Signal[string]
	tgPrefetchCancel    context.CancelFunc
	tgPrefetchSeq       int
	tgPrefetchBusy      bool
	tgReconcileCancel   context.CancelFunc
	tgReconcileSeq      int
	xPreviewBusy        bool
	xPreviewTried       map[string]bool
	rssEnrichBusy       bool
	rssEnrichTried      map[string]bool
	rssLastSync         time.Time
	rssIntervalDraft    *core.Signal[string]
	busyRaindrop        *core.Signal[bool]
	busyRSS             *core.Signal[bool]
	busyTelegram        *core.Signal[bool]
	ytView              *core.Signal[youtubeView]
	ytEditingCustom     *core.Signal[bool]
	ytCustomIDDraft     *core.Signal[string]
	ytCustomSecretDraft *core.Signal[string]
	ytAccessToken       string
	ytAccessExpiry      time.Time
	ytAuthCancel        context.CancelFunc
	ytAuthSeq           int
	ytStateSeq          int
	ytSyncSeq           int
	ytPrevStatus        string
	ytAutoSynced        bool
	syncView            *core.Signal[syncView]
	syncURLDraft        *core.Signal[string]
	syncKeyDraft        *core.Signal[string]
	syncSeq             int
	syncAutoTried       bool
	searchRef           *core.Ref
	compact             *core.Memo[bool]
	filtered            *core.Memo[[]model.Item]
	selected            *core.Memo[*model.Item]

	feedsSig      *core.Signal[[]feedSettings]
	rssURLDraft   *core.Signal[string]
	rssTitleDraft *core.Signal[string]
}

var autoRSSOnLaunch = true

func shouldSeedDemoItems(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func Root(cx *core.Scope) core.Node {
	cx.SetTheme(uitheme.New())

	itemsPath := filepath.Join(cx.DataDir(), "items.json")
	seedDemo := shouldSeedDemoItems(itemsPath)
	st, err := store.Open(itemsPath)
	if err != nil {
		st, _ = store.Open("")
	}
	if seedDemo && len(st.Items()) == 0 {
		st.Upsert(demoItems())
	}
	cx.OnQuit(func(context.Context) { _ = st.Flush() })
	reconcileCachedTelegramThumbs(st, filepath.Join(cx.DataDir(), "media"))

	cfg, loadErr := loadSettings(filepath.Join(cx.DataDir(), "settings.json"))
	secrets := chooseSecretStore(cx)
	needsFeedSeed := !cfg.FeedsSeeded
	if needsFeedSeed {
		cfg.Feeds = make([]feedSettings, 0, len(defaultFeeds))
		for _, f := range defaultFeeds {
			cfg.Feeds = append(cfg.Feeds, feedSettingsFromSource(f))
		}
		cfg.FeedsSeeded = true
	}
	st.ReconcileRSSFeeds(rssFeedAliases(cfg.Feeds))

	a := &app{
		cx:              cx,
		secrets:         secrets,
		st:              st,
		cfg:             cfg,
		items:           core.NewSignalFunc(cx, st.Items(), func(_, _ []model.Item) bool { return false }),
		chip:            core.NewSignal(cx, "unread"),
		query:           core.NewSignal(cx, ""),
		sel:             core.NewSignal(cx, ""),
		detailOpen:      core.NewSignal(cx, false),
		deleteOpen:      core.NewSignal(cx, false),
		deleteCandidate: core.NewSignal(cx, (*model.Item)(nil)),
		editing:         core.NewSignal(cx, false),
		status:          core.NewSignal(cx, "就绪：本机数据，未连接任何来源时显示演示条目。"),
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
	a.st.SeedSyncFeeds(feedSyncSeeds(a.cfg.Feeds))
	a.rssURLDraft = core.NewSignal(cx, "")
	a.rssTitleDraft = core.NewSignal(cx, "")
	a.settingsOpen = core.NewSignal(cx, false)
	a.settingsPane = core.NewSignal(cx, settingsui.PaneOverview)
	a.settingsMsg = core.NewSignal(cx, "")
	a.settingsMsgPane = core.NewSignal(cx, "")
	a.rssFeedMsg = core.NewSignal(cx, "")
	a.rssIntervalMsg = core.NewSignal(cx, "")
	a.updateAuto = core.NewSignal(cx, true)
	a.updateChecking = core.NewSignal(cx, false)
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
	a.tgEditingCreds = core.NewSignal(cx, false)
	a.tgStep = core.NewSignal(cx, tgStepIdle)
	a.tgPhoneDraft = core.NewSignal(cx, "")
	a.tgCodeDraft = core.NewSignal(cx, "")
	a.tgPassDraft = core.NewSignal(cx, "")
	a.tgAPIIDDraft = core.NewSignal(cx, "")
	a.tgAPIHashDraft = core.NewSignal(cx, "")
	a.tgOriginalBusy = core.NewSignal(cx, false)
	a.tgOriginalKey = core.NewSignal(cx, "")
	a.tgOriginalErrKey = core.NewSignal(cx, "")
	a.tgOriginalErrMsg = core.NewSignal(cx, "")
	a.tgQRImage = core.NewSignal(cx, "")
	if a.cfg.TelegramAPIID > 0 {
		a.tgAPIIDDraft.Set(fmt.Sprint(a.cfg.TelegramAPIID))
	}
	a.ytView = core.NewSignalFunc(cx, initialYouTubeView(a.cfg), func(_, _ youtubeView) bool { return false })
	a.ytEditingCustom = core.NewSignal(cx, false)
	a.ytCustomIDDraft = core.NewSignal(cx, "")
	a.ytCustomSecretDraft = core.NewSignal(cx, "")
	a.syncView = core.NewSignalFunc(cx, syncView{Pending: len(st.SyncPending()), LastSync: st.SyncLastSyncAt()}, func(_, _ syncView) bool { return false })
	a.syncURLDraft = core.NewSignal(cx, a.cfg.SyncWorkerURL)
	a.syncKeyDraft = core.NewSignal(cx, "")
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
		return filterItems(a.items.Get(), a.chip.Get(), a.query.Get())
	}, func(_, _ []model.Item) bool { return false })
	a.selected = core.NewMemoFunc(cx, func() *model.Item {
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
	}, sameSelectedItem)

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
	canLeaveDetail := func() bool {
		return a.compact.Get() && a.detailOpen.Get() && a.selected.Get() != nil
	}
	cx.OnBackPressWith(func() bool {
		if !canLeaveDetail() {
			return false
		}
		a.detailOpen.Set(false)
		return true
	}, core.BackOptions{Takes: canLeaveDetail})

	a.refreshTokenState()
	a.refreshTelegramState()
	a.refreshYouTubeState()
	a.refreshSyncState()
	prevLifecycle := a.cx.Env().Lifecycle()
	a.cx.Effect(func() {
		lc := a.cx.Env().Lifecycle()
		prev := prevLifecycle
		prevLifecycle = lc
		if lc == core.LifecycleActive && prev != core.LifecycleActive {
			a.onSyncForeground()
		}
	})
	a.startXPreviewEnrichment()
	a.startRSSEnrichment()
	a.maybeDownloadSelectedThumb()
	if autoRSSOnLaunch {
		a.syncRSS(true)
	}
	if autoRSSOnLaunch {
		done := cx.Context().Done()
		go a.rssPollLoop(done)
	}

	children := []core.Node{
		core.Show{
			When: func() bool { return a.compact.Get() },
			Then: func(cx *core.Scope) core.Node { return a.mobileRoot(cx) },
			Else: func(cx *core.Scope) core.Node { return a.desktopRoot(cx) },
		},
		settingsui.Dialog(cx, a.settingsDialogProps()),
	}
	children = append(children, a.deleteDialogNodes()...)
	return core.View{Style: kit.FillStyle, Children: children}
}

func filterItems(items []model.Item, chip, query string) []model.Item {
	q := strings.ToLower(strings.TrimSpace(query))
	unicodeFold := false
	for _, r := range q {
		if r >= 0x80 && unicode.ToUpper(r) != r {
			unicodeFold = true
			break
		}
	}
	capHint := 0
	if q == "" {
		capHint = len(items)
	}
	out := make([]model.Item, 0, capHint)
	for _, it := range items {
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
		if q != "" && !itemMatchesQuery(it, q, unicodeFold) {
			continue
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func itemMatchesQuery(it model.Item, q string, unicodeFold bool) bool {
	if containsFold(it.Title, q, unicodeFold) || containsFold(it.Body, q, unicodeFold) || containsFold(it.URL, q, unicodeFold) {
		return true
	}
	for _, tag := range it.Tags {
		if containsFold(tag, q, unicodeFold) {
			return true
		}
	}
	return false
}

func containsFold(haystack, lowerNeedle string, unicodeFold bool) bool {
	if strings.Contains(haystack, lowerNeedle) {
		return true
	}
	if unicodeFold {
		return strings.Contains(strings.ToLower(haystack), lowerNeedle)
	}
	first := lowerNeedle[0]
	last := len(haystack) - len(lowerNeedle)
	for i := 0; i <= last; i++ {
		c := haystack[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		j := 1
		for ; j < len(lowerNeedle); j++ {
			c = haystack[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lowerNeedle[j] {
				break
			}
		}
		if j == len(lowerNeedle) {
			return true
		}
	}
	return false
}

func sameSelectedItem(a, b *model.Item) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Source == b.Source && a.ExternalID == b.ExternalID && a.Kind == b.Kind &&
		a.Title == b.Title && a.Body == b.Body && a.ContentHTML == b.ContentHTML &&
		a.ExtractedHTML == b.ExtractedHTML && a.FullText == b.FullText &&
		a.HTMLChecked == b.HTMLChecked && a.FullTextChecked == b.FullTextChecked &&
		a.URL == b.URL && a.Author == b.Author && a.Container == b.Container &&
		a.FeedURL == b.FeedURL && a.Starred == b.Starred && a.Unread == b.Unread &&
		a.SavedAt.Equal(b.SavedAt) && a.SyncedAt.Equal(b.SyncedAt) &&
		slices.Equal(a.Tags, b.Tags) && slices.Equal(a.Media, b.Media) && bytes.Equal(a.Raw, b.Raw)
}

func latestSyncedAt(items []model.Item) time.Time {
	var latest time.Time
	for _, it := range items {
		if it.SyncedAt.After(latest) {
			latest = it.SyncedAt
		}
	}
	return latest
}

func (a *app) desktopRoot(cx *core.Scope) core.Node {
	return kit.RowView(kit.FillStyle,
		sidebarui.View(cx, a.sidebarProps()),
		kit.Divider(cx),
		listui.Pane(cx, a.listProps()),
		kit.Divider(cx),
		detailui.View(cx, a.detailProps(false)),
	)
}

func (a *app) mobileRoot(cx *core.Scope) core.Node {
	return core.View{
		Style: kit.FillStyle,
		Children: []core.Node{
			listui.Mobile(cx, a.listProps()),
			core.Show{
				When: func() bool { return a.detailOpen.Get() && a.selected.Get() != nil },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{
							Position: core.Absolute,
							Top:      core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
						},
						Children: []core.Node{detailui.View(cx, a.detailProps(true))},
					}
				},
			},
		},
	}
}
