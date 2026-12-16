package settings

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const updateDesc = "从 GitHub Releases 获取新版本；升级只替换应用本体，不改动本机收藏与设置。"

type UpdateView struct {
	Version      string
	Build        string
	StatusTitle  string
	StatusDetail string
	RailStatus   string
	Notes        string
	CanCheck     bool
	CanAuto      bool
	Auto         bool
	LastCheck    string
	Downloading  bool
	Installing   bool
	Checking     bool
	Progress     float64
	ProgressText string
}

type UpdateProps struct {
	View         func() UpdateView
	OnCheck      func()
	OnAutoChecks func(bool)
}

func updateRailStatus(pg page) string {
	if pg.p.Update.View == nil {
		return ""
	}
	return pg.p.Update.View().RailStatus
}

func updateBody(cx *core.Scope, pg page) core.Node {
	if pg.p.Update.View == nil {
		return nil
	}
	return core.Dynamic(func(cx *core.Scope) core.Node {
		return buildUpdateBody(cx, pg, pg.p.Update.View())
	})
}

func updateVersionText(v UpdateView) string {
	ver := strings.TrimSpace(v.Version)
	if ver == "" {
		return "开发版本"
	}
	ver = strings.TrimPrefix(strings.TrimPrefix(ver, "v"), "V")
	out := "v" + ver
	if b := strings.TrimSpace(v.Build); b != "" && b != ver {
		out += "（Build " + b + "）"
	}
	return out
}

func buildUpdateBody(cx *core.Scope, pg page, v UpdateView) core.Node {
	colors := ui.ColorsOf(cx)

	versionCard := pg.groupCard(
		row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			spinningIconTile(cx, lucide.RefreshCw, 32, func() bool { return v.Checking }),
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
				pg.text("当前版本", 13, core.FontWeightSemibold, colors.Text),
				pg.text(updateVersionText(v), 12, core.FontWeightNormal, colors.Muted),
			),
		),
	)

	statusRow := row(core.Style{AlignItems: core.AlignStart, Gap: 10},
		core.View{Style: core.Style{Margin: core.Edges{Top: 5}}, Children: []core.Node{
			statusDot(cx, func() bool { return v.Downloading || v.Installing || v.Checking }),
		}},
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
			pg.text(v.StatusTitle, 13, core.FontWeightSemibold, colors.Text),
			helperLine(cx, v.StatusDetail, pg.compact),
		),
	)

	parts := []core.Node{statusRow}

	if notes := strings.TrimSpace(v.Notes); notes != "" {
		notesText := helperLine(cx, notes, pg.compact)
		notesText.MaxLines = 6
		parts = append(parts, core.View{
			StyleFunc: func() core.Style {
				return core.Style{
					BorderColor: ui.ColorsOf(cx).Border(),
					Borders:     core.Edges{Top: 1},
					Padding:     core.Edges{Top: 10},
					Gap:         4,
				}
			},
			Children: []core.Node{
				pg.text("版本说明", 12, core.FontWeightSemibold, colors.Muted),
				notesText,
			},
		})
	}

	if v.Downloading || v.Installing {
		progressParts := []core.Node{helperLine(cx, v.ProgressText, pg.compact)}
		if v.Downloading && v.Progress > 0 {
			pct := v.Progress
			if pct > 1 {
				pct = 1
			}
			progressParts = append([]core.Node{
				core.View{
					StyleFunc: func() core.Style {
						return core.Style{Height: core.Pt(6), CornerRadius: 3, Overflow: core.Hidden, Background: ui.ColorsOf(cx).Hover()}
					},
					Children: []core.Node{core.View{StyleFunc: func() core.Style {
						return core.Style{Width: core.Pct(float32(pct * 100)), Height: core.Pt(6), CornerRadius: 3, Background: ui.ColorsOf(cx).Accent()}
					}}},
				},
			}, progressParts...)
		}
		parts = append(parts, col(core.Style{Gap: 6, Padding: core.Edges{Top: 2}}, progressParts...))
	}

	parts = append(parts, core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				BorderColor: ui.ColorsOf(cx).Border(),
				Borders:     core.Edges{Top: 1},
				Padding:     core.Edges{Top: 10},
			}
		},
		Children: []core.Node{
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8},
				pg.text("上次检查", 12, core.FontWeightNormal, colors.Muted),
				spacer(),
				ui.Tabular(pg.text(v.LastCheck, 12, core.FontWeightNormal, colors.Muted)),
			),
		},
	})

	checkBtn := pg.button(ui.Button{
		Text: "检查更新", Variant: ui.ButtonPrimary, Icon: lucide.Download, TestID: "checkUpdates",
		Busy:      func() bool { return v.Checking },
		BusyLabel: "检查中…",
		Disabled:  func() bool { return !v.CanCheck },
		OnPress:   pg.p.Update.OnCheck,
	})
	if pg.compact {
		parts = append(parts, checkBtn)
	} else {
		parts = append(parts, row(core.Style{JustifyContent: core.JustifyEnd}, checkBtn))
	}

	statusCard := pg.groupCard(parts...)

	autoCard := pg.groupCard(
		row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
				pg.text("自动检查更新", 13, core.FontWeightSemibold, colors.Text),
				helperLine(cx, "每天最多检查一次，只请求版本清单，不上传任何数据。", pg.compact),
			),
			ui.Switch{
				TestID:   "autoUpdateSwitch",
				Label:    "自动检查更新",
				Checked:  func() bool { return v.Auto },
				Disabled: func() bool { return !v.CanAuto },
				OnChange: pg.p.Update.OnAutoChecks,
			},
		),
	)

	note := row(core.Style{AlignItems: core.AlignStart, Gap: 8, Padding: core.Symmetric(0, 2)},
		core.Icon{
			SVG: lucide.Info(),
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(14), Height: core.Pt(14), Margin: core.Edges{Top: 2}, FlexShrink: core.NoShrink, Color: ui.ColorsOf(cx).Muted()}
			},
		},
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
			helperLine(cx, "更新包由 NSGo updater 校验 Ed25519 签名与 SHA-256；开发版本和分发渠道安装不会自行升级。", pg.compact),
		),
	)

	return col(core.Style{Gap: 18},
		col(core.Style{Gap: 8}, sectionRow(sectionLabel(cx, "版本")), versionCard),
		col(core.Style{Gap: 8}, sectionRow(sectionLabel(cx, "在线升级")), statusCard),
		col(core.Style{Gap: 8}, sectionRow(sectionLabel(cx, "自动检查")), autoCard),
		note,
	)
}
