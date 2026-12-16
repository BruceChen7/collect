package sidebar

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
)

type Props struct {
	CountWhere       func(func(model.Item) bool) int
	Filter           func() string
	SetFilter        func(string)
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
	TelegramLoggedIn func() bool
	OnSyncRaindrop   func()
	OnSyncRSS        func()
	OnSyncTelegram   func()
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
			kit.Txt(cx, "COLLECT", 11, core.FontWeightSemibold, colors.Muted),
			kit.Txt(cx, "统一收藏箱", 16, core.FontWeightBold, colors.Text),
			core.View{Style: core.Style{Height: core.Pt(6)}},
			kit.SearchInput(cx, p.SearchRef, p.Query, p.SetQuery, p.SetEditing),
			core.View{Style: core.Style{Height: core.Pt(10)}},
			kit.Txt(cx, "视图", 11, core.FontWeightSemibold, colors.Faint),
			navRow(cx, p, lucide.Inbox,
				func() string {
					return fmt.Sprintf("收件箱 · %d 未读", p.CountWhere(func(it model.Item) bool { return it.Unread && !it.Archived() }))
				},
				func() bool { return p.Chip() == "unread" },
				func() { p.SetChip("unread") }),
			navRow(cx, p, lucide.Star,
				func() string {
					return fmt.Sprintf("星标 · %d", p.CountWhere(func(it model.Item) bool { return it.Starred && !it.Archived() }))
				},
				func() bool { return p.Chip() == "star" },
				func() { p.SetChip("star") }),
			navRow(cx, p, lucide.Archive,
				func() string {
					return fmt.Sprintf("已归档 · %d", p.CountWhere(func(it model.Item) bool { return it.Archived() }))
				},
				func() bool { return p.Chip() == "archived" },
				func() { p.SetChip("archived") }),

			core.View{Style: core.Style{Height: core.Pt(12)}},
			kit.Txt(cx, "来源（点按筛选）", 11, core.FontWeightSemibold, colors.Faint),
			sourceRow(cx, p, model.SourceTelegram),
			sourceRow(cx, p, model.SourceRaindrop),
			sourceRow(cx, p, model.SourceRSS),

			core.View{Style: kit.FillStyle},
			kit.Txt(cx, "同步", 11, core.FontWeightSemibold, colors.Faint),
			kit.Txtf(cx, func() string { return p.Status() }, 12, core.FontWeightNormal, colors.Muted),
			core.View{Style: core.Style{Height: core.Pt(6)}},
			ui.Button{Text: "同步 Raindrop", Variant: ui.ButtonSecondary, Icon: lucide.RefreshCw, TestID: "syncRaindropBtn",
				Busy: func() bool { return p.BusyRaindrop() }, BusyLabel: "正在同步 Raindrop",
				OnPress: p.OnSyncRaindrop, Style: core.Style{Width: core.Pct(100)}},
			ui.Button{Text: "同步 RSS（本地轮询）", Variant: ui.ButtonSecondary, Icon: lucide.RefreshCw, TestID: "syncRSSBtn",
				Busy: func() bool { return p.BusyRSS() }, BusyLabel: "正在轮询 RSS",
				OnPress: p.OnSyncRSS, Style: core.Style{Width: core.Pct(100)}},
			ui.Button{
				TextFunc: func() string {
					if p.TelegramLoggedIn() {
						return "同步 Telegram"
					}
					return "导入 Telegram 导出"
				},
				Variant: ui.ButtonSecondary, Icon: lucide.Send, TestID: "syncTelegramBtn",
				Busy: func() bool { return p.BusyTelegram() }, BusyLabel: "正在同步 Telegram",
				OnPress: p.OnSyncTelegram, Style: core.Style{Width: core.Pct(100)},
			},
			core.View{Style: core.Style{Height: core.Pt(8)}},
			ui.Button{Text: "设置", Variant: ui.ButtonSecondary, Icon: lucide.Settings, TestID: "settingsButton",
				OnPress: p.OnSettings, Style: core.Style{Width: core.Pct(100)}},
			core.View{Style: core.Style{Height: core.Pt(8)}},
			kit.Txt(cx, "本地存储 · 无后端 · 无 X（v1）", 11, core.FontWeightNormal, colors.Faint),
		},
	}
}

// navRow is a sidebar row: icon, dynamic label, selected fill. It is a
// pressable View (not a Button) so the fill can follow selection state.
func navRow(cx *core.Scope, p Props, icon func() *core.SVG, label func() string, active func() bool, onPress func()) core.Node {
	return core.View{
		OnPress: func(core.PressEvent) { onPress() },
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Padding: core.Symmetric(6, 8), CornerRadius: 8,
			}
			if active() {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			core.Icon{SVG: icon(), StyleFunc: func() core.Style {
				c := ui.ColorsOf(cx).Muted()
				w := core.FontWeightNormal
				if active() {
					c = cx.Palette().Text
					w = core.FontWeightSemibold
					_ = w
				}
				return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: c}
			}},
			core.Text{
				ContentFunc: label,
				StyleFunc: func() core.Style {
					weight := core.FontWeightNormal
					if active() {
						weight = core.FontWeightSemibold
					}
					return core.Style{FontSize: 13.5, FontWeight: weight, Color: cx.Palette().Text}
				},
			},
		},
	}
}

func sourceRow(cx *core.Scope, p Props, s model.Source) core.Node {
	colors := ui.ColorsOf(cx)
	src := s
	return core.View{
		OnPress: func(core.PressEvent) {
			if p.Filter() == string(src) {
				p.SetFilter("")
			} else {
				p.SetFilter(string(src))
			}
		},
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Padding: core.Symmetric(5, 8), CornerRadius: 8,
			}
			if p.Filter() == string(src) {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			kit.SourceTile(cx, src, 20),
			core.Text{
				ContentFunc: func() string { return src.Label() },
				StyleFunc: func() core.Style {
					weight := core.FontWeightNormal
					if p.Filter() == string(src) {
						weight = core.FontWeightSemibold
					}
					return core.Style{FontSize: 13.5, FontWeight: weight, Color: cx.Palette().Text}
				},
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			kit.Txtf(cx, func() string {
				n := p.CountWhere(func(it model.Item) bool { return it.Source == src && !it.Archived() })
				return fmt.Sprintf("%d 条", n)
			}, 11.5, core.FontWeightNormal, colors.Muted),
		},
	}
}
