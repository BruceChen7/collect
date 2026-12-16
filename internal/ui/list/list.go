package list

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
	uikit "collect/internal/ui/theme"
)

type Props struct {
	Filter      func() string
	SetFilter   func(string)
	Chip        func() string
	SetChip     func(string)
	Query       func() string
	SetQuery    func(string)
	SearchRef   *core.Ref
	SetEditing  func(bool)
	Filtered    func() []model.Item
	SelectedKey func() string
	SelectKey   func(string)
	Status      func() string
	UnreadCount func(source string) int
	BusyAll     func() bool
	OnSyncAll   func()
	OnSettings  func()
	CloseDetail func()
}

func sourceTabs(cx *core.Scope, p Props, testID string) core.Node {
	tab := func(value, label string) ui.Option[string] {
		return ui.Option[string]{
			Value: value,
			LabelFunc: func() string {
				return fmt.Sprintf("%s %d", label, p.UnreadCount(value))
			},
		}
	}
	return ui.Tabs[string]{
		Equal:    true,
		Size:     ui.SizeSmall,
		TabStyle: core.Style{Height: core.Pt(32)},
		Label:    "按来源过滤",
		TestID:   testID,
		Options: []ui.Option[string]{
			tab("", "全部来源"),
			tab(string(model.SourceTelegram), "Telegram"),
			tab(string(model.SourceRaindrop), "Raindrop"),
			tab(string(model.SourceRSS), "RSS"),
		},
		Value:    p.Filter,
		OnChange: p.SetFilter,
	}
}

func chipTabs(cx *core.Scope, p Props) core.Node {
	return ui.Tabs[string]{
		Variant: ui.TabsUnderline,
		Label:   "按状态过滤",
		TestID:  "chipTabs",
		Options: []ui.Option[string]{
			{Value: "unread", Label: "未读"},
			{Value: "star", Label: "星标"},
			{Value: "all", Label: "全部条目"},
			{Value: "archived", Label: "已归档"},
		},
		Value:    p.Chip,
		OnChange: p.SetChip,
	}
}

func Pane(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(348), FlexShrink: core.NoShrink,
				Background: cx.Palette().Background,
			}
		},
		Children: []core.Node{
			kit.Col(core.Style{Padding: core.Symmetric(12, 14), Gap: 8},
				kit.Txt(cx, "收件箱", 17, core.FontWeightSemibold, colors.Text),
				sourceTabs(cx, p, "sourceTabs"),
				chipTabs(cx, p),
			),
			itemsList(cx, p),
		},
	}
}

func Mobile(cx *core.Scope, p Props) core.Node {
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
			kit.Col(core.Style{Padding: core.Symmetric(10, 16), Gap: 8},
				kit.RowView(core.Style{AlignItems: core.AlignCenter, Gap: 8},
					kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
						mobileHeaderTitle(cx, p.Chip, colors.Text),
						mobileHeaderSubtitle(cx, colors.Muted),
					),
					kit.RowView(core.Style{AlignItems: core.AlignCenter, Gap: 2},
						mobileSyncButton(cx, p),
						ui.IconButton{
							Icon: lucide.Settings, Label: "设置", TestID: "settingsButton",
							OnPress: p.OnSettings,
						},
					),
				),
				sourceTabs(cx, p, "mobileSourceTabs"),
				kit.SearchInput(cx, p.SearchRef, p.Query, p.SetQuery, p.SetEditing),
				core.Show{
					When: func() bool { return p.Status() != "" },
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: func() string { return p.Status() },
							MaxLines:    2,
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 11.5, LineHeight: 15, Color: cx.Palette().TextMuted}
							},
						}
					},
				},
			),
			itemsList(cx, p),
			bottomTabBar(cx, p),
		},
	}
}

func mobileHeaderTitle(cx *core.Scope, chip func() string, color func() core.Color) core.Text {
	title := kit.Txtf(cx, func() string {
		switch chip() {
		case "all":
			return "全部条目"
		case "star":
			return "星标"
		case "archived":
			return "已归档"
		default:
			return "收件箱"
		}
	}, 22, core.FontWeightBold, color)
	title.TestID = "mobileListTitle"
	return title
}

func mobileSyncButton(cx *core.Scope, p Props) core.Node {
	return base.Button{
		OnPress: func(core.PressEvent) { p.OnSyncAll() },
		LabelFunc: func() string {
			if p.BusyAll() {
				return "同步中"
			}
			return "同步"
		},
		Busy:   p.BusyAll,
		TestID: "mobileSyncButton",
		Style: core.Style{
			Width: core.Pt(28), Height: core.Pt(28), CornerRadius: 8,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			colors := ui.ColorsOf(cx)
			return core.Style{
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{core.Icon{
			SVG: lucide.RefreshCw(),
			StyleFunc: func() core.Style {
				colors := ui.ColorsOf(cx)
				style := core.Style{Width: core.Pt(17), Height: core.Pt(17), Color: colors.Muted()}
				if p.BusyAll() {
					style.Color = cx.Palette().Accent
					if !ui.ReduceMotion(cx) {
						style.Animation = core.KeyframeAnimation{Keyframes: core.KeyframesSpin}
					}
				}
				return style
			},
		}},
	}
}

func mobileHeaderSubtitle(cx *core.Scope, color func() core.Color) core.Text {
	subtitle := kit.Txt(cx, "本地同步", 12.5, core.FontWeightNormal, color)
	subtitle.TestID = "mobileListSubtitle"
	return subtitle
}

func itemsList(cx *core.Scope, p Props) core.Node {
	return ui.List{
		Label:  "收藏条目",
		TestID: "items",
		Count:  func() int { return len(p.Filtered()) },
		Key: func(i int) any {
			list := p.Filtered()
			if i < 0 || i >= len(list) {
				return i
			}
			return list[i].Key()
		},
		RowLabel: func(i int) string {
			list := p.Filtered()
			if i < 0 || i >= len(list) {
				return ""
			}
			return list[i].Title
		},
		EstimatedSize: 98,
		ListStyle:     core.Style{Padding: core.All(8)},
		OnActivate: func(i int) {
			list := p.Filtered()
			if i >= 0 && i < len(list) {
				p.SelectKey(list[i].Key())
			}
		},
		Row: func(cx2 *core.Scope, row core.ListRow) core.Node {
			return itemRow(cx2, p, row)
		},
		Empty: emptyView(cx, p),
		Style: kit.FillStyle,
	}
}

func emptyView(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	return kit.Col(core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 6},
		kit.Txt(cx, "没有符合条件的条目", 15, core.FontWeightSemibold, colors.Text),
		kit.Txt(cx, "换个来源、状态，或清除搜索词。", 12.5, core.FontWeightNormal, colors.Muted),
		core.View{Style: core.Style{Height: core.Pt(8)}},
		ui.Button{Text: "清除筛选", Variant: ui.ButtonSecondary, OnPress: func() {
			p.SetQuery("")
			p.SetFilter("")
			p.SetChip("unread")
		}},
	)
}

func itemRow(cx *core.Scope, p Props, row core.ListRow) core.Node {
	colors := ui.ColorsOf(cx)
	item := func() model.Item {
		list := p.Filtered()
		i := core.Untracked(cx, row.Index)
		if i < 0 || i >= len(list) {
			return model.Item{}
		}
		return list[i]
	}
	return core.View{
		OnPress: func(core.PressEvent) {
			list := p.Filtered()
			i := core.Untracked(cx, row.Index)
			if i >= 0 && i < len(list) {
				p.SelectKey(list[i].Key())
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
			if p.SelectedKey() == item().Key() {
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
						Background: uikit.SourceColor(cx, item().Source),
					}
				},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							st := core.Style{
								Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
								AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
							}
							if kit.RowThumbAvailable(item()) {
								st.Visibility = core.VisibilityHidden
							}
							return st
						},
						Children: []core.Node{
							core.Icon{
								SVGFunc: func() *core.SVG { return kit.IconForKind(item().Kind)() },
								Style:   core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: core.RGB(0xFFFFFF)},
							},
						},
					},
					core.Image{
						SourceFunc: func() core.ImageSource {
							it := item()
							if !kit.RowThumbAvailable(it) {
								return core.ImageSource{}
							}
							src, video, ok := kit.InlinePreview(it)
							if !ok || video {
								return core.ImageSource{}
							}
							return core.Src(src)
						},
						LabelFunc: func() string { return item().Title },
						TestIDFunc: func() string {
							it := item()
							if !kit.RowThumbAvailable(it) {
								return ""
							}
							if _, video, ok := kit.InlinePreview(it); !ok || video {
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
							if !kit.RowThumbAvailable(it) {
								st.Visibility = core.VisibilityHidden
								return st
							}
							if _, video, ok := kit.InlinePreview(it); !ok || video {
								st.Visibility = core.VisibilityHidden
							}
							return st
						},
					},
				},
			},
			kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
				kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
					ui.Textf(func() string { return item().Source.Label() }, 11, core.FontWeightSemibold,
						func() core.Color { return uikit.SourceColor(cx, item().Source) }),
					kit.Txtf(cx, func() string { return kit.KindLabel(item().Kind) }, 11, core.FontWeightNormal, colors.Faint),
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
								return core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: uikit.StarColor(cx)}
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
						return kit.RowExcerpt(it.Title, it.URL, it.Body) != ""
					},
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: func() string {
								it := item()
								return kit.RowExcerpt(it.Title, it.URL, it.Body)
							},
							MaxLines: 2,
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 12.5, LineHeight: 17, Color: cx.Palette().TextMuted, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
							},
						}
					},
				},
				kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
					core.Text{
						ContentFunc: func() string { return kit.DomainLabel(item()) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{FontSize: 11, Color: cx.Palette().TextMuted, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
						},
					},
					core.View{Style: core.Style{FlexGrow: 1}},
					kit.Txtf(cx, func() string { return kit.FmtWhen(item().SavedAt) }, 11, core.FontWeightNormal, colors.Faint),
				),
			),
		},
	}
}

func bottomTabBar(cx *core.Scope, p Props) core.Node {
	return kit.Col(core.Style{Gap: 0},
		core.View{
			StyleFunc: func() core.Style {
				return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
			},
		},
		kit.RowView(core.Style{Background: cx.Palette().Background},
			bottomTab(cx, p, lucide.Inbox, func() string { return "收件箱" },
				func() bool { return p.Chip() == "unread" },
				func() { p.SetChip("unread"); p.CloseDetail() }),
			bottomTab(cx, p, lucide.Layers, func() string { return "全部条目" },
				func() bool { return p.Chip() == "all" },
				func() { p.SetChip("all"); p.CloseDetail() }),
			bottomTab(cx, p, lucide.Star, func() string { return "星标" },
				func() bool { return p.Chip() == "star" },
				func() { p.SetChip("star"); p.CloseDetail() }),
			bottomTab(cx, p, lucide.Archive, func() string { return "已归档" },
				func() bool { return p.Chip() == "archived" },
				func() { p.SetChip("archived"); p.CloseDetail() }),
		),
	)
}

func bottomTab(cx *core.Scope, p Props, icon func() *core.SVG, label func() string, active func() bool, onPress func()) core.Node {
	return core.View{
		OnPress: func(core.PressEvent) { onPress() },
		Style:   core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Padding: core.Symmetric(8, 0)},
		Children: []core.Node{
			kit.Col(core.Style{AlignItems: core.AlignCenter, Gap: 3},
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
