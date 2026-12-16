package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
)

func (a *app) sourceTabs(cx *core.Scope, testID string) core.Node {
	return ui.Tabs[string]{
		Equal:  true,
		Label:  "按来源过滤",
		TestID: testID,
		Options: []ui.Option[string]{
			{Value: "", Label: "全部"},
			{Value: string(model.SourceTelegram), Label: "Telegram"},
			{Value: string(model.SourceRaindrop), Label: "Raindrop"},
			{Value: string(model.SourceRSS), Label: "RSS"},
		},
		Value:    func() string { return a.filter.Get() },
		OnChange: func(v string) { a.filter.Set(v) },
	}
}

func (a *app) chipTabs(cx *core.Scope) core.Node {
	return ui.Tabs[string]{
		Variant: ui.TabsUnderline,
		Label:   "按状态过滤",
		TestID:  "chipTabs",
		Options: []ui.Option[string]{
			{Value: "unread", Label: "未读"},
			{Value: "star", Label: "星标"},
			{Value: "all", Label: "全部"},
			{Value: "archived", Label: "已归档"},
		},
		Value:    func() string { return a.chip.Get() },
		OnChange: func(v string) { a.chip.Set(v) },
	}
}

func (a *app) searchField(cx *core.Scope) core.Node {
	return ui.Input{
		Ref:         a.searchRef,
		TestID:      "search",
		Placeholder: "搜索标题与正文",
		Value:       func() string { return a.query.Get() },
		OnChange:    func(s string) { a.query.Set(s) },
		OnFocus:     func() { a.editing.Set(true) },
		OnBlur:      func() { a.editing.Set(false) },
	}
}

func (a *app) listPaneView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(348), FlexShrink: core.NoShrink,
				Background: cx.Palette().Background,
			}
		},
		Children: []core.Node{
			col(core.Style{Padding: core.Symmetric(12, 14), Gap: 8},
				txtf(cx, func() string {
					if f := a.filter.Get(); f != "" {
						return model.Source(f).Label()
					}
					return "收件箱"
				}, 17, core.FontWeightSemibold, colors.Text),
				a.sourceTabs(cx, "sourceTabs"),
				a.chipTabs(cx),
			),
			a.itemsList(cx),
		},
	}
}

func (a *app) mobileListView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0),
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: cx.Palette().Background}
		},
		Children: []core.Node{
			col(core.Style{Padding: core.Symmetric(10, 16), Gap: 8},
				rowView(core.Style{AlignItems: core.AlignCenter, Gap: 8},
					col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
						txtf(cx, func() string {
							if f := a.filter.Get(); f != "" {
								return model.Source(f).Label()
							}
							return "收件箱"
						}, 22, core.FontWeightBold, colors.Text),
						txtf(cx, func() string {
							return fmt.Sprintf("%d 未读 · Telegram / Raindrop / RSS · 本地同步", a.countWhere(func(it model.Item) bool { return it.Unread && !it.Archived() }))
						}, 12.5, core.FontWeightNormal, colors.Muted),
					),
					ui.IconButton{
						Icon: lucide.Settings, Label: "设置", TestID: "settingsButton",
						OnPress: a.openSettings,
					},
				),
				a.sourceTabs(cx, "mobileSourceTabs"),
				a.searchField(cx),
				a.chipTabs(cx),
				core.Show{
					When: func() bool { return a.status.Get() != "" },
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: func() string { return a.status.Get() },
							MaxLines:    2,
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 11.5, LineHeight: 15, Color: cx.Palette().TextMuted}
							},
						}
					},
				},
			),
			a.itemsList(cx),
			a.bottomTabBar(cx),
		},
	}
}

func (a *app) itemsList(cx *core.Scope) core.Node {
	return ui.List{
		Label:  "收藏条目",
		TestID: "items",
		Count:  func() int { return len(a.filtered.Get()) },
		Key: func(i int) any {
			list := a.filtered.Get()
			if i < 0 || i >= len(list) {
				return i
			}
			return list[i].Key()
		},
		RowLabel: func(i int) string {
			list := a.filtered.Get()
			if i < 0 || i >= len(list) {
				return ""
			}
			return list[i].Title
		},
		EstimatedSize: 98,
		ListStyle:     core.Style{Padding: core.All(8)},
		OnActivate: func(i int) {
			list := a.filtered.Get()
			if i >= 0 && i < len(list) {
				a.selectKey(list[i].Key())
			}
		},
		Row: func(cx2 *core.Scope, row core.ListRow) core.Node {
			return a.itemRow(cx2, row)
		},
		Empty: a.emptyView(cx),
		Style: fillStyle,
	}
}

func (a *app) emptyView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return col(core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 6},
		txt(cx, "没有符合条件的条目", 15, core.FontWeightSemibold, colors.Text),
		txt(cx, "换个来源、状态，或清除搜索词。", 12.5, core.FontWeightNormal, colors.Muted),
		core.View{Style: core.Style{Height: core.Pt(8)}},
		ui.Button{Text: "清除筛选", Variant: ui.ButtonSecondary, OnPress: func() {
			a.query.Set("")
			a.filter.Set("")
			a.chip.Set("unread")
		}},
	)
}

func (a *app) itemRow(cx *core.Scope, row core.ListRow) core.Node {
	colors := ui.ColorsOf(cx)
	item := func() model.Item {
		list := a.filtered.Get()
		i := core.Untracked(cx, row.Index)
		if i < 0 || i >= len(list) {
			return model.Item{}
		}
		return list[i]
	}
	return core.View{
		OnPress: func(core.PressEvent) {
			list := a.filtered.Get()
			i := core.Untracked(cx, row.Index)
			if i >= 0 && i < len(list) {
				a.selectKey(list[i].Key())
			}
		},
		Style: core.Style{
			Direction: core.Row, Gap: 10, AlignItems: core.AlignStart,
			Width:   core.Pct(100),
			Padding: core.Symmetric(10, 10), CornerRadius: 10,
		},
		StyleFunc: func() core.Style {
			st := core.Style{
				Hover:  &core.Style{Background: cx.Palette().SurfaceHover},
				Active: &core.Style{Background: cx.Palette().SurfacePressed},
			}
			if a.sel.Get() == item().Key() {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			// type thumbnail
			core.View{
				StyleFunc: func() core.Style {
					return core.Style{
						Width: core.Pt(52), Height: core.Pt(52), FlexShrink: core.NoShrink,
						CornerRadius: 10, Overflow: core.Hidden,
						Background: sourceColor(cx, item().Source),
					}
				},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							st := core.Style{
								Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
								AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
							}
							if rowThumbAvailable(item()) {
								st.Visibility = core.VisibilityHidden
							}
							return st
						},
						Children: []core.Node{
							core.Icon{
								SVGFunc: func() *core.SVG { return iconForKind(item().Kind)() },
								Style:   core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: core.RGB(0xFFFFFF)},
							},
						},
					},
					core.Image{
						SourceFunc: func() core.ImageSource {
							it := item()
							if !rowThumbAvailable(it) {
								return core.ImageSource{}
							}
							src, video, ok := inlinePreview(it)
							if !ok || video {
								return core.ImageSource{}
							}
							return core.Src(src)
						},
						LabelFunc: func() string { return item().Title },
						TestIDFunc: func() string {
							it := item()
							if !rowThumbAvailable(it) {
								return ""
							}
							if _, video, ok := inlinePreview(it); !ok || video {
								return ""
							}
							return "rowThumb-" + string(it.Source) + "-" + it.ExternalID
						},
						StyleFunc: func() core.Style {
							st := core.Style{
								Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0),
								Width: core.Pct(100), Height: core.Pct(100),
							}
							it := item()
							if !rowThumbAvailable(it) {
								st.Visibility = core.VisibilityHidden
								return st
							}
							if _, video, ok := inlinePreview(it); !ok || video {
								st.Visibility = core.VisibilityHidden
							}
							return st
						},
					},
				},
			},
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
				rowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
					ui.Textf(func() string { return item().Source.Label() }, 11, core.FontWeightSemibold,
						func() core.Color { return sourceColor(cx, item().Source) }),
					txtf(cx, func() string { return kindLabel(item().Kind) }, 11, core.FontWeightNormal, colors.Faint),
					core.View{Style: core.Style{FlexGrow: 1}},
					core.Show{
						When: func() bool { return item().Unread },
						Then: func(*core.Scope) core.Node {
							return core.View{StyleFunc: func() core.Style {
								return core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, Background: cx.Palette().Accent}
							}}
						},
					},
					core.Show{
						When: func() bool { return item().Starred },
						Then: func(*core.Scope) core.Node {
							return core.Icon{SVG: lucide.Star(), StyleFunc: func() core.Style {
								return core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: starColor(cx)}
							}}
						},
					},
				),
				core.Text{
					ContentFunc: func() string { return item().Title },
					MaxLines:    2,
					StyleFunc: func() core.Style {
						weight := core.FontWeightNormal
						if item().Unread {
							weight = core.FontWeightSemibold
						}
						return core.Style{FontSize: 13.5, LineHeight: 18, FontWeight: weight, Color: cx.Palette().Text, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
					},
				},
				core.Show{
					When: func() bool {
						it := item()
						return rowExcerpt(it.Title, it.URL, it.Body) != ""
					},
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: func() string {
								it := item()
								return rowExcerpt(it.Title, it.URL, it.Body)
							},
							MaxLines: 2,
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 12.5, LineHeight: 17, Color: cx.Palette().TextMuted, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
							},
						}
					},
				},
				rowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
					core.Text{
						ContentFunc: func() string { return domainLabel(item()) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{FontSize: 11, Color: cx.Palette().TextMuted, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
						},
					},
					core.View{Style: core.Style{FlexGrow: 1}},
					txtf(cx, func() string { return fmtWhen(item().SavedAt) }, 11, core.FontWeightNormal, colors.Faint),
				),
			),
		},
	}
}

func (a *app) bottomTabBar(cx *core.Scope) core.Node {
	syncTab := a.bottomTab(cx, lucide.RefreshCw, func() string {
		if a.busyRaindrop.Get() || a.busyRSS.Get() || a.busyTelegram.Get() {
			return "同步中"
		}
		return "同步"
	},
		func() bool { return a.busyRaindrop.Get() || a.busyRSS.Get() || a.busyTelegram.Get() },
		func() { a.syncAll() }).(core.View)
	syncTab.TestID = "mobileSyncTab"
	return col(core.Style{Gap: 0},
		core.View{
			StyleFunc: func() core.Style {
				return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
			},
		},
		rowView(core.Style{Background: cx.Palette().Background},
			a.bottomTab(cx, lucide.Inbox, func() string { return "收件箱" },
				func() bool { return a.chip.Get() == "unread" },
				func() { a.chip.Set("unread"); a.detailOpen.Set(false) }),
			a.bottomTab(cx, lucide.Star, func() string { return "星标" },
				func() bool { return a.chip.Get() == "star" },
				func() { a.chip.Set("star"); a.detailOpen.Set(false) }),
			a.bottomTab(cx, lucide.Archive, func() string { return "已归档" },
				func() bool { return a.chip.Get() == "archived" },
				func() { a.chip.Set("archived"); a.detailOpen.Set(false) }),
			syncTab,
		),
	)
}

func (a *app) bottomTab(cx *core.Scope, icon func() *core.SVG, label func() string, active func() bool, onPress func()) core.Node {
	return core.View{
		OnPress: func(core.PressEvent) { onPress() },
		Style:   core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Padding: core.Symmetric(8, 0)},
		Children: []core.Node{
			col(core.Style{AlignItems: core.AlignCenter, Gap: 3},
				core.Icon{SVG: icon(), StyleFunc: func() core.Style {
					c := ui.ColorsOf(cx).Muted()
					if active() {
						c = cx.Palette().Accent
					}
					return core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: c}
				}},
				core.Text{
					ContentFunc: label,
					StyleFunc: func() core.Style {
						c := ui.ColorsOf(cx).Muted()
						w := core.FontWeightNormal
						if active() {
							c = cx.Palette().Accent
							w = core.FontWeightSemibold
						}
						return core.Style{FontSize: 11, FontWeight: w, Color: c}
					},
				},
			),
		},
	}
}
