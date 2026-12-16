package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
)

func (a *app) sidebarView(cx *core.Scope) core.Node {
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
			txt(cx, "COLLECT", 11, core.FontWeightSemibold, colors.Muted),
			txt(cx, "统一收藏箱", 16, core.FontWeightBold, colors.Text),
			core.View{Style: core.Style{Height: core.Pt(6)}},
			ui.Input{
				Ref:         a.searchRef,
				TestID:      "search",
				Placeholder: "搜索标题与正文",
				Value:       func() string { return a.query.Get() },
				OnChange:    func(s string) { a.query.Set(s) },
				OnFocus:     func() { a.editing.Set(true) },
				OnBlur:      func() { a.editing.Set(false) },
			},
			core.View{Style: core.Style{Height: core.Pt(10)}},
			txt(cx, "视图", 11, core.FontWeightSemibold, colors.Faint),
			a.navRow(cx, lucide.Inbox,
				func() string {
					return fmt.Sprintf("收件箱 · %d 未读", a.countWhere(func(it model.Item) bool { return it.Unread && !it.Archived() }))
				},
				func() bool { return a.chip.Get() == "unread" },
				func() { a.chip.Set("unread") }),
			a.navRow(cx, lucide.Star,
				func() string {
					return fmt.Sprintf("星标 · %d", a.countWhere(func(it model.Item) bool { return it.Starred && !it.Archived() }))
				},
				func() bool { return a.chip.Get() == "star" },
				func() { a.chip.Set("star") }),
			a.navRow(cx, lucide.Archive,
				func() string {
					return fmt.Sprintf("已归档 · %d", a.countWhere(func(it model.Item) bool { return it.Archived() }))
				},
				func() bool { return a.chip.Get() == "archived" },
				func() { a.chip.Set("archived") }),

			core.View{Style: core.Style{Height: core.Pt(12)}},
			txt(cx, "来源（点按筛选）", 11, core.FontWeightSemibold, colors.Faint),
			a.sourceRow(cx, model.SourceTelegram),
			a.sourceRow(cx, model.SourceRaindrop),
			a.sourceRow(cx, model.SourceRSS),

			core.View{Style: fillStyle},
			txt(cx, "同步", 11, core.FontWeightSemibold, colors.Faint),
			txtf(cx, func() string { return a.status.Get() }, 12, core.FontWeightNormal, colors.Muted),
			core.View{Style: core.Style{Height: core.Pt(6)}},
			ui.Button{Text: "同步 Raindrop", Variant: ui.ButtonSecondary, Icon: lucide.RefreshCw, TestID: "syncRaindropBtn",
				Busy: func() bool { return a.busyRaindrop.Get() }, BusyLabel: "正在同步 Raindrop",
				OnPress: a.syncRaindrop, Style: core.Style{Width: core.Pct(100)}},
			ui.Button{Text: "同步 RSS（本地轮询）", Variant: ui.ButtonSecondary, Icon: lucide.RefreshCw, TestID: "syncRSSBtn",
				Busy: func() bool { return a.busyRSS.Get() }, BusyLabel: "正在轮询 RSS",
				OnPress: func() { a.syncRSS(false) }, Style: core.Style{Width: core.Pct(100)}},
			ui.Button{
				TextFunc: func() string {
					if a.telegramLoggedIn() {
						return "同步 Telegram"
					}
					return "导入 Telegram 导出"
				},
				Variant: ui.ButtonSecondary, Icon: lucide.Send, TestID: "syncTelegramBtn",
				Busy: func() bool { return a.busyTelegram.Get() }, BusyLabel: "正在同步 Telegram",
				OnPress: a.syncTelegram, Style: core.Style{Width: core.Pct(100)},
			},
			core.View{Style: core.Style{Height: core.Pt(8)}},
			ui.Button{Text: "设置", Variant: ui.ButtonSecondary, Icon: lucide.Settings, TestID: "settingsButton",
				OnPress: a.openSettings, Style: core.Style{Width: core.Pct(100)}},
			core.View{Style: core.Style{Height: core.Pt(8)}},
			txt(cx, "本地存储 · 无后端 · 无 X（v1）", 11, core.FontWeightNormal, colors.Faint),
		},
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

// navRow is a sidebar row: icon, dynamic label, selected fill. It is a
// pressable View (not a Button) so the fill can follow selection state.
func (a *app) navRow(cx *core.Scope, icon func() *core.SVG, label func() string, active func() bool, onPress func()) core.Node {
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

func (a *app) sourceRow(cx *core.Scope, s model.Source) core.Node {
	colors := ui.ColorsOf(cx)
	src := s
	return core.View{
		OnPress: func(core.PressEvent) {
			if a.filter.Get() == string(src) {
				a.filter.Set("")
			} else {
				a.filter.Set(string(src))
			}
		},
		StyleFunc: func() core.Style {
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
				Padding: core.Symmetric(5, 8), CornerRadius: 8,
			}
			if a.filter.Get() == string(src) {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			sourceTile(cx, src, 20),
			core.Text{
				ContentFunc: func() string { return src.Label() },
				StyleFunc: func() core.Style {
					weight := core.FontWeightNormal
					if a.filter.Get() == string(src) {
						weight = core.FontWeightSemibold
					}
					return core.Style{FontSize: 13.5, FontWeight: weight, Color: cx.Palette().Text}
				},
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			txtf(cx, func() string {
				n := a.countWhere(func(it model.Item) bool { return it.Source == src && !it.Archived() })
				return fmt.Sprintf("%d 条", n)
			}, 11.5, core.FontWeightNormal, colors.Muted),
		},
	}
}
