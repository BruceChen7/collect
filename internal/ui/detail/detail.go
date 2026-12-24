package detail

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	"collect/internal/ui/kit"
	uikit "collect/internal/ui/theme"
)

type Props struct {
	Selected       func() *model.Item
	Compact        bool
	OnBack         func()
	OnOpenOriginal func()
	OnToggleStar   func()
	OnDelete       func()
	OnCopyLink     func()
	// CanLoadOriginal reports whether the item has a larger original on its
	// source that can be fetched; OriginalBusy and OriginalMessage are keyed
	// to the selected item.
	CanLoadOriginal func(model.Item) bool
	OriginalBusy    func(model.Item) bool
	OriginalMessage func(model.Item) string
	OnLoadOriginal  func()
}

func hasOriginalLink(it *model.Item) bool {
	return it != nil && it.URL != ""
}

func View(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	sel := p.Selected

	openOriginal := func() core.Node {
		return ui.Button{
			Text:     "打开原文",
			Variant:  ui.ButtonPrimary,
			Icon:     lucide.ExternalLink,
			Disabled: func() bool { return !hasOriginalLink(sel()) },
			OnPress:  p.OnOpenOriginal,
			TestID:   "openOriginal",
		}
	}
	copyLink := func() core.Node {
		return ui.Button{
			Variant: ui.ButtonGhost, Icon: lucide.Copy,
			Label:    "复制链接",
			Disabled: func() bool { return !hasOriginalLink(sel()) },
			OnPress:  p.OnCopyLink,
		}
	}
	starLabel := func() string {
		if it := sel(); it != nil && it.Starred {
			return "取消星标"
		}
		return "星标"
	}
	linkAction := func(node func() core.Node) core.Node {
		return core.Show{
			When: func() bool { return hasOriginalLink(sel()) },
			Then: func(*core.Scope) core.Node { return node() },
		}
	}
	var toolbar []core.Node
	if p.Compact {
		toolbar = []core.Node{
			ui.IconButton{Icon: lucide.ChevronLeft, Label: "返回", OnPress: p.OnBack},
			linkAction(openOriginal),
			core.View{Style: core.Style{FlexGrow: 1}},
			ui.IconButton{
				Icon: func() *core.SVG {
					if it := sel(); it != nil && it.Starred {
						return kit.FilledStar()
					}
					return lucide.Star()
				}, LabelFunc: starLabel, TestID: "starToggle",
				Selected: func() bool { it := sel(); return it != nil && it.Starred },
				Tint: func() core.Color {
					if it := sel(); it != nil && it.Starred {
						return uikit.StarColor(cx)
					}
					return colors.Text()
				},
				OnPress: p.OnToggleStar,
			},
			ui.IconButton{
				Icon: lucide.Trash, Label: "删除", TestID: "deleteItem",
				OnPress: p.OnDelete,
			},
			linkAction(copyLink),
		}
	} else {
		toolbar = []core.Node{
			linkAction(func() core.Node { return primaryOpenButton(cx, p) }),
			ui.Button{
				Variant: ui.ButtonOutline,
				Icon: func() *core.SVG {
					if it := sel(); it != nil && it.Starred {
						return kit.FilledStar()
					}
					return lucide.Star()
				},
				TextFunc: func() string {
					if it := sel(); it != nil && it.Starred {
						return "已星标"
					}
					return "星标"
				},
				Tint: func() core.Color {
					if it := sel(); it != nil && it.Starred {
						return uikit.StarColor(cx)
					}
					return colors.Text()
				},
				OnPress:   p.OnToggleStar,
				TestID:    "starToggle",
				LabelFunc: starLabel,
				Style:     core.Style{CornerRadius: 9, Height: core.Pt(30)},
			},
			ui.Button{
				Variant:  ui.ButtonOutline,
				Icon:     lucide.Trash,
				Label:    "删除",
				TestID:   "deleteItem",
				Side:     30,
				IconSize: 14,
				Tint:     func() core.Color { return colors.Muted() },
				Style:    core.Style{CornerRadius: 9},
				OnPress:  p.OnDelete,
			},
			core.View{Style: core.Style{FlexGrow: 1}},
		}
	}

	rootStyle := kit.FillStyle
	if p.Compact {
		rootStyle.PaddingEnv = core.EnvAll(core.EnvSafeArea)
	}
	return core.View{
		Style: rootStyle,
		StyleFunc: func() core.Style {
			return core.Style{Background: cx.Palette().Background}
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return sel() == nil },
				Then: func(*core.Scope) core.Node {
					return kit.Col(core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(40), Gap: 8},
						core.Icon{SVG: lucide.Inbox(), StyleFunc: func() core.Style {
							return core.Style{Width: core.Pt(36), Height: core.Pt(36), Color: ui.ColorsOf(cx).Faint()}
						}},
						kit.Txt(cx, "还没有选中条目", 16, core.FontWeightSemibold, colors.Text),
						kit.Txt(cx, "从左侧列表选择一条收藏开始阅读。", 13, core.FontWeightNormal, colors.Muted),
					)
				},
				Else: func(*core.Scope) core.Node {
					toolbarStyle := core.Style{Padding: core.Symmetric(10, 16), Gap: 8, AlignItems: core.AlignCenter}
					if !p.Compact {
						toolbarStyle = core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter}
					}
					return kit.Col(core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
						kit.RowView(toolbarStyle, toolbar...),
						core.View{StyleFunc: func() core.Style {
							return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
						}},
						core.Show{
							When: func() bool {
								it := sel()
								return it != nil && cx.Env().HasWebView() && richBodyHTML(it) != ""
							},
							Then: func(*core.Scope) core.Node { return richDetail(cx, p) },
							Else: func(*core.Scope) core.Node {
								return core.Scroll{
									Style: kit.FillStyle,
									Children: []core.Node{
										detailBody(cx, p),
									},
								}
							},
						},
					)
				},
			},
		},
	}
}

func mediaPreview(cx *core.Scope, p Props, sel func() *model.Item) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		it := sel()
		if it == nil {
			return nil
		}
		src, video, ok := kit.InlinePreview(*it)
		if !ok {
			return nil
		}
		if video {
			return core.Video{
				Source: src, TestID: "itemVideo",
				Style: core.Style{Width: core.Pct(100), Height: core.Pt(240)},
			}
		}
		var ratio float32
		if it.Source == model.SourceYouTube {
			ratio = 16.0 / 9.0
		} else if m := it.Media[0]; m.Width > 0 && m.Height > 0 {
			ratio = float32(m.Width) / float32(m.Height)
		}
		img := ui.Image{
			Source: core.Src(src), TestID: "itemImage", Label: it.Title, AspectRatio: ratio,
			Style: core.Style{Width: core.Pct(100)},
		}
		if !p.Compact {
			img.Placeholder = kit.SourceGlyphTile(cx, it.Source, 36)
			if it.Source != model.SourceYouTube {
				img.Style = core.Style{Width: core.Pct(100), MaxHeight: core.Pt(200)}
			}
		}
		if it.Source == model.SourceYouTube {
			return core.View{
				TestID:   "youtubeCoverLink",
				Role:     core.RoleButton,
				Label:    "在 YouTube 打开",
				OnPress:  func(core.PressEvent) { p.OnOpenOriginal() },
				Style:    core.Style{CornerRadius: 10, Overflow: core.Hidden},
				Children: []core.Node{img},
			}
		}
		if it.Source == model.SourceTelegram && p.CanLoadOriginal != nil {
			busy := p.OriginalBusy != nil && p.OriginalBusy(*it)
			if p.CanLoadOriginal(*it) || busy {
				nodes := []core.Node{
					img,
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
						Children: []core.Node{
							ui.Button{
								Text:      "加载原图",
								Variant:   ui.ButtonSecondary,
								Icon:      lucide.Download,
								TestID:    "loadOriginal",
								Busy:      func() bool { return busy },
								BusyLabel: "正在加载原图…",
								Disabled:  func() bool { return busy },
								OnPress:   p.OnLoadOriginal,
							},
						},
					},
				}
				if msg := p.OriginalMessage(*it); msg != "" {
					nodes = append(nodes, kit.Txt(cx, msg, 12, core.FontWeightNormal, ui.ColorsOf(cx).Muted))
				}
				return kit.Col(core.Style{Gap: 8}, nodes...)
			}
		}
		return img
	})
}

func detailHeader(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	sel := p.Selected
	titleSize, titleLine := core.Points(24), core.Points(32)
	if !p.Compact {
		titleSize, titleLine = 26, 34
	}
	title := core.Text{
		ContentFunc: func() string {
			if it := sel(); it != nil {
				return it.Title
			}
			return ""
		},
		StyleFunc: func() core.Style {
			return core.Style{FontSize: titleSize, LineHeight: titleLine, FontWeight: core.FontWeightBold, Color: cx.Palette().Text}
		},
	}
	if !p.Compact {
		return kit.Col(core.Style{Gap: 10}, title, desktopMeta(cx, p))
	}
	return kit.Col(core.Style{Gap: 10}, title, kit.Txtf(cx, func() string {
		it := sel()
		if it == nil {
			return ""
		}
		parts := []string{}
		if it.Author != "" && strings.TrimSpace(it.Author) != strings.TrimSpace(it.Title) {
			parts = append(parts, it.Author)
		}
		if d := it.Domain(); d != "" {
			parts = append(parts, d)
		}
		parts = append(parts, "收藏于 "+kit.FmtFull(it.SavedAt))
		return strings.Join(parts, " · ")
	}, 12.5, core.FontWeightNormal, colors.Muted))
}

func desktopMeta(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	sel := p.Selected
	author := func() string {
		it := sel()
		if it == nil || it.Author == "" || strings.TrimSpace(it.Author) == strings.TrimSpace(it.Title) {
			return ""
		}
		return it.Author
	}
	domain := func() string {
		if it := sel(); it != nil {
			return it.Domain()
		}
		return ""
	}
	sep := func(*core.Scope) core.Node {
		return kit.Txt(cx, "·", 12.5, core.FontWeightNormal, colors.Muted)
	}
	return kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
		core.Show{When: func() bool { return author() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: author, MaxLines: 1, StyleFunc: func() core.Style {
				return core.Style{FontSize: 12.5, LineHeight: 18, Color: colors.Muted()}
			}}
		}},
		core.Show{When: func() bool { return author() != "" }, Then: sep},
		core.Show{When: func() bool { return domain() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: domain, MaxLines: 1, StyleFunc: func() core.Style {
				return core.Style{FontSize: 12.5, LineHeight: 18, Color: cx.Palette().Accent}
			}}
		}},
		core.Show{When: func() bool { return domain() != "" }, Then: sep},
		core.Text{
			ContentFunc: func() string {
				if it := sel(); it != nil {
					return "收藏于 " + kit.FmtFull(it.SavedAt)
				}
				return ""
			},
			MaxLines: 1,
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 12.5, LineHeight: 18, Color: colors.Muted()}
			},
		},
	)
}

func richDetail(cx *core.Scope, p Props) core.Node {
	sel := p.Selected
	padding := core.Symmetric(16, 30)
	if !p.Compact {
		padding = core.Symmetric(24, 34)
	}
	return kit.Col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinHeight: core.Pt(0)},
		kit.Col(core.Style{Padding: padding}, detailHeader(cx, p)),
		core.WebView{
			TestID: "articleWebView",
			LabelFunc: func() string {
				if it := sel(); it != nil {
					return it.Title
				}
				return ""
			},
			Style:              kit.FillStyle,
			InjectedJavaScript: articleLinkScript,
			SourceFunc: func() core.WebSource {
				it := sel()
				if it == nil {
					return core.WebHTML("", "")
				}
				return core.WebHTML(buildRichDocument(it, richBodyHTML(it), cx.Palette(), p.Compact), it.URL)
			},
			OnMessage: func(msg string) {
				raw, ok := strings.CutPrefix(msg, "collect-link:")
				if !ok {
					return
				}
				openArticleLink(cx, raw)
			},
			OnOpenWindow: func(req core.WebWindowRequest) {
				openArticleLink(cx, req.URL)
			},
		},
	)
}

func openArticleLink(cx *core.Scope, raw string) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "mailto:") {
		cx.OpenURL(raw, func(bool) {})
	}
}

func detailBody(cx *core.Scope, p Props) core.Node {
	colors := ui.ColorsOf(cx)
	sel := p.Selected
	paragraphs := func() []string {
		it := sel()
		if it == nil || strings.TrimSpace(it.Body) == "" {
			return nil
		}
		return kit.DetailParagraphs(it.Title, it.URL, it.Body)
	}

	isYouTube := func() bool {
		it := sel()
		return it != nil && it.Source == model.SourceYouTube
	}
	paragraphNodes := func() core.Node {
		fontSize, lineHeight := core.Points(15), core.Points(24)
		if !p.Compact {
			fontSize, lineHeight = 15.5, 27
		}
		return core.Each(paragraphs, func(s string) string { return s }, func(cx2 *core.Scope, item func() string, index func() int) core.Node {
			return core.Text{
				ContentFunc: func() string { return item() },
				Selectable:  core.SelectableOn,
				StyleFunc: func() core.Style {
					return core.Style{FontSize: fontSize, LineHeight: lineHeight, Color: cx.Palette().Text}
				},
			}
		})
	}
	emptyNotice := core.Show{
		When: func() bool { return len(paragraphs()) == 0 && hasOriginalLink(sel()) },
		Then: func(*core.Scope) core.Node {
			return kit.Txt(cx, "这条来源没有提供正文摘要。点「打开原文」阅读全文。", 14, core.FontWeightNormal, colors.Muted)
		},
	}
	tags := core.Show{
		When: func() bool { it := sel(); return it != nil && len(it.Tags) > 0 },
		Then: func(*core.Scope) core.Node {
			return kit.RowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
				core.Each(
					func() []string {
						it := sel()
						if it == nil {
							return nil
						}
						return it.Tags
					},
					func(s string) string { return s },
					func(cx2 *core.Scope, item func() string, index func() int) core.Node {
						return ui.Badge{TextFunc: func() string { return "#" + item() }}
					}))
		},
	}

	mediaSummary := func() core.Node {
		return core.Show{
			When: func() bool {
				it := sel()
				if it == nil || len(it.Media) == 0 {
					return false
				}
				if p.Compact {
					return true
				}
				_, _, ok := kit.InlinePreview(*it)
				return !ok || it.Source == model.SourceTelegram || it.Source == model.SourceYouTube
			},
			Then: func(*core.Scope) core.Node {
				return core.View{
					StyleFunc: func() core.Style {
						return core.Style{
							Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
							Padding: core.All(14), CornerRadius: 12,
							Background: cx.Palette().Surface,
						}
					},
					Children: []core.Node{
						core.Icon{SVGFunc: func() *core.SVG {
							it := sel()
							if it == nil {
								return lucide.FileText()
							}
							return kit.IconForKind(it.Kind)()
						}, Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: cx.Palette().TextMuted}},
						kit.Col(core.Style{Gap: 2},
							kit.Txtf(cx, func() string {
								it := sel()
								if it == nil || len(it.Media) == 0 {
									return ""
								}
								return kit.MediaMetaLabel(*it)
							}, 13, core.FontWeightSemibold, colors.Text),
							kit.Txtf(cx, func() string {
								it := sel()
								if it == nil || len(it.Media) == 0 {
									return ""
								}
								return kit.MediaSummaryHint(*it)
							}, 12, core.FontWeightNormal, colors.Muted),
						),
					},
				}
			},
		}
	}

	if !p.Compact {
		return kit.Col(core.Style{Padding: core.Symmetric(24, 34), Gap: 16, MaxWidth: core.Pt(700)},
			detailHeader(cx, p),
			mediaPreview(cx, p, sel),
			paragraphNodes(),
			emptyNotice,
			mediaSummary(),
			tags,
		)
	}

	nodes := []core.Node{
		detailHeader(cx, p),
		core.Show{
			When: isYouTube,
			Then: func(*core.Scope) core.Node { return mediaPreview(cx, p, sel) },
		},
		paragraphNodes(),
		emptyNotice,
		core.Show{
			When: func() bool { return !isYouTube() },
			Then: func(*core.Scope) core.Node { return mediaPreview(cx, p, sel) },
		},
		mediaSummary(),
		// original link card
		core.Show{
			When: func() bool { it := sel(); return it != nil && it.URL != "" },
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID:  "originalLinkCard",
					OnPress: func(core.PressEvent) { p.OnOpenOriginal() },
					StyleFunc: func() core.Style {
						return core.Style{
							Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
							Padding: core.All(14), CornerRadius: 12,
							BorderWidth: 1, BorderColor: cx.Palette().Border,
							Hover: &core.Style{BorderColor: cx.Palette().Accent},
						}
					},
					Children: []core.Node{
						core.View{
							StyleFunc: func() core.Style {
								return core.Style{
									Width: core.Pt(38), Height: core.Pt(38), CornerRadius: 9,
									AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
									Background: cx.Palette().Surface,
								}
							},
							Children: []core.Node{
								kit.Txtf(cx, func() string {
									it := sel()
									if it == nil || it.Domain() == "" {
										return "?"
									}
									return kit.DomainInitial(it.Domain())
								}, 14, core.FontWeightBold, colors.Muted),
							},
						},
						kit.Col(core.Style{Gap: 1, FlexGrow: 1, MinWidth: core.Pt(0)},
							core.Text{
								ContentFunc: func() string {
									if it := sel(); it != nil {
										return it.URL
									}
									return ""
								},
								MaxLines: 1,
								StyleFunc: func() core.Style {
									return core.Style{FontSize: 13, Color: cx.Palette().Accent}
								},
							},
							kit.Txtf(cx, func() string {
								it := sel()
								if it == nil {
									return ""
								}
								return it.Domain() + " · 在浏览器中打开原文"
							}, 11.5, core.FontWeightNormal, colors.Muted),
						),
						core.Icon{SVG: lucide.ExternalLink(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: cx.Palette().TextMuted}},
					},
				}
			},
		},
		tags,
		// provenance
		core.View{StyleFunc: func() core.Style {
			return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
		}},
		kit.Col(core.Style{Gap: 4},
			provRow(cx, "来源", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return it.Source.Label() + " · " + it.Container
			}),
			provRow(cx, "外部 ID", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return it.ExternalID
			}),
			provRow(cx, "收藏时间（来源侧）", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return kit.FmtFull(it.SavedAt)
			}),
			provRow(cx, "同步时间（本机）", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return kit.FmtFull(it.SyncedAt)
			}),
			provRow(cx, "本地状态", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				s := "已读"
				if it.Unread {
					s = "未读"
				}
				if it.Starred {
					s += " · 已星标"
				}
				return s
			}),
		),
		core.View{Style: core.Style{Height: core.Pt(24)}},
	}
	return kit.Col(core.Style{Padding: core.Symmetric(22, 30), Gap: 14}, nodes...)
}

func provRow(cx *core.Scope, label string, value func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return kit.RowView(core.Style{Gap: 10},
		core.View{Style: core.Style{Width: core.Pt(120), FlexShrink: core.NoShrink},
			Children: []core.Node{kit.Txt(cx, label, 12, core.FontWeightSemibold, colors.Muted)}},
		kit.Txtf(cx, value, 12.5, core.FontWeightNormal, colors.Text),
	)
}

func primaryOpenButton(cx *core.Scope, p Props) core.Node {
	sel := p.Selected
	disabled := func() bool { return !hasOriginalLink(sel()) }
	return core.View{
		TestID:   "openOriginal",
		Role:     core.RoleButton,
		Label:    "打开原文",
		Disabled: disabled,
		OnPress: func(core.PressEvent) {
			if !disabled() {
				p.OnOpenOriginal()
			}
		},
		StyleFunc: func() core.Style {
			pal := cx.Palette()
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 7,
				Height: core.Pt(30), Padding: core.Symmetric(0, 13), CornerRadius: 9,
				BorderWidth: 1, BorderColor: uikit.ActionBorder(cx),
				Background:   pal.Accent,
				Gradients:    uikit.ActionGradient(cx),
				Shadows:      uikit.ActionShadows(cx),
				Hover:        &core.Style{Gradients: uikit.ActionHoverGradient(cx)},
				Active:       &core.Style{Background: pal.AccentPressed},
				Disabled:     &core.Style{Opacity: core.Alpha(0.4)},
				FocusVisible: ui.FocusRing(cx, 2),
			}
		},
		Children: []core.Node{
			core.Icon{SVG: lucide.ExternalLink(), StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: cx.Palette().AccentText}
			}},
			kit.Txt(cx, "打开原文", 13, core.FontWeightSemibold, func() core.Color { return cx.Palette().AccentText }),
		},
	}
}
