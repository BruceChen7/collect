package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
)

func (a *app) detailView(cx *core.Scope, compact bool) core.Node {
	colors := ui.ColorsOf(cx)
	sel := func() *model.Item { return a.selected.Get() }

	toolbar := []core.Node{}
	if compact {
		toolbar = append(toolbar, ui.Button{
			Text: "返回", Variant: ui.ButtonGhost, Icon: lucide.ChevronLeft,
			OnPress: func() { a.detailOpen.Set(false) },
		})
	}
	toolbar = append(toolbar,
		ui.Button{
			Text:     "打开原文",
			Variant:  ui.ButtonPrimary,
			Icon:     lucide.ExternalLink,
			Disabled: func() bool { it := sel(); return it == nil || it.URL == "" },
			OnPress:  a.openOriginal,
			TestID:   "openOriginal",
		},
		ui.Button{
			Variant: ui.ButtonSecondary,
			Icon:    lucide.Star,
			TextFunc: func() string {
				if it := sel(); it != nil && it.Starred {
					return "已星标"
				}
				return "星标"
			},
			OnPress: a.toggleStar,
			TestID:  "starToggle",
			LabelFunc: func() string {
				if it := sel(); it != nil && it.Starred {
					return "取消星标"
				}
				return "星标"
			},
		},
		ui.Button{
			Variant: ui.ButtonSecondary,
			Icon:    lucide.Archive,
			TextFunc: func() string {
				if it := sel(); it != nil && it.Archived() {
					return "取消归档"
				}
				return "归档"
			},
			OnPress: a.toggleArchive,
		},
		core.View{Style: core.Style{FlexGrow: 1}},
		ui.Button{
			Variant: ui.ButtonGhost, Icon: lucide.Copy,
			Label:    "复制链接",
			Disabled: func() bool { it := sel(); return it == nil || it.URL == "" },
			OnPress:  a.copySelectedLink,
		},
	)

	return core.View{
		Style: fillStyle,
		StyleFunc: func() core.Style {
			return core.Style{Background: cx.Palette().Background}
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return sel() == nil },
				Then: func(*core.Scope) core.Node {
					return col(core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(40), Gap: 8},
						core.Icon{SVG: lucide.Inbox(), StyleFunc: func() core.Style {
							return core.Style{Width: core.Pt(36), Height: core.Pt(36), Color: ui.ColorsOf(cx).Faint()}
						}},
						txt(cx, "还没有选中条目", 16, core.FontWeightSemibold, colors.Text),
						txt(cx, "从左侧列表选择一条收藏开始阅读。", 13, core.FontWeightNormal, colors.Muted),
					)
				},
				Else: func(*core.Scope) core.Node {
					return col(core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
						rowView(core.Style{Padding: core.Symmetric(8, 12), Gap: 8, AlignItems: core.AlignCenter}, toolbar...),
						core.View{StyleFunc: func() core.Style {
							return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
						}},
						core.Scroll{
							Style: fillStyle,
							Children: []core.Node{
								a.detailBody(cx),
							},
						},
					)
				},
			},
		},
	}
}

func inlinePreview(it model.Item) (src string, video bool, ok bool) {
	if len(it.Media) == 0 {
		return "", false, false
	}
	m := it.Media[0]
	if m.LocalPath != "" {
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(m.LocalPath)}).String(), false, true
	}
	if !strings.HasPrefix(m.URL, "http://") && !strings.HasPrefix(m.URL, "https://") {
		return "", false, false
	}
	return m.URL, strings.HasPrefix(m.MIME, "video/"), true
}

func mediaMetaLabel(it model.Item) string {
	if len(it.Media) == 0 {
		return kindLabel(it.Kind)
	}
	m := it.Media[0]
	s := kindLabel(it.Kind)
	if m.MIME != "" {
		s += " · " + m.MIME
	}
	if m.Width > 0 && m.Height > 0 {
		s += fmt.Sprintf(" · %d×%d", m.Width, m.Height)
	}
	return s
}

func mediaSummaryHint(it model.Item) string {
	if _, _, ok := inlinePreview(it); ok {
		if it.Kind == model.KindLink {
			return "上方为链接预览图。"
		}
		return "上方为内联预览（Telegram 缩略图自动下载，原图按需）。"
	}
	if it.Source == model.SourceTelegram {
		if it.Kind == model.KindImage || it.Kind == model.KindVideo {
			return "缩略图在打开时自动下载（需已登录 Telegram；原图按需）。"
		}
		if it.Kind == model.KindLink && len(it.Media) > 0 && strings.HasPrefix(it.Media[0].MIME, "image/") {
			return "缩略图在打开时自动下载（需已登录 Telegram；原图按需）。"
		}
	}
	return "该媒体暂无内联预览。"
}

func detailParagraphs(title, rawURL, body string) []string {
	parts := strings.Split(body, "\n\n")
	out := make([]string, 0, len(parts))
	title = strings.TrimSpace(title)
	rawURL = strings.TrimSpace(rawURL)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == title || (rawURL != "" && p == rawURL) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (a *app) mediaPreview(cx *core.Scope, sel func() *model.Item) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		it := sel()
		if it == nil {
			return nil
		}
		src, video, ok := inlinePreview(*it)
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
		if m := it.Media[0]; m.Width > 0 && m.Height > 0 {
			ratio = float32(m.Width) / float32(m.Height)
		}
		return ui.Image{
			Source: core.Src(src), TestID: "itemImage", Label: it.Title, AspectRatio: ratio,
			Style: core.Style{Width: core.Pct(100)},
		}
	})
}

func (a *app) detailBody(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	sel := func() *model.Item { return a.selected.Get() }
	paragraphs := func() []string {
		it := sel()
		if it == nil || strings.TrimSpace(it.Body) == "" {
			return nil
		}
		return detailParagraphs(it.Title, it.URL, it.Body)
	}

	return col(core.Style{Padding: core.Symmetric(22, 30), Gap: 14},
		rowView(core.Style{Gap: 8, AlignItems: core.AlignCenter},
			core.Show{
				When: func() bool { return sel() != nil },
				Then: func(*core.Scope) core.Node { return sourceTile(cx, sel().Source, 22) },
			},
			txtf(cx, func() string {
				it := sel()
				if it == nil {
					return ""
				}
				s := it.Source.Label()
				if it.Container != "" {
					s += " · " + it.Container
				}
				return s
			}, 13, core.FontWeightSemibold, colors.Text),
			ui.Badge{
				TextFunc: func() string {
					if it := sel(); it != nil {
						return kindLabel(it.Kind)
					}
					return ""
				},
			},
			core.Show{
				When: func() bool { it := sel(); return it != nil && it.Unread },
				Then: func(*core.Scope) core.Node { return ui.Badge{Text: "未读", Variant: ui.BadgeAccent} },
			},
		),
		core.Text{
			ContentFunc: func() string {
				if it := sel(); it != nil {
					return it.Title
				}
				return ""
			},
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 24, LineHeight: 32, FontWeight: core.FontWeightBold, Color: cx.Palette().Text}
			},
		},
		txtf(cx, func() string {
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
			parts = append(parts, "收藏于 "+fmtFull(it.SavedAt))
			return strings.Join(parts, " · ")
		}, 12.5, core.FontWeightNormal, colors.Muted),

		core.Each(paragraphs, func(s string) string { return s }, func(cx2 *core.Scope, item func() string, index func() int) core.Node {
			return core.Text{
				ContentFunc: func() string { return item() },
				Selectable:  core.SelectableOn,
				StyleFunc: func() core.Style {
					return core.Style{FontSize: 15, LineHeight: 24, Color: cx.Palette().Text}
				},
			}
		}),
		core.Show{
			When: func() bool { return len(paragraphs()) == 0 },
			Then: func(*core.Scope) core.Node {
				return txt(cx, "这条来源没有提供正文摘要。点「打开原文」阅读全文。", 14, core.FontWeightNormal, colors.Muted)
			},
		},

		a.mediaPreview(cx, sel),

		// media summary (thumbnail-first policy: local file arrives only after download)
		core.Show{
			When: func() bool { it := sel(); return it != nil && len(it.Media) > 0 },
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
							return iconForKind(it.Kind)()
						}, Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: cx.Palette().TextMuted}},
						col(core.Style{Gap: 2},
							txtf(cx, func() string {
								it := sel()
								if it == nil || len(it.Media) == 0 {
									return ""
								}
								return mediaMetaLabel(*it)
							}, 13, core.FontWeightSemibold, colors.Text),
							txtf(cx, func() string {
								it := sel()
								if it == nil || len(it.Media) == 0 {
									return ""
								}
								return mediaSummaryHint(*it)
							}, 12, core.FontWeightNormal, colors.Muted),
						),
					},
				}
			},
		},

		// original link card
		core.Show{
			When: func() bool { it := sel(); return it != nil && it.URL != "" },
			Then: func(*core.Scope) core.Node {
				return core.View{
					TestID:  "originalLinkCard",
					OnPress: func(core.PressEvent) { a.openOriginal() },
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
								txtf(cx, func() string {
									it := sel()
									if it == nil || it.Domain() == "" {
										return "?"
									}
									return domainInitial(it.Domain())
								}, 14, core.FontWeightBold, colors.Muted),
							},
						},
						col(core.Style{Gap: 1, FlexGrow: 1, MinWidth: core.Pt(0)},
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
							txtf(cx, func() string {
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

		// tags
		core.Show{
			When: func() bool { it := sel(); return it != nil && len(it.Tags) > 0 },
			Then: func(*core.Scope) core.Node {
				return rowView(core.Style{Gap: 6, AlignItems: core.AlignCenter},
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
		},

		// provenance
		core.View{StyleFunc: func() core.Style {
			return core.Style{Height: core.Pt(1), Background: cx.Palette().Border}
		}},
		col(core.Style{Gap: 4},
			a.provRow(cx, "来源", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return it.Source.Label() + " · " + it.Container
			}),
			a.provRow(cx, "外部 ID", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return it.ExternalID
			}),
			a.provRow(cx, "收藏时间（来源侧）", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return fmtFull(it.SavedAt)
			}),
			a.provRow(cx, "同步时间（本机）", func() string {
				it := sel()
				if it == nil {
					return ""
				}
				return fmtFull(it.SyncedAt)
			}),
			a.provRow(cx, "本地状态", func() string {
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
				if it.Archived() {
					s += " · 已归档"
				}
				return s
			}),
		),
		core.View{Style: core.Style{Height: core.Pt(24)}},
	)
}

func (a *app) provRow(cx *core.Scope, label string, value func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return rowView(core.Style{Gap: 10},
		core.View{Style: core.Style{Width: core.Pt(120), FlexShrink: core.NoShrink},
			Children: []core.Node{txt(cx, label, 12, core.FontWeightSemibold, colors.Muted)}},
		txtf(cx, value, 12.5, core.FontWeightNormal, colors.Text),
	)
}
