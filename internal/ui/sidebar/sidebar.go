package sidebar

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
)

type Props struct {
	CountWhere       func(func(model.Item) bool) int
	Chip             func() string
	SetChip          func(string)
	Query            func() string
	SetQuery         func(string)
	SearchRef        *core.Ref
	SetEditing       func(bool)
	Status           func() string
	BusyRaindrop     func() bool
	BusyRSS          func() bool
	BusyTelegram     func() bool
	BusyYouTube      func() bool
	TelegramLoggedIn func() bool
	SourceUpdatedAt  func(model.Source) time.Time
	OnSyncRaindrop   func()
	OnSyncRSS        func()
	OnSyncTelegram   func()
	OnSyncYouTube    func()
	OnSettings       func()
}

func View(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(232), FlexShrink: core.NoShrink,
				Padding: core.All(12), Gap: 2,
				Background: cx.Palette().Surface,
			}
		},
		Children: []core.Node{
			kit.Col(core.Style{Gap: 2},
				kit.Txt(cx, "COLLECT", 10.5, core.FontWeightBold, colors.Muted),
			),
			core.View{Style: core.Style{Height: core.Pt(12)}},
			kit.SearchInput(cx, p.SearchRef, p.Query, p.SetQuery, p.SetEditing),
			core.View{Style: core.Style{Height: core.Pt(14)}},
			kit.Txt(cx, "视图", 11, core.FontWeightSemibold, colors.Faint),
			core.View{Style: core.Style{Height: core.Pt(4)}},
			navRow(cx, lucide.Inbox, "收件箱",
				func() string {
					return fmt.Sprintf("%d 未读", p.CountWhere(func(it model.Item) bool { return it.Unread }))
				}, "unreadCount",
				func() bool { return p.Chip() == "unread" },
				func() { p.SetChip("unread") }),
			navRow(cx, lucide.Star, "星标",
				func() string { return fmt.Sprintf("%d", p.CountWhere(func(it model.Item) bool { return it.Starred })) },
				"starCount",
				func() bool { return p.Chip() == "star" },
				func() { p.SetChip("star") }),

			core.View{Style: kit.FillStyle},
			kit.Txt(cx, "同步", 11, core.FontWeightSemibold, colors.Faint),
			core.View{Style: core.Style{Height: core.Pt(4)}},
			syncRow(cx, p, syncRowProps{
				source:   model.SourceRaindrop,
				name:     func() string { return "Raindrop" },
				busy:     p.BusyRaindrop,
				onPress:  p.OnSyncRaindrop,
				testID:   "syncRaindropBtn",
				statusID: "syncRaindropStatus",
				label: func() string {
					if p.BusyRaindrop() {
						return "正在同步 Raindrop"
					}
					return "同步 Raindrop"
				},
			}),
			syncRow(cx, p, syncRowProps{
				source:   model.SourceRSS,
				name:     func() string { return "RSS 订阅" },
				busy:     p.BusyRSS,
				onPress:  p.OnSyncRSS,
				testID:   "syncRSSBtn",
				statusID: "syncRSSStatus",
				label: func() string {
					if p.BusyRSS() {
						return "正在轮询 RSS"
					}
					return "同步 RSS（本地轮询）"
				},
			}),
			syncRow(cx, p, syncRowProps{
				source: model.SourceTelegram,
				name: func() string {
					if p.TelegramLoggedIn() {
						return "Telegram Saved"
					}
					return "导入 Telegram 导出"
				},
				busy:     p.BusyTelegram,
				onPress:  p.OnSyncTelegram,
				testID:   "syncTelegramBtn",
				statusID: "syncTelegramStatus",
				label: func() string {
					switch {
					case p.BusyTelegram():
						return "正在同步 Telegram"
					case p.TelegramLoggedIn():
						return "同步 Telegram"
					default:
						return "导入 Telegram 导出"
					}
				},
			}),
			syncRow(cx, p, syncRowProps{
				source:   model.SourceYouTube,
				name:     func() string { return "YouTube" },
				busy:     p.BusyYouTube,
				onPress:  p.OnSyncYouTube,
				testID:   "syncYouTubeBtn",
				statusID: "syncYouTubeStatus",
				label: func() string {
					if p.BusyYouTube() {
						return "正在同步 YouTube"
					}
					return "同步 YouTube"
				},
			}),
			core.Show{
				When: func() bool { return p.Status() != "" },
				Then: func(*core.Scope) core.Node {
					return kit.Col(core.Style{Padding: core.Edges{Top: 6, Bottom: 8, Left: 8, Right: 8}},
						core.Text{
							ContentFunc: func() string { return p.Status() },
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 11, LineHeight: 15, Color: colors.Muted()}
							},
						},
					)
				},
			},
			core.View{Style: core.Style{Height: core.Pt(6)}},
			settingsRow(cx, p),
		},
	}
}

func navRow(cx *core.Scope, icon func() *core.SVG, label string, count func() string, countID string, active func() bool, onPress func()) core.Node {
	return core.View{
		OnPress: func(core.PressEvent) { onPress() },
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Padding: core.Symmetric(6, 8), CornerRadius: 7,
			}
			if active() {
				st.Background = cx.Palette().Selection
			} else {
				st.Hover = &core.Style{Background: cx.Palette().SurfaceHover}
			}
			return st
		},
		Children: []core.Node{
			core.Icon{SVG: icon(), StyleFunc: func() core.Style {
				c := ui.ColorsOf(cx).Muted()
				if active() {
					c = cx.Palette().Text
				}
				return core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: c}
			}},
			core.Text{
				Content: label,
				StyleFunc: func() core.Style {
					weight := core.FontWeightMedium
					if active() {
						weight = core.FontWeightSemibold
					}
					return core.Style{FontSize: 13, FontWeight: weight, Color: cx.Palette().Text, FlexGrow: 1}
				},
			},
			core.Text{
				TestID:      countID,
				ContentFunc: count,
				StyleFunc: func() core.Style {
					return core.Style{FontSize: 11.5, Color: ui.ColorsOf(cx).Muted()}
				},
			},
		},
	}
}

type syncRowProps struct {
	source   model.Source
	name     func() string
	busy     func() bool
	onPress  func()
	testID   string
	statusID string
	label    func() string
}

func syncRow(cx *core.Scope, p Props, r syncRowProps) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID:    r.testID,
		Role:      core.RoleButton,
		LabelFunc: r.label,
		Disabled:  r.busy,
		OnPress:   func(core.PressEvent) { r.onPress() },
		StyleFunc: func() core.Style {
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Height: core.Pt(28), Padding: core.Symmetric(0, 8), CornerRadius: 7,
				Hover:    &core.Style{Background: cx.Palette().SurfaceHover},
				Active:   &core.Style{Background: cx.Palette().SurfacePressed},
				Disabled: &core.Style{Opacity: core.Alpha(0.55)},
			}
		},
		Children: []core.Node{
			kit.SourceGlyphTile(cx, r.source, 18),
			core.Text{
				ContentFunc: r.name,
				MaxLines:    1,
				StyleFunc: func() core.Style {
					return core.Style{
						FontSize: 12.5, Color: colors.Text(),
						FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
					}
				},
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			core.Text{
				TestID: r.statusID,
				ContentFunc: func() string {
					if r.busy() {
						return "同步中…"
					}
					if r.source == model.SourceTelegram && !p.TelegramLoggedIn() {
						return ""
					}
					var updated time.Time
					if p.SourceUpdatedAt != nil {
						updated = p.SourceUpdatedAt(r.source)
					}
					return syncWhen(updated, time.Now())
				},
				MaxLines: 1,
				StyleFunc: func() core.Style {
					color := colors.Faint()
					if r.busy() {
						color = cx.Palette().Accent
					}
					return core.Style{FontSize: 10.5, Color: color, FlexShrink: core.NoShrink}
				},
			},
		},
	}
}

func settingsRow(cx *core.Scope, p Props) core.Node {
	return core.View{
		TestID:  "settingsButton",
		Role:    core.RoleButton,
		Label:   "设置",
		OnPress: func(core.PressEvent) { p.OnSettings() },
		StyleFunc: func() core.Style {
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Height: core.Pt(30), Padding: core.Symmetric(0, 9), CornerRadius: 8,
				Background:  cx.Palette().Background,
				BorderWidth: 1, BorderColor: cx.Palette().Border,
				Hover:  &core.Style{Background: cx.Palette().SurfaceHover},
				Active: &core.Style{Background: cx.Palette().SurfacePressed},
			}
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.Settings(), StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: ui.ColorsOf(cx).Muted()}
			}},
			kit.Txt(cx, "设置", 12.5, core.FontWeightMedium, func() core.Color { return cx.Palette().Text }),
		},
	}
}

func syncWhen(t, now time.Time) string {
	if t.IsZero() {
		return "未同步"
	}
	if t.After(now) {
		return "刚刚"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d/time.Minute))
	}
	local, nowLocal := t.Local(), now.Local()
	ly, lm, ld := local.Date()
	ny, nm, nd := nowLocal.Date()
	if ly == ny && lm == nm && ld == nd {
		return local.Format("15:04")
	}
	if ly == ny {
		return local.Format("01-02")
	}
	return local.Format("2006-01-02")
}
