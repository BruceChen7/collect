package settings

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const rssDesc = "本地轮询订阅源；仅提供摘要的条目会自动抓取原文并抽取全文。"

func rssBody(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)

	feeds := func() []FeedRow { return p.RSS.Feeds() }

	headChildren := []core.Node{
		sectionLabel(cx, "订阅源"),
		ui.Badge{TextFunc: func() string { return rssCountText(pg) }},
		spacer(),
	}
	if !pg.compact {
		headChildren = append(headChildren, rssOPMLButtons(cx, pg)...)
	}
	feedHead := sectionRow(headChildren...)

	empty := core.Show{
		When: func() bool { return len(feeds()) == 0 },
		Then: func(cx *core.Scope) core.Node {
			return col(core.Style{AlignItems: core.AlignCenter, Gap: 3, Padding: core.Symmetric(18, 12)},
				core.View{Style: core.Style{Margin: core.Edges{Bottom: 4}}, Children: []core.Node{iconTile(cx, lucide.Rss, 34)}},
				pg.text("还没有订阅", 13, core.FontWeightSemibold, colors.Text),
				helperLine(cx, "粘贴 feed URL 添加，或导入 OPML 文件。", pg.compact),
			)
		},
	}

	rows := core.Each(feeds,
		func(f FeedRow) string { return f.URL },
		func(cx2 *core.Scope, item func() FeedRow, index func() int) core.Node {
			idx := core.Untracked(cx2, index)
			return rssFeedRow(cx2, pg, item, index, idx)
		},
	)

	addRow := rssAddRow(cx, pg)
	feedCard := pg.flushCard(
		empty,
		core.Show{When: func() bool { return len(feeds()) > 0 }, Then: func(*core.Scope) core.Node { return rows }},
		addRow,
	)

	feedMsg := inlineFeedback(cx, p.RSS.FeedMessage, "rssFeedMsg")
	failureHelper := helperLine(cx, "连续拉取失败会显示次数；成功拉取一次后计数清零。", pg.compact)
	feedSection := col(core.Style{Gap: 8}, feedHead, feedCard, feedMsg, failureHelper)
	if pg.compact {
		feedSection = col(core.Style{Gap: 8}, feedHead, feedCard, feedMsg, failureHelper, row(core.Style{Gap: 8}, rssOPMLButtons(cx, pg)...))
	}

	intervalHead := sectionRow(
		sectionLabel(cx, "定时轮询"),
		spacer(),
		ui.Badge{
			TextFunc: func() string { return rssIntervalLabel(p.RSS.IntervalSaved()) },
			VariantFunc: func() ui.BadgeVariant {
				if rssIntervalValue(p.RSS.IntervalSaved()) > 0 {
					return ui.BadgeAccent
				}
				return ui.BadgeNeutral
			},
		},
	)
	intervalCard := rssIntervalCard(cx, pg)

	return col(core.Style{Gap: 18},
		feedSection,
		col(core.Style{Gap: 8}, intervalHead, intervalCard, inlineFeedback(cx, p.RSS.IntervalMessage, "rssIntervalMsg")),
	)
}

func rssOPMLButtons(cx *core.Scope, pg page) []core.Node {
	p := pg.p
	importBtn := pg.button(ui.Button{
		Text: "导入 OPML", Variant: ui.ButtonGhost, Icon: lucide.Upload, TestID: "importOPML", OnPress: p.RSS.OnPickOPML,
	})
	exportBtn := pg.button(ui.Button{
		Text: "导出 OPML", Variant: ui.ButtonGhost, Icon: lucide.Download, TestID: "exportOPML", OnPress: p.RSS.OnExportOPML,
	})
	if pg.compact {
		importBtn.Variant, exportBtn.Variant = ui.ButtonSecondary, ui.ButtonSecondary
		importBtn.Flex, exportBtn.Flex = 1, 1
		importBtn.Style, exportBtn.Style = importBtn.Style.Merge(core.Style{Padding: core.Symmetric(0, 8)}), exportBtn.Style.Merge(core.Style{Padding: core.Symmetric(0, 8)})
		importBtn.TextStyle, exportBtn.TextStyle = importBtn.TextStyle.Merge(core.Style{FontSize: 13.5}), exportBtn.TextStyle.Merge(core.Style{FontSize: 13.5})
		return []core.Node{importBtn, exportBtn}
	}
	importBtn.Style = importBtn.Style.Merge(core.Style{Height: core.Pt(28), Padding: core.Symmetric(0, 9)})
	exportBtn.Style = exportBtn.Style.Merge(core.Style{Height: core.Pt(28), Padding: core.Symmetric(0, 9)})
	importBtn.TextStyle = importBtn.TextStyle.Merge(core.Style{FontSize: 12})
	exportBtn.TextStyle = exportBtn.TextStyle.Merge(core.Style{FontSize: 12})
	return []core.Node{importBtn, exportBtn}
}

type rssFeedState uint8

const (
	rssFeedHealthy rssFeedState = iota
	rssFeedFailingOnce
	rssFeedRepeatedFailure
)

func rssFeedStateOf(failures int) rssFeedState {
	switch {
	case failures <= 0:
		return rssFeedHealthy
	case failures == 1:
		return rssFeedFailingOnce
	default:
		return rssFeedRepeatedFailure
	}
}

func (s rssFeedState) failed() bool {
	return s != rssFeedHealthy
}

func (s rssFeedState) failureText(failures int) string {
	switch s {
	case rssFeedFailingOnce:
		return "更新失败 1 次，稍后重试"
	case rssFeedRepeatedFailure:
		return fmt.Sprintf("连续失败 %d 次", failures)
	default:
		return ""
	}
}

func rssFeedRow(cx *core.Scope, pg page, item func() FeedRow, index func() int, idx int) core.Node {
	colors := ui.ColorsOf(cx)
	tileSize := core.Points(32)
	if pg.compact {
		tileSize = 36
	}
	titleSize := core.Points(13)
	subSize := core.Points(11.5)
	statusSize := core.Points(12)
	if pg.compact {
		titleSize, subSize, statusSize = 14.5, 12.5, 12.5
	}
	titleFn := func() string {
		f := item()
		if strings.TrimSpace(f.Title) != "" {
			return f.Title
		}
		return f.URL
	}
	state := func() rssFeedState { return rssFeedStateOf(item().ConsecutiveFailures) }
	title := pg.textf(titleFn, titleSize, core.FontWeightSemibold, colors.Text)
	title.MaxLines = 1
	sub := core.Show{
		When: func() bool { return !state().failed() },
		Then: func(cx *core.Scope) core.Node {
			t := pg.textf(func() string { return item().URL }, subSize, core.FontWeightNormal, ui.ColorsOf(cx).Muted)
			t.MaxLines = 1
			return t
		},
		Else: func(cx *core.Scope) core.Node {
			c := ui.ColorsOf(cx)
			status := pg.textf(func() string { return state().failureText(item().ConsecutiveFailures) }, statusSize, core.FontWeightSemibold, c.Danger)
			status.MaxLines = 1
			status.Style.FlexShrink = core.Shrink(1)
			return row(core.Style{AlignItems: core.AlignCenter, Gap: 4},
				core.Icon{
					SVG:       lucide.TriangleAlert(),
					Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12), FlexShrink: core.NoShrink},
					StyleFunc: func() core.Style { return core.Style{Color: c.Danger()} },
				},
				status,
			)
		},
	}
	testID := fmt.Sprintf("deleteFeed-%d", idx)
	del := core.Show{
		When: func() bool { return state().failed() },
		Then: func(cx *core.Scope) core.Node {
			return pg.rssRemoveButton(cx, func() string { return "移除 " + titleFn() }, testID, func() { pg.p.RSS.OnDelete(item().URL) })
		},
		Else: func(*core.Scope) core.Node {
			return pg.iconButton(ui.IconButton{
				Icon: lucide.Trash, LabelFunc: func() string { return "删除 " + titleFn() },
				TestID:  testID,
				OnPress: func() { pg.p.RSS.OnDelete(item().URL) },
			})
		},
	}
	pad := core.Symmetric(8, 8)
	minH := core.Points(52)
	if pg.compact {
		pad, minH = core.Symmetric(10, 6), 60
	}
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			st := core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 11,
				MinHeight: core.Pt(minH), Padding: pad,
			}
			if index() > 0 {
				st.Borders, st.BorderColor = core.Edges{Top: 1}, c.Border()
			}
			return st
		},
		Children: []core.Node{
			letterTile(cx, feedInitial(item().Title, item().URL), tileSize),
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1}, title, sub),
			del,
		},
	}
}

func rssAddRow(cx *core.Scope, pg page) core.Node {
	p := pg.p
	onFocus, onBlur := pg.focusHandlers()

	urlInput := pg.input(ui.Input{
		TestID: "newFeedURL", Label: "feed URL", Placeholder: "https://example.com/feed.xml",
		Value: p.RSS.URLDraft, OnChange: p.RSS.SetURLDraft, OnFocus: onFocus, OnBlur: onBlur,
	})
	titleInput := pg.input(ui.Input{
		TestID: "newFeedTitle", Label: "订阅标题（可选）", Placeholder: "标题（可选）",
		Value: p.RSS.TitleDraft, OnChange: p.RSS.SetTitleDraft, OnFocus: onFocus, OnBlur: onBlur,
	})
	addBtn := pg.button(ui.Button{
		TextFunc: func() string {
			if pg.compact {
				return "添加订阅"
			}
			return "添加"
		}, Variant: ui.ButtonSecondary, Icon: lucide.Plus, TestID: "addFeedBtn",
		Disabled: func() bool { return strings.TrimSpace(p.RSS.URLDraft()) == "" },
		OnPress:  p.RSS.OnAdd,
	})

	var content core.Node
	if pg.compact {
		content = col(core.Style{Gap: 8}, urlInput, titleInput, addBtn)
	} else {
		urlInput.Style.FlexGrow, urlInput.Style.FlexBasis, urlInput.Style.MinWidth = 1, core.Pt(0), core.Pt(0)
		titleInput.Style.Width = core.Pt(142)
		titleInput.Style.FlexShrink = core.NoShrink
		content = row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, urlInput, titleInput, addBtn)
	}

	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				BorderColor: ui.ColorsOf(cx).Border(),
				Borders:     core.Edges{Top: 1},
				Padding:     core.Symmetric(8, 8),
			}
		},
		Children: []core.Node{content},
	}
}

func rssIntervalCard(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	onFocus, onBlur := pg.focusHandlers()

	input := pg.input(ui.Input{
		TestID: "rssInterval", Label: "轮询间隔（分钟）", Placeholder: "0", KeyboardType: core.KeyboardNumber,
		Value: p.RSS.IntervalDraft, OnChange: p.RSS.SetIntervalDraft, OnFocus: onFocus, OnBlur: onBlur,
	})
	save := pg.button(ui.Button{
		Text: "保存", Variant: ui.ButtonSecondary, TestID: "saveRSSInterval",
		Disabled: func() bool {
			return strings.TrimSpace(p.RSS.IntervalDraft()) == strings.TrimSpace(p.RSS.IntervalSaved())
		},
		OnPress: p.RSS.OnSaveInterval,
	})

	title := pg.text("轮询间隔", 13, core.FontWeightSemibold, colors.Text)
	desc := helperLine(cx, "到期后后台与下拉刷新自动分批（每次最多 50 个订阅，优先最久未同步的）；0 = 关闭。侧栏手动同步始终刷新全部。Android 后台受系统电池策略限制。", pg.compact)
	desc.Style.MaxWidth = core.Pt(310)

	if pg.compact {
		input.Style.Width, input.Style.FlexShrink = core.Pt(84), core.NoShrink
		input.Style.Padding = core.Symmetric(0, 10)
		input.Style.TextAlign = core.TextAlignEnd
		save.Flex = 1
		save.Style = save.Style.Merge(core.Style{Padding: core.Symmetric(0, 10)})
		return pg.card(core.Symmetric(12, 10), 10,
			col(core.Style{Gap: 4}, title, desc),
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8},
				input,
				pg.text("分钟", 13, core.FontWeightNormal, colors.Muted),
				save,
			),
		)
	}

	input.Style.Width = core.Pt(64)
	input.Style.Padding = core.Symmetric(0, 8)
	input.Style.TextAlign = core.TextAlignEnd
	input.Style.FlexShrink = core.NoShrink
	left := col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 3}, title, desc)
	right := row(core.Style{AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink},
		input,
		pg.text("分钟", 12, core.FontWeightNormal, colors.Muted),
		save,
	)
	return pg.groupCard(row(core.Style{AlignItems: core.AlignCenter, Gap: 20}, left, right))
}

func rssIntervalValue(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func rssIntervalLabel(raw string) string {
	if n := rssIntervalValue(raw); n > 0 {
		return fmt.Sprintf("每 %d 分钟", n)
	}
	return "已关闭"
}
