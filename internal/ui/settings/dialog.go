package settings

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
)

type FeedRow struct {
	URL                 string
	Title               string
	ConsecutiveFailures int
}

type TokenTone int

const (
	TokenToneNeutral TokenTone = iota
	TokenToneAccent
	TokenToneDanger
)

type TokenView struct {
	StatusText         string
	RailStatus         string
	PillLabel          string
	PillTone           TokenTone
	Placeholder        string
	PlaceholderCompact string
	CanClear           bool
	ShieldAccent       bool
}

type TokenProps struct {
	Draft    func() string
	SetDraft func(string)
	View     func() TokenView
	OnSave   func()
	OnClear  func()
}

type TelegramProps struct {
	StateText        func() string
	Title            func() string
	RailStatus       func() string
	ShowLoginForm    func() bool
	CredsSaved       func() bool
	EditingCreds     func() bool
	OnEditCreds      func()
	APIIDDraft       func() string
	SetAPIIDDraft    func(string)
	APIHashDraft     func() string
	SetAPIHashDraft  func(string)
	PhoneDraft       func() string
	SetPhoneDraft    func(string)
	CodeDraft        func() string
	SetCodeDraft     func(string)
	PassDraft        func() string
	SetPassDraft     func(string)
	Idle             func() bool
	WaitingQR        func() bool
	WaitingCode      func() bool
	WaitingPassword  func() bool
	QRImage          func() string
	SessionSaved     func() bool
	PathText         func() string
	OnSaveCreds      func()
	OnStartLogin     func()
	OnStartQRLogin   func()
	OnSubmitCode     func()
	OnSubmitPassword func()
	OnCancelLogin    func()
	OnLogout         func()
	OnPickExport     func()
}

type RSSProps struct {
	Feeds            func() []FeedRow
	URLDraft         func() string
	SetURLDraft      func(string)
	TitleDraft       func() string
	SetTitleDraft    func(string)
	IntervalDraft    func() string
	SetIntervalDraft func(string)
	IntervalSaved    func() string
	FeedMessage      func() string
	IntervalMessage  func() string
	OnAdd            func()
	OnDelete         func(string)
	OnPickOPML       func()
	OnExportOPML     func()
	OnSaveInterval   func()
}

type YouTubePlaylistRow struct {
	ID      string
	Title   string
	Count   int
	Enabled bool
}

const (
	YouTubeStatusNeedsClient = "needs_client"
	YouTubeStatusNeedsAuth   = "needs_auth"
	YouTubeStatusWaiting     = "waiting"
	YouTubeStatusConnected   = "connected"
	YouTubeStatusExpired     = "expired"
)

type YouTubeView struct {
	Status        string
	Title         string
	RailStatus    string
	StatusText    string
	PillLabel     string
	PillTone      TokenTone
	Channel       string
	Liked         bool
	Playlists     []YouTubePlaylistRow
	CanConnect    bool
	Waiting       bool
	Connected     bool
	Busy          bool
	EditingCustom bool
	CustomSaved   bool
}

type YouTubeProps struct {
	View                 func() YouTubeView
	OnConnect            func()
	OnCancel             func()
	OnDisconnect         func()
	OnSync               func()
	OnToggleLiked        func(bool)
	OnTogglePlaylist     func(string, bool)
	CustomIDDraft        func() string
	SetCustomIDDraft     func(string)
	CustomSecretDraft    func() string
	SetCustomSecretDraft func(string)
	OnEditCustom         func()
	OnSaveCustom         func()
	OnClearCustom        func()
}

type SyncView struct {
	StatusText string
	RailStatus string
	PillLabel  string
	PillTone   TokenTone
	Busy       bool
	Configured bool
	HasKey     bool
	HasURL     bool
	Pending    int
	Hash       string
}

type SyncProps struct {
	View          func() SyncView
	URLDraft      func() string
	SetURLDraft   func(string)
	KeyDraft      func() string
	SetKeyDraft   func(string)
	OnSave        func()
	OnGenerateKey func()
	OnCopyKey     func()
	OnCopyHash    func()
	OnSyncNow     func()
	OnClear       func()
}

type Props struct {
	Open         func() bool
	OnOpenChange func(bool, base.Reason)
	Compact      func() bool
	Pane         func() string
	SetPane      func(string)
	Message      func() string
	MessagePane  func() string
	OnClose      func()
	SetEditing   func(bool)
	Token        TokenProps
	Telegram     TelegramProps
	YouTube      YouTubeProps
	Sync         SyncProps
	RSS          RSSProps
	Update       UpdateProps
}

const (
	PaneOverview = "overview"
	PaneRaindrop = "raindrop"
	PaneTelegram = "telegram"
	PaneYouTube  = "youtube"
	PaneRSS      = "rss"
	PaneUpdate   = "update"
	PaneSync     = "sync"

	// Style.Merge skips zero values, so tiny positive top radii override
	// the bottom sheet's default rounded corners on a full-screen mobile dialog.
	mobileSheetRadius core.Points = 0.01
)

func Dialog(cx *core.Scope, p Props) core.Node {
	return ui.Dialog{
		TestID:       "settingsDialog",
		Label:        "设置",
		Bare:         true,
		Open:         p.Open,
		OnOpenChange: p.OnOpenChange,
		StyleFunc: func() core.Style {
			colors := ui.ColorsOf(cx)
			win := cx.Env().Window()
			if p.Compact() {
				return core.Style{
					Width: core.Pt(win.Width), Height: core.Pt(win.Height),
					MaxWidth: core.Pt(win.Width), MaxHeight: core.Pt(win.Height),
					CornerRadius: 0, CornerRadii: core.Corners{TopLeft: mobileSheetRadius, TopRight: mobileSheetRadius}, BorderWidth: 0,
					Background: colors.Background(), BorderColor: colors.Border(),
				}
			}
			w, h := core.Points(win.Width-40), core.Points(win.Height-40)
			if w > 820 {
				w = 820
			}
			if w < 320 {
				w = 320
			}
			if h > 600 {
				h = 600
			}
			if h < 320 {
				h = 320
			}
			return core.Style{Width: core.Pt(w), Height: core.Pt(h), CornerRadius: desktopDialogRadius, Background: colors.Background(), BorderColor: colors.Border()}
		},
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				if p.Compact() {
					return mobileShell(cx, p)
				}
				return desktopShell(cx, p)
			}),
		},
	}
}

func resolvePane(pane string, compact bool) string {
	if pane == "" || pane == PaneOverview {
		if compact {
			return PaneOverview
		}
		return PaneRaindrop
	}
	return pane
}

func desktopShell(cx *core.Scope, p Props) core.Node {
	pg := page{cx: cx, p: p}
	pane := func() string {
		return resolvePane(p.Pane(), false)
	}
	refs := map[string]*core.Ref{
		PaneRaindrop: {},
		PaneTelegram: {},
		PaneYouTube:  {},
		PaneRSS:      {},
		PaneUpdate:   {},
		PaneSync:     {},
	}
	return row(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MinHeight: core.Pt(0)},
		rail(cx, pg, refs),
		kit.Divider(cx),
		core.View{
			StyleFunc: func() core.Style {
				return core.Style{
					FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MinHeight: core.Pt(0),
					Background: ui.ColorsOf(cx).Background(),
				}
			},
			Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					return desktopPaneHeader(cx, pg, resolvePane(p.Pane(), false))
				}),
				ui.ScrollView{
					TestID: "settingsScroll",
					Style:  core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0)},
					ContentStyle: core.Style{
						Padding: core.Edges{Top: 18, Right: 26, Bottom: 22, Left: 26},
					},
					Children: []core.Node{
						core.Show{When: func() bool { return pane() == PaneRaindrop }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneRaindrop, raindropBody(cx, pg))
						}},
						core.Show{When: func() bool { return pane() == PaneTelegram }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneTelegram, telegramBody(cx, pg))
						}},
						core.Show{When: func() bool { return pane() == PaneYouTube }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneYouTube, youtubeBody(cx, pg))
						}},
						core.Show{When: func() bool { return pane() == PaneRSS }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneRSS, rssBody(cx, pg))
						}},
						core.Show{When: func() bool { return pane() == PaneUpdate }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneUpdate, updateBody(cx, pg))
						}},
						core.Show{When: func() bool { return pane() == PaneSync }, Then: func(cx *core.Scope) core.Node {
							return desktopPaneBody(cx, pg, PaneSync, syncBody(cx, pg))
						}},
					},
				},
			},
		},
	)
}

func desktopPaneHeader(cx *core.Scope, pg page, pane string) core.Node {
	var tile core.Node
	var title, desc string
	switch pane {
	case PaneRaindrop:
		tile, title, desc = kit.SourceTile(cx, model.SourceRaindrop, 38), "Raindrop", raindropDesc
	case PaneTelegram:
		tile, title, desc = kit.SourceTile(cx, model.SourceTelegram, 38), "Telegram", telegramDesc
	case PaneYouTube:
		tile, title, desc = kit.SourceTile(cx, model.SourceYouTube, 38), "YouTube", youtubeDesc
	case PaneRSS:
		tile, title, desc = kit.SourceTile(cx, model.SourceRSS, 38), "RSS 订阅", rssDesc
	case PaneUpdate:
		tile, title, desc = iconTile(cx, lucide.RefreshCw, 38), "更新", updateDesc
	case PaneSync:
		tile, title, desc = iconTile(cx, lucide.Cloud, 38), "多端同步", syncDesc
	}
	children := []core.Node{}
	if tile != nil {
		children = append(children,
			core.View{
				Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Padding: core.Edges{Top: 8}},
				Children: []core.Node{
					paneHead(cx, tile, title, desc),
				},
			},
		)
	} else {
		children = append(children, spacer())
	}
	children = append(children, ui.IconButton{
		Icon: lucide.X, Label: "关闭设置", TestID: "closeSettings", OnPress: pg.p.OnClose,
	})
	return row(core.Style{
		AlignItems: core.AlignStart, Gap: 8,
		Padding: core.Edges{Top: 14, Right: 16, Left: 26},
	}, children...)
}

func desktopPaneBody(cx *core.Scope, pg page, pane string, body core.Node) core.Node {
	return col(core.Style{Gap: 18},
		paneMessage(cx, pg, pane),
		body,
	)
}

func paneHead(cx *core.Scope, tile core.Node, title, desc string) core.Node {
	colors := ui.ColorsOf(cx)
	descText := kit.Txt(cx, desc, 12.5, core.FontWeightNormal, colors.Muted)
	descText.Style.LineHeight = 18
	descText.Style.MaxWidth = core.Pt(430)
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 13},
		tile,
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 3},
			kit.Txt(cx, title, 20, core.FontWeightBold, colors.Text),
			descText,
		),
	)
}

func rail(cx *core.Scope, pg page, refs map[string]*core.Ref) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(208), FlexShrink: core.NoShrink, Background: ui.ColorsOf(cx).Surface(),
				Padding: core.Symmetric(18, 10), Gap: 3,
			}
		},
		Children: []core.Node{
			col(core.Style{Padding: core.Edges{Left: 10, Right: 10, Bottom: 14}, Gap: 1},
				pg.text("设置", 17, core.FontWeightBold, colors.Text),
				pg.text("Collect", 11.5, core.FontWeightNormal, colors.Muted),
			),
			core.View{
				Role: core.RoleTabList, Label: "设置分类", Style: core.Style{Gap: 3},
				Children: []core.Node{
					railItem(cx, pg, refs, kit.SourceTile(cx, model.SourceRaindrop, 28), PaneRaindrop, "Raindrop", func() string { return tokenRailStatus(pg) }),
					railItem(cx, pg, refs, kit.SourceTile(cx, model.SourceTelegram, 28), PaneTelegram, "Telegram", func() string { return telegramRailStatus(pg) }),
					railItem(cx, pg, refs, kit.SourceTile(cx, model.SourceYouTube, 28), PaneYouTube, "YouTube", func() string { return youtubeRailStatus(pg) }),
					railItem(cx, pg, refs, kit.SourceTile(cx, model.SourceRSS, 28), PaneRSS, "RSS 订阅", func() string { return rssCountText(pg) }),
					railItem(cx, pg, refs, iconTile(cx, lucide.RefreshCw, 28), PaneUpdate, "更新", func() string { return updateRailStatus(pg) }),
					railItem(cx, pg, refs, iconTile(cx, lucide.Cloud, 28), PaneSync, "多端同步", func() string { return syncRailStatus(pg) }),
				},
			},
			spacer(),
			hairline(cx),
			row(core.Style{AlignItems: core.AlignStart, Gap: 9, Padding: core.Edges{Top: 12, Right: 10, Bottom: 4, Left: 10}},
				core.Icon{
					SVG: lucide.ShieldCheck(),
					StyleFunc: func() core.Style {
						return core.Style{Width: core.Pt(15), Height: core.Pt(15), Margin: core.Edges{Top: 1}, Color: ui.ColorsOf(cx).Muted()}
					},
				},
				col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
					pg.text("凭据存系统钥匙串", 11.5, core.FontWeightSemibold, colors.Text),
					pg.text("无后端 · 本地优先", 11.5, core.FontWeightNormal, colors.Muted),
				),
			),
		},
	}
}

func railItem(cx *core.Scope, pg page, refs map[string]*core.Ref, tile core.Node, key, title string, sub func() string) core.Node {
	active := func() bool {
		return resolvePane(pg.p.Pane(), pg.compact) == key
	}
	subText := pg.textf(sub, 11.5, core.FontWeightNormal, ui.ColorsOf(cx).Muted)
	subText.MaxLines = 1
	order := []string{PaneRaindrop, PaneTelegram, PaneYouTube, PaneRSS, PaneUpdate, PaneSync}
	return core.View{
		TestID:    "settingsTab-" + key,
		Ref:       refs[key],
		Role:      core.RoleTab,
		Label:     title,
		Selected:  active,
		Focusable: active,
		OnPress:   func(core.PressEvent) { pg.p.SetPane(key) },
		OnKeyDown: func(e core.KeyEvent) bool {
			idx := 0
			for i, k := range order {
				if k == key {
					idx = i
				}
			}
			next := -1
			switch e.Key {
			case "down", "right":
				next = (idx + 1) % len(order)
			case "up", "left":
				next = (idx + len(order) - 1) % len(order)
			case "home":
				next = 0
			case "end":
				next = len(order) - 1
			default:
				return false
			}
			target := order[next]
			pg.p.SetPane(target)
			if ref := refs[target]; ref != nil {
				cx.Post(func() { ref.Focus() })
			}
			return true
		},
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10,
				MinHeight: core.Pt(48), Padding: core.Symmetric(7, 8), CornerRadius: 9,
				Hover:        &core.Style{Background: c.Hover()},
				FocusVisible: ui.FocusRing(cx, -2),
			}
			if active() {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			tile,
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
				pg.text(title, 13.5, core.FontWeightSemibold, ui.ColorsOf(cx).Text),
				subText,
			),
		},
	}
}

func mobileShell(cx *core.Scope, p Props) core.Node {
	pg := page{cx: cx, p: p, compact: true}
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Background: c.Background(), FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MinHeight: core.Pt(0),
				PaddingEnv: core.EnvAll(core.EnvSafeArea),
			}
		},
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				switch pane := resolvePane(p.Pane(), true); pane {
				case PaneRaindrop, PaneTelegram, PaneYouTube, PaneRSS, PaneUpdate, PaneSync:
					return mobileDetail(cx, pg, pane)
				default:
					return mobileOverview(cx, pg)
				}
			}),
		},
	}
}

func mobileCloseButton(pg page) core.Node {
	return pg.iconButton(ui.IconButton{Icon: lucide.X, Label: "关闭设置", TestID: "closeSettings", OnPress: pg.p.OnClose})
}

func mobileOverview(cx *core.Scope, pg page) core.Node {
	colors := ui.ColorsOf(cx)
	return col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0)},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8, Padding: core.Edges{Top: 14, Right: 16, Bottom: 8, Left: 16}},
			pg.text("设置", 22, core.FontWeightBold, colors.Text),
			spacer(),
			mobileCloseButton(pg),
		),
		ui.ScrollView{
			TestID: "settingsScroll",
			Style:  core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(16)},
			ContentStyle: core.Style{
				Padding: core.Edges{Top: 2, Right: 16, Bottom: 22, Left: 16}, Gap: 10,
			},
			Children: []core.Node{
				pg.card(core.Symmetric(4, 6), 0,
					mobileNavRow(cx, pg, kit.SourceTile(cx, model.SourceRaindrop, 36), PaneRaindrop, "Raindrop", func() string { return tokenRailStatus(pg) }),
					mobileNavRow(cx, pg, kit.SourceTile(cx, model.SourceTelegram, 36), PaneTelegram, "Telegram", func() string { return telegramRailStatus(pg) }),
					mobileNavRow(cx, pg, kit.SourceTile(cx, model.SourceYouTube, 36), PaneYouTube, "YouTube", func() string { return youtubeRailStatus(pg) }),
					mobileNavRow(cx, pg, kit.SourceTile(cx, model.SourceRSS, 36), PaneRSS, "RSS 订阅", func() string { return rssCountText(pg) }),
					mobileNavRow(cx, pg, iconTile(cx, lucide.RefreshCw, 36), PaneUpdate, "更新", func() string { return updateRailStatus(pg) }),
					mobileNavRow(cx, pg, iconTile(cx, lucide.Cloud, 36), PaneSync, "多端同步", func() string { return syncRailStatus(pg) }),
				),
				row(core.Style{AlignItems: core.AlignStart, Gap: 8, Padding: core.Edges{Top: 4, Right: 6, Left: 6}},
					core.Icon{
						SVG: lucide.ShieldCheck(),
						StyleFunc: func() core.Style {
							return core.Style{Width: core.Pt(15), Height: core.Pt(15), Margin: core.Edges{Top: 1}, FlexShrink: core.NoShrink, Color: ui.ColorsOf(cx).Muted()}
						},
					},
					col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
						helperLine(cx, "凭据只存系统钥匙串，不写入 settings.json；环境变量仅作开发覆盖。", true),
					),
				),
			},
		},
	)
}

func mobileNavRow(cx *core.Scope, pg page, tile core.Node, key, title string, sub func() string) core.Node {
	subText := pg.textf(sub, 12.5, core.FontWeightNormal, ui.ColorsOf(cx).Muted)
	subText.MaxLines = 1
	return core.View{
		TestID:  "settingsTab-" + key,
		Role:    core.RoleButton,
		Label:   "打开 " + title + " 设置",
		OnPress: func(core.PressEvent) { pg.p.SetPane(key) },
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
				MinHeight: core.Pt(60), Padding: core.Symmetric(10, 8), CornerRadius: 12,
				Hover:        &core.Style{Background: c.Hover()},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{
			tile,
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
				pg.text(title, 15, core.FontWeightSemibold, ui.ColorsOf(cx).Text),
				subText,
			),
			core.Icon{
				SVG: lucide.ChevronRight(),
				StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: ui.ColorsOf(cx).Muted()}
				},
			},
		},
	}
}

func mobileDetail(cx *core.Scope, pg page, pane string) core.Node {
	title, body := "", core.Node(nil)
	switch pane {
	case PaneRaindrop:
		title, body = "Raindrop", raindropBody(cx, pg)
	case PaneTelegram:
		title, body = "Telegram", telegramBody(cx, pg)
	case PaneYouTube:
		title, body = "YouTube", youtubeBody(cx, pg)
	case PaneRSS:
		title, body = "RSS 订阅", rssBody(cx, pg)
	case PaneUpdate:
		title, body = "更新", updateBody(cx, pg)
	case PaneSync:
		title, body = "多端同步", syncBody(cx, pg)
	}
	return col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0)},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 4, Padding: core.Edges{Top: 8, Right: 12, Bottom: 8, Left: 4}},
			pg.iconButton(ui.IconButton{Icon: lucide.ArrowLeft, Label: "返回设置", TestID: "settingsBack", OnPress: func() { pg.p.SetPane(PaneOverview) }}),
			pg.text(title, 20, core.FontWeightBold, ui.ColorsOf(cx).Text),
			spacer(),
			mobileCloseButton(pg),
		),
		ui.ScrollView{
			TestID: "settingsScroll",
			Style:  core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(16)},
			ContentStyle: core.Style{
				Padding: core.Edges{Top: 2, Right: 16, Bottom: 22, Left: 16}, Gap: 16,
			},
			Children: []core.Node{
				paneMessage(cx, pg, pane),
				body,
			},
		},
	)
}

func inlineControl(cx *core.Scope, compact bool, input ui.Input, button ui.Button) core.Node {
	if compact {
		return col(core.Style{Gap: 8}, input, button)
	}
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 8},
		core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, Children: []core.Node{input}},
		button,
	)
}
