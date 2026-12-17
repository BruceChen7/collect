package settings

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/ui/kit"
)

const youtubeDesc = "用 Google 账号只读连接（youtube.readonly），持续同步点赞视频与自选的自建播放列表；稍后观看不在官方 API 开放范围。"

func youtubeRailStatus(pg page) string {
	return pg.p.YouTube.View().RailStatus
}

func youtubeStatusPill(cx *core.Scope, pg page) core.Node {
	accent := func() bool { return pg.p.YouTube.View().PillTone == TokenToneAccent }
	danger := func() bool { return pg.p.YouTube.View().PillTone == TokenToneDanger }
	label := func() string { return pg.p.YouTube.View().PillLabel }
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			bg := c.Hover()
			if accent() {
				bg = ui.Alpha(c.Accent(), 0.12)
			} else if danger() {
				bg = ui.Alpha(c.Danger(), 0.12)
			}
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4,
				Height: core.Pt(20), Padding: core.Symmetric(0, 7), CornerRadius: 6, Background: bg,
			}
		},
		Children: []core.Node{kit.Txtf(cx, label, 11, core.FontWeightSemibold, func() core.Color {
			if accent() {
				return ui.ColorsOf(cx).Accent()
			}
			if danger() {
				return ui.ColorsOf(cx).Danger()
			}
			return ui.ColorsOf(cx).Muted()
		})},
	}
}

func youtubeBody(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	onFocus, onBlur := pg.focusHandlers()
	v := func() YouTubeView { return p.YouTube.View() }

	statusText := pg.paraf(func() string { return v().StatusText }, 12, colors.Muted)
	statusText.MaxLines = 6

	main := col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
		pg.textf(func() string { return v().Title }, 13.5, core.FontWeightSemibold, colors.Text),
		statusText,
	)

	connectLabel := func() string {
		if v().Status == YouTubeStatusExpired {
			return "重新连接 Google 账号"
		}
		return "连接 YouTube"
	}

	statusButtons := []core.Node{
		core.Show{When: func() bool { return v().CanConnect }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{
				TextFunc: connectLabel, Variant: ui.ButtonPrimary, TestID: "youtubeConnect", OnPress: p.YouTube.OnConnect,
			})
		}},
		core.Show{When: func() bool { return v().Waiting }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{
				Text: "等待浏览器授权…", Variant: ui.ButtonPrimary, Busy: func() bool { return true },
				BusyLabel: "等待浏览器授权", TestID: "youtubeWaiting", Disabled: func() bool { return true },
			})
		}},
		core.Show{When: func() bool { return v().Waiting }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{Text: "取消授权", Variant: ui.ButtonGhost, TestID: "youtubeCancel", OnPress: p.YouTube.OnCancel})
		}},
		core.Show{When: func() bool { return v().Connected }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{
				Text: "立即同步", Variant: ui.ButtonPrimary, TestID: "youtubeSync",
				Busy: func() bool { return v().Busy }, BusyLabel: "正在同步 YouTube", OnPress: p.YouTube.OnSync,
			})
		}},
		core.Show{When: func() bool { return v().Connected || v().Status == YouTubeStatusExpired }, Then: func(*core.Scope) core.Node {
			return pg.dangerTextButton(cx, ui.Button{Text: "断开连接", TestID: "youtubeDisconnect", OnPress: p.YouTube.OnDisconnect})
		}},
	}

	var statusActions core.Node
	if pg.compact {
		statusActions = col(core.Style{Gap: 8}, statusButtons...)
	} else {
		statusActions = row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, statusButtons...)
	}

	statusCard := pg.card(core.Symmetric(12, 14), 10,
		row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			statusDot(cx, func() bool { return v().Connected || v().Waiting }),
			main,
		),
		statusActions,
	)

	playlistRows := core.Each(
		func() []YouTubePlaylistRow { return v().Playlists },
		func(r YouTubePlaylistRow) string { return r.ID },
		func(cx2 *core.Scope, item func() YouTubePlaylistRow, index func() int) core.Node {
			idx := core.Untracked(cx2, index)
			return ui.Checkbox{
				TestID:  fmt.Sprintf("youtubePlaylist-%d", idx),
				Checked: func() bool { return item().Enabled },
				OnChange: func(checked bool) {
					p.YouTube.OnTogglePlaylist(item().ID, checked)
				},
				TextFunc: func() string {
					r := item()
					if r.Count > 0 {
						return fmt.Sprintf("%s · %d 条", r.Title, r.Count)
					}
					return r.Title
				},
				Style: core.Style{MinHeight: core.Pt(32), Width: core.Pct(100)},
			}
		},
	)

	selectionCard := pg.card(core.Symmetric(12, 14), 6,
		ui.Checkbox{
			TestID:   "youtubeLiked",
			Checked:  func() bool { return v().Liked },
			OnChange: p.YouTube.OnToggleLiked,
			Text:     "点赞视频（Liked videos）",
			Style:    core.Style{MinHeight: core.Pt(32), Width: core.Pct(100)},
		},
		core.Show{When: func() bool { return len(v().Playlists) > 0 }, Then: func(*core.Scope) core.Node {
			return col(core.Style{Gap: 2}, playlistRows)
		}},
		core.Show{When: func() bool { return len(v().Playlists) == 0 }, Then: func(*core.Scope) core.Node {
			return helperLine(cx, "还没有列出播放列表；连接后会列出你的自建播放列表。", pg.compact)
		}},
	)

	selectedCount := func() int {
		cur := v()
		n := 0
		if cur.Liked {
			n++
		}
		for _, r := range cur.Playlists {
			if r.Enabled {
				n++
			}
		}
		return n
	}

	selectionSection := core.Show{
		When: func() bool { return v().Connected || len(v().Playlists) > 0 },
		Then: func(cx *core.Scope) core.Node {
			return col(core.Style{Gap: 8},
				sectionRow(sectionLabel(cx, "同步范围"), spacer(), ui.Badge{TextFunc: func() string {
					return fmt.Sprintf("已选 %d 个列表", selectedCount())
				}}),
				selectionCard,
				helperLine(cx, "稍后观看（Watch Later）不在官方 API 开放范围，无法同步；想回看的内容可以放进自建播放列表。", pg.compact),
			)
		},
	}

	idInput := pg.input(ui.Input{
		TestID: "youtubeCustomID", Label: "自定义 OAuth Client ID",
		Placeholder: "xxxx.apps.googleusercontent.com",
		Value:       p.YouTube.CustomIDDraft, OnChange: p.YouTube.SetCustomIDDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	secretInput := pg.input(ui.Input{
		TestID: "youtubeCustomSecret", Label: "自定义 OAuth Client Secret", Masked: true,
		Placeholder: "GOCSPX-…",
		Value:       p.YouTube.CustomSecretDraft, OnChange: p.YouTube.SetCustomSecretDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})

	customButtons := []core.Node{
		core.Show{When: func() bool { return v().CustomSaved }, Then: func(*core.Scope) core.Node {
			return pg.dangerTextButton(cx, ui.Button{Text: "清除自定义客户端", TestID: "youtubeClearCustom", OnPress: p.YouTube.OnClearCustom})
		}},
		core.Show{When: func() bool { return v().Status != YouTubeStatusNeedsClient }, Then: func(*core.Scope) core.Node {
			return pg.button(ui.Button{Text: "收起", Variant: ui.ButtonGhost, TestID: "youtubeCollapseCustom", OnPress: p.YouTube.OnEditCustom})
		}},
		spacer(),
		pg.button(ui.Button{
			Text: "保存自定义凭据", Variant: ui.ButtonPrimary, TestID: "youtubeSaveCustom",
			Disabled: func() bool {
				return strings.TrimSpace(p.YouTube.CustomIDDraft()) == "" || strings.TrimSpace(p.YouTube.CustomSecretDraft()) == ""
			},
			OnPress: p.YouTube.OnSaveCustom,
		}),
	}
	var customActions core.Node
	if pg.compact {
		customActions = col(core.Style{Gap: 8}, customButtons...)
	} else {
		customActions = row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, customButtons...)
	}

	advanced := col(core.Style{Gap: 8},
		core.Show{When: func() bool { return v().EditingCustom }, Then: func(cx *core.Scope) core.Node {
			return pg.groupCard(
				col(core.Style{Gap: 8},
					fieldLabel(cx, "Client ID"), idInput,
					fieldLabel(cx, "Client Secret"), secretInput,
					helperLine(cx, "仅当想走自己的 Google Cloud 项目或独立配额时填写；留空就用内置客户端。Secret 存系统钥匙串。", pg.compact),
				),
				customActions,
			)
		}},
		core.Show{When: func() bool { return !v().EditingCustom }, Then: func(cx *core.Scope) core.Node {
			return row(core.Style{AlignItems: core.AlignCenter, Gap: 8},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, Children: []core.Node{
					helperLine(cx, "默认使用内置 OAuth 客户端，不需要填写任何密钥。", pg.compact),
				}},
				pg.button(ui.Button{Text: "使用自己的 OAuth 客户端", Variant: ui.ButtonGhost, TestID: "youtubeEditCustom", OnPress: p.YouTube.OnEditCustom}),
			)
		}},
	)

	return col(core.Style{Gap: 18},
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "账号连接"), spacer(), youtubeStatusPill(cx, pg)),
			statusCard,
		),
		selectionSection,
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "高级"), spacer()),
			advanced,
		),
	)
}
