package list

import (
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
	uikit "collect/internal/ui/theme"
)

const (
	entranceMaxRows = 12
	entranceStagger = 50 * time.Millisecond
	entranceWindow  = time.Duration(entranceMaxRows-1)*entranceStagger + 500*time.Millisecond
)

type listEntrance struct{ enabled bool }

func newListEntrance(cx *core.Scope) *listEntrance {
	e := &listEntrance{enabled: !ui.ReduceMotion(cx)}
	if e.enabled {
		cx.AfterFunc(entranceWindow, func() { e.enabled = false })
	}
	return e
}

func (e *listEntrance) style(cx *core.Scope, row core.ListRow) *core.AnimatedStyle {
	if e == nil || !e.enabled {
		return nil
	}
	idx := core.Untracked(cx, row.Index)
	if idx < 0 || idx >= entranceMaxRows {
		return nil
	}
	spec := core.FadeInUp.Spec()
	spec.Timing.Delay = time.Duration(idx) * entranceStagger
	return core.NewMotion(cx, &spec).Style()
}

type Props struct {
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
	UpdatedAt   func() time.Time
	BusyAll     func() bool
	OnSyncAll   func()
	OnSettings  func()
	CloseDetail func()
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
		},
		Value:    p.Chip,
		OnChange: p.SetChip,
	}
}

func Pane(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	entrance := newListEntrance(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(348), FlexShrink: core.NoShrink,
				Background: cx.Palette().Background,
			}
		},
		Children: []core.Node{
			kit.Col(core.Style{Padding: core.Symmetric(14, 16), Gap: 10},
				kit.RowView(core.Style{AlignItems: core.AlignCenter, Gap: 8},
					kit.Txt(cx, "收件箱", 20, core.FontWeightBold, colors.Text),
					updatedPill(cx, p, "desktopUpdatedAt"),
				),
				chipTabs(cx, p),
			),
			itemsList(cx, p, entrance),
		},
	}
}

func Mobile(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	entrance := newListEntrance(cx)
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
				kit.RowView(core.Style{AlignItems: core.AlignCenter, Gap: 10},
					mobileHeaderTitle(cx, p.Chip, colors.Text),
					updatedPill(cx, p, "mobileUpdatedAt"),
					core.View{Style: core.Style{FlexGrow: 1}},
					ui.IconButton{
						Icon: lucide.Settings, Label: "设置", TestID: "settingsButton",
						OnPress: p.OnSettings,
					},
				),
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
			mobileItemsList(cx, p, entrance),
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
		default:
			return "收件箱"
		}
	}, 27, core.FontWeightBold, color)
	title.TestID = "mobileListTitle"
	return title
}

func UpdatedLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return "更新于 " + t.Local().Format("15:04")
}

func updatedPill(cx *core.Scope, p Props, testID string) core.Node {
	return core.Show{
		When: func() bool { return p.UpdatedAt != nil && UpdatedLabel(p.UpdatedAt()) != "" },
		Then: func(*core.Scope) core.Node {
			t := kit.Txtf(cx, func() string { return UpdatedLabel(p.UpdatedAt()) }, 11, core.FontWeightNormal, ui.ColorsOf(cx).Muted)
			t.TestID = testID
			return core.View{
				StyleFunc: func() core.Style {
					return core.Style{
						Background: cx.Palette().Surface, CornerRadius: 10,
						Padding: core.Symmetric(3, 8), AlignItems: core.AlignCenter,
					}
				},
				Children: []core.Node{t},
			}
		},
	}
}

func mobileItemsList(cx *core.Scope, p Props, entrance *listEntrance) core.Node {
	cellStyle := core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter,
		MinHeight: core.Pt(ui.RowHeight - 8), MinWidth: core.Pt(0),
	}
	return core.View{
		Label: "收藏条目",
		Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0)},
		Children: []core.Node{core.List{
			TestID: "items",
			Count:  func() int { return len(p.Filtered()) },
			Key: func(i int) any {
				list := p.Filtered()
				if i < 0 || i >= len(list) {
					return i
				}
				return list[i].Key()
			},
			EstimatedSize: 98,
			Empty:         emptyView(cx, p),
			Style: core.Style{
				FlexGrow: 1, MinHeight: core.Pt(0),
				Padding: core.All(8),
			},
			Row: func(cx2 *core.Scope, row core.ListRow) core.Node {
				return core.View{
					Style: cellStyle,
					LabelFunc: func() string {
						list := p.Filtered()
						i := row.Index()
						if i >= 0 && i < len(list) {
							return list[i].Title
						}
						return ""
					},
					Children: []core.Node{itemRow(cx2, p, row, entrance.style(cx2, row))},
				}
			},
			OnRefresh: func() {
				if !p.BusyAll() {
					p.OnSyncAll()
				}
			},
			Refreshing: p.BusyAll,
		}},
	}
}

func itemsList(cx *core.Scope, p Props, entrance *listEntrance) core.Node {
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
			return desktopRowCell(cx2, p, row, entrance.style(cx2, row))
		},
		Empty: emptyView(cx, p),
		Style: kit.FillStyle,
	}
}

func emptyView(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	return kit.Col(core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 6},
		kit.Txt(cx, "没有符合条件的条目", 15, core.FontWeightSemibold, colors.Text),
		kit.Txt(cx, "换个状态，或清除搜索词。", 12.5, core.FontWeightNormal, colors.Muted),
		core.View{Style: core.Style{Height: core.Pt(8)}},
		ui.Button{Text: "清除筛选", Variant: ui.ButtonSecondary, OnPress: func() {
			p.SetQuery("")
			p.SetChip("unread")
		}},
	)
}

func desktopRowCell(cx *core.Scope, p Props, row core.ListRow, animated *core.AnimatedStyle) core.Node {
	return core.View{
		Style: core.Style{Width: core.Pct(100), Gap: 2},
		Children: []core.Node{
			core.Show{
				When: func() bool { return desktopGroupStart(p.Filtered(), row.Index()) },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{Padding: core.Symmetric(12, 10)},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									return desktopGroupLabel(p.Filtered(), row.Index(), time.Now())
								},
								StyleFunc: func() core.Style {
									return core.Style{
										FontSize: 11, LineHeight: 16, FontWeight: core.FontWeightSemibold,
										Color: cx.Palette().TextMuted,
									}
								},
							},
						},
					}
				},
			},
			desktopItemRow(cx, p, row, animated),
		},
	}
}

func sameLocalDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

func desktopGroupStart(items []model.Item, i int) bool {
	if i < 0 || i >= len(items) {
		return false
	}
	if i == 0 {
		return true
	}
	return !sameLocalDay(items[i-1].SavedAt, items[i].SavedAt)
}

func desktopGroupLabel(items []model.Item, i int, now time.Time) string {
	if i < 0 || i >= len(items) {
		return ""
	}
	t := items[i].SavedAt.Local()
	if t.IsZero() {
		return ""
	}
	day := fmt.Sprintf("%d月%d日", int(t.Month()), t.Day())
	if sameLocalDay(t, now) {
		return "今天 · " + day
	}
	if sameLocalDay(t, now.AddDate(0, 0, -1)) {
		return "昨天 · " + day
	}
	if t.Year() != now.Local().Year() {
		return fmt.Sprintf("%d年%d月%d日", t.Year(), int(t.Month()), t.Day())
	}
	return day
}

func desktopItemRow(cx *core.Scope, p Props, row core.ListRow, animated *core.AnimatedStyle) core.Node {
	colors := ui.ColorsOf(cx)
	item := func() model.Item {
		list := p.Filtered()
		i := row.Index()
		if i < 0 || i >= len(list) {
			return model.Item{}
		}
		return list[i]
	}
	selected := func() bool {
		it := item()
		return it.Key() != "" && p.SelectedKey() == it.Key()
	}
	return core.View{
		TestID: "listRow",
		OnPress: func(core.PressEvent) {
			list := p.Filtered()
			i := row.Index()
			if i >= 0 && i < len(list) {
				p.SelectKey(list[i].Key())
			}
		},
		Style: core.Style{
			Direction: core.Row, Gap: 10, AlignItems: core.AlignStart,
			Width: core.Pct(100), Padding: core.Symmetric(10, 10), CornerRadius: 10,
			Position: core.Relative, Animated: animated,
		},
		StyleFunc: func() core.Style {
			st := core.Style{
				Hover:  &core.Style{Background: cx.Palette().SurfaceHover},
				Active: &core.Style{Background: cx.Palette().SurfacePressed},
			}
			if selected() {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			core.Show{
				When: selected,
				Then: func(*core.Scope) core.Node {
					return core.View{StyleFunc: func() core.Style {
						return core.Style{
							Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(12), Bottom: core.Pt(12),
							Width: core.Pt(3), CornerRadius: 2, Background: cx.Palette().Accent,
						}
					}}
				},
			},
			core.Dynamic(func(cx2 *core.Scope) core.Node {
				it := item()
				if it.Key() == "" {
					return nil
				}
				return kit.SourceGlyphTile(cx2, it.Source, 22)
			}),
			kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 3},
				kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignStart},
					core.Text{
						ContentFunc: func() string { return item().Title },
						MaxLines:    2,
						StyleFunc: func() core.Style {
							weight := core.FontWeightNormal
							if item().Unread {
								weight = core.FontWeightSemibold
							}
							return core.Style{
								FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
								FontSize: 14.5, LineHeight: 20, FontWeight: weight, Color: cx.Palette().Text,
							}
						},
					},
					core.Show{
						When: func() bool { return item().Starred },
						Then: func(*core.Scope) core.Node {
							return core.Icon{SVG: kit.FilledStar(), StyleFunc: func() core.Style {
								return core.Style{
									Width: core.Pt(13), Height: core.Pt(13),
									Margin: core.Edges{Top: 3}, Color: uikit.StarColor(cx),
								}
							}}
						},
					},
					core.Show{
						When: func() bool { return item().Unread },
						Then: func(*core.Scope) core.Node {
							return core.View{StyleFunc: func() core.Style {
								return core.Style{
									Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 3,
									Margin: core.Edges{Top: 7}, Background: cx.Palette().Accent,
								}
							}}
						},
					},
				),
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
							MaxLines: 1,
							StyleFunc: func() core.Style {
								return core.Style{
									FontSize: 12.5, LineHeight: 18, Color: cx.Palette().TextMuted,
									FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
								}
							},
						}
					},
				},
				kit.RowView(core.Style{Gap: 8, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 3}},
					core.Text{
						ContentFunc: func() string { return kit.RowMeta(item()) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{
								FontSize: 11.5, LineHeight: 16, Color: colors.Faint(),
								FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
							}
						},
					},
					core.View{Style: core.Style{FlexGrow: 1}},
					core.Text{
						ContentFunc: func() string { return kit.FmtWhen(item().SavedAt) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{FontSize: 11.5, LineHeight: 16, Color: colors.Faint()}
						},
					},
				),
			),
			desktopThumb(cx, item),
		},
	}
}

func desktopThumb(cx *core.Scope, item func() model.Item) core.Node {
	return core.Dynamic(func(cx2 *core.Scope) core.Node {
		it := item()
		src, video, ok := kit.InlinePreview(it)
		if !ok || video {
			return nil
		}
		return core.View{
			TestID: "listThumb",
			Style: core.Style{
				Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 8, Overflow: core.Hidden,
				FlexShrink: core.NoShrink, Margin: core.Edges{Top: 1},
				Background: cx2.Palette().Surface,
			},
			Children: []core.Node{
				ui.Image{
					Source: core.Src(src), Label: it.Title,
					Placeholder: kit.SourceGlyphTile(cx2, it.Source, 24),
					Style:       core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				},
			},
		}
	})
}

func itemRow(cx *core.Scope, p Props, row core.ListRow, animated *core.AnimatedStyle) core.Node {
	colors := ui.ColorsOf(cx)
	item := func() model.Item {
		list := p.Filtered()
		i := row.Index()
		if i < 0 || i >= len(list) {
			return model.Item{}
		}
		return list[i]
	}
	return core.View{
		TestID: "listRow",
		OnPress: func(core.PressEvent) {
			list := p.Filtered()
			i := row.Index()
			if i >= 0 && i < len(list) {
				p.SelectKey(list[i].Key())
			}
		},
		Style: core.Style{
			Direction: core.Row, Gap: 10, AlignItems: core.AlignStart,
			Width:   core.Pct(100),
			Padding: core.Symmetric(12, 10), CornerRadius: 10,
			Animated: animated,
		},
		StyleFunc: func() core.Style {
			st := core.Style{
				Hover:       &core.Style{Background: cx.Palette().SurfaceHover},
				Active:      &core.Style{Background: cx.Palette().SurfacePressed},
				Borders:     core.Edges{Bottom: 1},
				BorderColor: cx.Palette().Border,
			}
			if p.SelectedKey() == item().Key() {
				st.Background = cx.Palette().Selection
			}
			return st
		},
		Children: []core.Node{
			kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 4},
				kit.RowView(core.Style{Gap: 8, AlignItems: core.AlignStart},
					core.Text{
						ContentFunc: func() string { return item().Title },
						MaxLines:    2,
						StyleFunc: func() core.Style {
							weight := core.FontWeightNormal
							if item().Unread {
								weight = core.FontWeightSemibold
							}
							return core.Style{
								FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
								FontSize: 15, LineHeight: 21, FontWeight: weight, Color: cx.Palette().Text,
							}
						},
					},
					core.Show{
						When: func() bool { return item().Starred },
						Then: func(*core.Scope) core.Node {
							return core.Icon{
								SVG: kit.FilledStar(),
								Style: core.Style{
									Width: core.Pt(13), Height: core.Pt(13),
									Margin: core.Edges{Top: 4}, Color: uikit.StarColor(cx),
								},
							}
						},
					},
					core.Show{
						When: func() bool { return item().Unread },
						Then: func(*core.Scope) core.Node {
							return core.View{Style: core.Style{
								Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4,
								Margin: core.Edges{Top: 7}, Background: cx.Palette().Accent,
							}}
						},
					},
				),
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
							MaxLines: 1,
							StyleFunc: func() core.Style {
								return core.Style{
									FontSize: 13, LineHeight: 18, Color: cx.Palette().TextMuted,
									FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
								}
							},
						}
					},
				},
				kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
					core.Text{
						ContentFunc: func() string { return kit.RowMeta(item()) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{
								FontSize: 11.5, Color: colors.Muted(),
								FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
							}
						},
					},
					core.View{StyleFunc: func() core.Style {
						return core.Style{Width: core.Pt(2), Height: core.Pt(2), CornerRadius: 1, Background: ui.ColorsOf(cx).Faint()}
					}},
					core.View{Style: core.Style{FlexGrow: 1}},
					kit.Txtf(cx, func() string { return kit.FmtWhen(item().SavedAt) }, 11.5, core.FontWeightNormal, colors.Faint),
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
