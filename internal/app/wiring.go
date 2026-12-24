package app

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	detailui "collect/internal/ui/detail"
	listui "collect/internal/ui/list"
	settingsui "collect/internal/ui/settings"
	sidebarui "collect/internal/ui/sidebar"
)

func (a *app) setEditing(v bool) {
	s := a.search.Get()
	s.editing = v
	a.search.Set(s)
}

func (a *app) setChip(v string) {
	a.chip.Set(chipFilter(v))
	a.resetListScroll()
}

func (a *app) setQuery(v string) {
	s := a.search.Get()
	s.query = v
	a.search.Set(s)
	a.resetListScroll()
}

func (a *app) resetListScroll() {
	if a.listRef != nil {
		a.listRef.ScrollTo(core.Point{}, false)
	}
}

func (a *app) countWhere(pred func(model.Item) bool) int {
	n := 0
	for _, it := range a.items.Get() {
		if pred(it) {
			n++
		}
	}
	return n
}

func (a *app) sidebarProps() sidebarui.Props {
	return sidebarui.Props{
		CountWhere:       a.countWhere,
		Chip:             func() string { return string(a.chip.Get()) },
		SetChip:          a.setChip,
		Query:            func() string { return a.search.Get().query },
		SetQuery:         a.setQuery,
		SearchRef:        a.searchRef,
		SetEditing:       a.setEditing,
		Status:           func() string { return a.status.Get() },
		BusyRaindrop:     func() bool { return a.sourceBusy.Get().Raindrop },
		BusyRSS:          func() bool { return a.sourceBusy.Get().RSS },
		BusyTelegram:     func() bool { return a.sourceBusy.Get().Telegram },
		BusyYouTube:      func() bool { return a.ytView.Get().Busy },
		TelegramLoggedIn: a.telegramLoggedIn,
		SourceUpdatedAt:  func(s model.Source) time.Time { return latestSourceSyncedAt(a.items.Get(), s) },
		OnSyncRaindrop:   a.syncRaindrop,
		OnSyncRSS:        func() { a.syncRSS(false) },
		OnSyncTelegram:   a.syncTelegram,
		OnSyncYouTube:    func() { a.syncYouTube(false) },
		OnSettings:       a.openSettings,
	}
}

func (a *app) listProps() listui.Props {
	return listui.Props{
		Chip:       func() string { return string(a.chip.Get()) },
		SetChip:    a.setChip,
		Query:      func() string { return a.search.Get().query },
		SetQuery:   a.setQuery,
		SearchRef:  a.searchRef,
		ListRef:    a.listRef,
		SetEditing: a.setEditing,
		Filtered:   func() []*model.Item { return a.filtered.Get() },
		Count: func(chip string) int {
			switch chip {
			case "unread":
				return a.countWhere(func(it model.Item) bool { return it.Unread })
			case "star":
				return a.countWhere(func(it model.Item) bool { return it.Starred })
			default:
				return len(a.items.Get())
			}
		},
		SelectedKey: func() string { return a.selection.Get().key },
		SelectKey:   a.selectKey,
		Status:      func() string { return a.status.Get() },
		UpdatedAt:   func() time.Time { return latestSyncedAt(a.items.Get()) },
		BusyAll: func() bool {
			b := a.sourceBusy.Get()
			return b.Raindrop || b.RSS || b.Telegram || a.ytView.Get().Busy
		},
		OnSyncAll:   a.syncAll,
		OnSettings:  a.openSettings,
		CloseDetail: a.closeDetail,
	}
}

func (a *app) detailProps(compact bool) detailui.Props {
	return detailui.Props{
		Selected:        func() *model.Item { return a.selected.Get() },
		Compact:         compact,
		OnBack:          a.closeDetail,
		OnOpenOriginal:  a.openOriginal,
		OnToggleStar:    a.toggleStar,
		OnDelete:        a.requestDeleteSelected,
		OnCopyLink:      a.copySelectedLink,
		CanLoadOriginal: a.canLoadTelegramOriginal,
		OriginalBusy: func(it model.Item) bool {
			v := a.tgOriginalView.Get()
			return v.busy && v.key == it.Key()
		},
		OriginalMessage: func(it model.Item) string {
			v := a.tgOriginalView.Get()
			if v.errKey != it.Key() {
				return ""
			}
			return v.errMsg
		},
		OnLoadOriginal: a.loadSelectedOriginal,
	}
}

func (a *app) telegramPathText() string {
	if env := strings.TrimSpace(os.Getenv("COLLECT_TELEGRAM_EXPORT")); env != "" {
		return env + "（环境变量生效中）"
	}
	if p := a.telegramPath.Get(); p != "" {
		return p
	}
	return "未选择。用 tdl 从 Telegram 导出 Saved Messages 的 JSON 后在这里选择。"
}

func (a *app) settingsDialogProps() settingsui.Props {
	return settingsui.Props{
		Open: func() bool { return a.settingsOpen.Get() },
		OnOpenChange: func(open bool, _ base.Reason) {
			if open {
				a.tokenDraft.Set("")
				a.refreshTokenState()
				return
			}
			a.closeSettings()
		},
		Compact:     func() bool { return a.compact.Get() },
		Pane:        func() string { return a.settingsPane.Get() },
		SetPane:     func(v string) { a.settingsPane.Set(v) },
		Message:     func() string { return a.settingsMsg.Get() },
		MessagePane: func() string { return a.settingsMsgPane.Get() },
		OnClose:     a.closeSettings,
		SetEditing:  a.setEditing,
		Token: settingsui.TokenProps{
			Draft:    func() string { return a.tokenDraft.Get() },
			SetDraft: func(v string) { a.tokenDraft.Set(v) },
			View:     a.tokenView,
			OnSave:   func() { a.saveRaindropToken(a.tokenDraft.Get()) },
			OnClear:  a.clearRaindropToken,
		},
		Telegram: settingsui.TelegramProps{
			StateText:        func() string { return a.telegramAccount().stateText() },
			Title:            func() string { return a.telegramAccount().title() },
			RailStatus:       func() string { return a.telegramAccount().railStatus() },
			ShowLoginForm:    func() bool { return a.telegramAccount().showLoginForm() },
			CredsSaved:       func() bool { return a.tgCredsSaved.Get() },
			EditingCreds:     func() bool { return a.tgEditingCreds.Get() },
			OnEditCreds:      func() { a.tgEditingCreds.Set(true) },
			APIIDDraft:       func() string { return a.tgAPIIDDraft.Get() },
			SetAPIIDDraft:    func(v string) { a.tgAPIIDDraft.Set(v) },
			APIHashDraft:     func() string { return a.tgAPIHashDraft.Get() },
			SetAPIHashDraft:  func(v string) { a.tgAPIHashDraft.Set(v) },
			PhoneDraft:       func() string { return a.tgPhoneDraft.Get() },
			SetPhoneDraft:    func(v string) { a.tgPhoneDraft.Set(v) },
			CodeDraft:        func() string { return a.tgCodeDraft.Get() },
			SetCodeDraft:     func(v string) { a.tgCodeDraft.Set(v) },
			PassDraft:        func() string { return a.tgPassDraft.Get() },
			SetPassDraft:     func(v string) { a.tgPassDraft.Set(v) },
			Idle:             func() bool { return a.tgStep.Get().idle() },
			WaitingQR:        func() bool { return a.tgStep.Get().waitingQR() },
			WaitingCode:      func() bool { return a.tgStep.Get().waitingCode() },
			WaitingPassword:  func() bool { return a.tgStep.Get().waitingPassword() },
			QRImage:          func() string { return a.tgQRImage.Get() },
			SessionSaved:     func() bool { return a.tgSessionSaved.Get() },
			PathText:         a.telegramPathText,
			OnSaveCreds:      a.saveTelegramCreds,
			OnStartLogin:     a.startTelegramLogin,
			OnStartQRLogin:   a.startTelegramQRLogin,
			OnSubmitCode:     a.submitTelegramCode,
			OnSubmitPassword: a.submitTelegramPassword,
			OnCancelLogin:    a.cancelTelegramLogin,
			OnLogout:         a.logoutTelegram,
			OnPickExport:     a.pickTelegramExport,
		},
		YouTube: settingsui.YouTubeProps{
			View:              a.youtubeSettingsView,
			OnConnect:         a.connectYouTube,
			OnCancel:          a.cancelYouTubeAuth,
			OnDisconnect:      a.disconnectYouTube,
			OnSync:            func() { a.syncYouTube(false) },
			OnToggleLiked:     a.toggleYouTubeLiked,
			OnTogglePlaylist:  a.toggleYouTubePlaylist,
			CustomIDDraft:     func() string { return a.ytCustomIDDraft.Get() },
			SetCustomIDDraft:  func(v string) { a.ytCustomIDDraft.Set(v) },
			CustomSecretDraft: func() string { return a.ytCustomSecretDraft.Get() },
			SetCustomSecretDraft: func(v string) {
				a.ytCustomSecretDraft.Set(v)
			},
			OnEditCustom:  a.toggleYouTubeCustomEdit,
			OnSaveCustom:  a.saveYouTubeCustomClient,
			OnClearCustom: a.clearYouTubeCustomClient,
		},
		RSS: settingsui.RSSProps{
			Feeds: func() []settingsui.FeedRow {
				var rows []settingsui.FeedRow
				for _, f := range a.feedsSig.Get() {
					rows = append(rows, settingsui.FeedRow{URL: f.URL, Title: f.Title, ConsecutiveFailures: f.ConsecutiveFailures})
				}
				return rows
			},
			URLDraft:         func() string { return a.rssURLDraft.Get() },
			SetURLDraft:      func(v string) { a.rssURLDraft.Set(v); a.rssFeedMsg.Set("") },
			TitleDraft:       func() string { return a.rssTitleDraft.Get() },
			SetTitleDraft:    func(v string) { a.rssTitleDraft.Set(v); a.rssFeedMsg.Set("") },
			IntervalDraft:    func() string { return a.rssIntervalDraft.Get() },
			SetIntervalDraft: func(v string) { a.rssIntervalDraft.Set(v); a.rssIntervalMsg.Set("") },
			OnAdd:            a.addFeed,
			OnDelete:         a.deleteFeed,
			OnPickOPML:       a.pickOPML,
			OnExportOPML:     a.exportOPML,
			OnSaveInterval:   a.saveRSSInterval,
			IntervalSaved:    func() string { return strconv.Itoa(a.cfg.RSSPollIntervalMinutes) },
			FeedMessage:      func() string { return a.rssFeedMsg.Get() },
			IntervalMessage:  func() string { return a.rssIntervalMsg.Get() },
		},
		Sync: settingsui.SyncProps{
			View:          a.syncSettingsView,
			URLDraft:      func() string { return a.syncURLDraft.Get() },
			SetURLDraft:   func(v string) { a.syncURLDraft.Set(v) },
			KeyDraft:      func() string { return a.syncKeyDraft.Get() },
			SetKeyDraft:   func(v string) { a.syncKeyDraft.Set(v) },
			OnSave:        a.saveSyncConfig,
			OnGenerateKey: a.generateSyncKey,
			OnCopyKey:     a.copySyncKey,
			OnCopyHash:    a.copySyncHash,
			OnSyncNow:     func() { a.syncStates(false) },
			OnClear:       a.clearSyncConfig,
		},
		Update: settingsui.UpdateProps{
			View:         a.updateView,
			OnCheck:      a.checkUpdates,
			OnAutoChecks: a.setAutoUpdateChecks,
		},
	}
}

func latestSourceSyncedAt(items []model.Item, source model.Source) time.Time {
	var latest time.Time
	for _, it := range items {
		if it.Source == source && it.SyncedAt.After(latest) {
			latest = it.SyncedAt
		}
	}
	return latest
}
