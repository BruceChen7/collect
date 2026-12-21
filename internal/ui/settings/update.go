package settings

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const updateDesc = "从 GitHub Releases 获取新版本；升级只替换应用本体，不改动本机收藏与设置。"

type UpdateView struct {
	Version      string
	Build        string
	Available    string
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
	notesOpen := core.NewSignal(cx, false)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		return buildUpdateBody(cx, pg, pg.p.Update.View(), notesOpen)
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

func updateCheckMeta(v UpdateView) string {
	last := strings.TrimSpace(v.LastCheck)
	if last == "" || last == "尚未检查" {
		return ""
	}
	return "上次检查 " + last
}

func updateCheckLabel(v UpdateView) string {
	if v.Available != "" {
		return "下载并安装"
	}
	return "检查更新"
}

func updateNotesTitle(v UpdateView) string {
	if v.Available != "" {
		return "查看 " + v.Available + " 更新内容"
	}
	return "查看更新内容"
}

func updateNotesItems(notes string) []string {
	var items []string
	for _, raw := range strings.Split(notes, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
		line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		if line == "" {
			continue
		}
		items = append(items, line)
		if len(items) == 8 {
			break
		}
	}
	if len(items) == 0 {
		if trimmed := strings.TrimSpace(notes); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

func updateProgressValue(v UpdateView) float32 {
	p := v.Progress
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	return float32(p * 100)
}

func updateProgress(cx *core.Scope, pg page, v UpdateView) core.Node {
	colors := ui.ColorsOf(cx)
	value := updateProgressValue(v)
	label := strings.TrimSpace(v.ProgressText)
	if label == "" {
		label = "更新下载进度"
	}
	bar := ui.Progress{
		Value:         func() float32 { return value },
		Indeterminate: func() bool { return v.Downloading && v.Progress <= 0 },
		Label:         label,
		TestID:        "updateProgress",
		Style:         core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)},
	}
	children := []core.Node{bar}
	if v.Progress > 0 {
		size := core.Points(12.5)
		if !pg.compact {
			size = 12
		}
		pct := ui.Tabular(pg.text(fmt.Sprintf("%d%%", int(value+0.5)), size, core.FontWeightNormal, colors.Muted))
		children = append(children, pct)
	}
	return core.View{
		Style: core.Style{Padding: core.Edges{Top: 9}},
		Children: []core.Node{
			row(core.Style{AlignItems: core.AlignCenter, Gap: 10}, children...),
		},
	}
}

func updateNotesDisclosure(cx *core.Scope, pg page, v UpdateView, open *core.Signal[bool]) core.Node {
	notes := strings.TrimSpace(v.Notes)
	if notes == "" {
		return nil
	}
	colors := ui.ColorsOf(cx)
	title := updateNotesTitle(v)
	titleSize := core.Points(13.5)
	noteSize := core.Points(13)
	if !pg.compact {
		titleSize, noteSize = 12.5, 12.5
	}
	var rows []core.Node
	for _, item := range updateNotesItems(notes) {
		text := pg.text(item, noteSize, core.FontWeightNormal, colors.Muted)
		text.Style.LineHeight = noteSize * 1.45
		rows = append(rows, row(core.Style{AlignItems: core.AlignStart, Gap: 7},
			core.View{Style: core.Style{Width: core.Pt(4), Height: core.Pt(4), CornerRadius: 2, Margin: core.Edges{Top: 7}, Background: colors.Faint()}},
			text,
		))
	}
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Borders:     core.Edges{Bottom: 1},
				BorderColor: ui.ColorsOf(cx).Border(),
			}
		},
		Children: []core.Node{
			core.View{
				TestID:   "updateNotes",
				Role:     core.RoleButton,
				Label:    title,
				Expanded: func() bool { return open.Get() },
				OnPress:  func(core.PressEvent) { open.Set(!open.Get()) },
				StyleFunc: func() core.Style {
					c := ui.ColorsOf(cx)
					return core.Style{
						Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
						MinHeight: core.Pt(44), Padding: core.Edges{Top: 10, Right: 2, Bottom: 10, Left: 2},
						Hover:        &core.Style{Background: c.Hover()},
						FocusVisible: ui.FocusRing(cx, -2),
					}
				},
				Children: []core.Node{
					pg.text(title, titleSize, core.FontWeightSemibold, colors.Accent),
					spacer(),
					core.View{
						StyleFunc: func() core.Style {
							degrees := float32(0)
							if open.Get() {
								degrees = 180
							}
							return core.Style{Transform: core.Transform{Rotate: degrees}}
						},
						Children: []core.Node{core.Icon{
							SVG: lucide.ChevronDown(),
							StyleFunc: func() core.Style {
								return core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: ui.ColorsOf(cx).Muted()}
							},
						}},
					},
				},
			},
			core.Show{
				When: func() bool { return open.Get() },
				Then: func(*core.Scope) core.Node {
					return col(core.Style{Padding: core.Edges{Top: 0, Right: 2, Bottom: 12, Left: 2}, Gap: 5}, rows...)
				},
			},
		},
	}
}

func buildUpdateBody(cx *core.Scope, pg page, v UpdateView, notesOpen *core.Signal[bool]) core.Node {
	colors := ui.ColorsOf(cx)

	labelSize := core.Points(14.5)
	titleSize := core.Points(14.5)
	metaSize := core.Points(12)
	buttonSize := core.Points(13.5)
	rowPadY := core.Points(12)
	statusPadY := core.Points(14)
	rowMin := core.Points(48)
	statusMin := core.Points(56)
	sectionGap := core.Points(22)
	if !pg.compact {
		labelSize, titleSize = 13.5, 13.5
		metaSize, buttonSize = 11.5, 12.5
		rowPadY, statusPadY = 9, 12
		rowMin, statusMin = 40, 48
		sectionGap = 18
	}

	versionRow := core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
				MinHeight:   core.Pt(rowMin),
				Padding:     core.Edges{Top: rowPadY, Right: 2, Bottom: rowPadY, Left: 2},
				Borders:     core.Edges{Top: 1, Bottom: 1},
				BorderColor: c.Border(),
			}
		},
		Children: []core.Node{
			pg.text("当前版本", labelSize, core.FontWeightMedium, colors.Text),
			spacer(),
			ui.Tabular(pg.text(updateVersionText(v), labelSize, core.FontWeightNormal, colors.Muted)),
		},
	}

	titleColor := colors.Text
	if v.Available != "" {
		titleColor = colors.Accent
	}
	statusCopy := []core.Node{
		pg.text(v.StatusTitle, titleSize, core.FontWeightSemibold, titleColor),
	}
	if detail := strings.TrimSpace(v.StatusDetail); detail != "" {
		detailText := helperLine(cx, detail, pg.compact)
		detailText.MaxLines = 4
		statusCopy = append(statusCopy, detailText)
	}
	if metaText := updateCheckMeta(v); metaText != "" {
		meta := ui.Tabular(pg.text(metaText, metaSize, core.FontWeightNormal, colors.Muted))
		meta.Style.LineHeight = metaSize * 1.45
		statusCopy = append(statusCopy, meta)
	}
	if v.Downloading {
		statusCopy = append(statusCopy, updateProgress(cx, pg, v))
	}

	statusChildren := []core.Node{
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2}, statusCopy...),
	}
	if v.CanCheck {
		checkStyle := core.Style{Height: core.Pt(desktopControlHeight), CornerRadius: desktopControlRadius}
		if pg.compact {
			checkStyle = core.Style{Height: core.Pt(mobileControlHeight), CornerRadius: mobileControlRadius}
		}
		checkBtn := ui.Button{
			Text: updateCheckLabel(v), Variant: ui.ButtonTinted, Icon: lucide.RefreshCw, TestID: "checkUpdates",
			Busy:      func() bool { return v.Checking },
			BusyLabel: "检查中…",
			Disabled:  func() bool { return !v.CanCheck },
			OnPress:   pg.p.Update.OnCheck,
			Style:     checkStyle,
			TextStyle: core.Style{FontSize: buttonSize, FontWeight: core.FontWeightSemibold},
		}
		statusChildren = append(statusChildren, checkBtn)
	}

	statusRow := core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
				MinHeight:   core.Pt(statusMin),
				Padding:     core.Edges{Top: statusPadY, Right: 2, Bottom: statusPadY, Left: 2},
				Borders:     core.Edges{Bottom: 1},
				BorderColor: c.Border(),
			}
		},
		Children: statusChildren,
	}

	rows := []core.Node{versionRow, statusRow}
	if notes := updateNotesDisclosure(cx, pg, v, notesOpen); notes != nil {
		rows = append(rows, notes)
	}

	root := []core.Node{col(core.Style{}, rows...)}

	if v.CanAuto {
		autoRow := core.View{
			StyleFunc: func() core.Style {
				c := ui.ColorsOf(cx)
				return core.Style{
					Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12,
					MinHeight:   core.Pt(statusMin),
					Padding:     core.Edges{Top: 12, Right: 2, Bottom: 12, Left: 2},
					Borders:     core.Edges{Bottom: 1},
					BorderColor: c.Border(),
				}
			},
			Children: []core.Node{
				col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 2},
					pg.text("自动检查更新", titleSize, core.FontWeightSemibold, colors.Text),
					helperLine(cx, "每天一次 · 仅获取版本清单，不上传数据", pg.compact),
				),
				ui.Switch{
					TestID:   "autoUpdateSwitch",
					Label:    "自动检查更新",
					Checked:  func() bool { return v.Auto },
					Disabled: func() bool { return !v.CanAuto },
					OnChange: pg.p.Update.OnAutoChecks,
				},
			},
		}
		root = append(root, core.View{
			Style:    core.Style{Padding: core.Edges{Top: sectionGap}},
			Children: []core.Node{autoRow},
		})
	}

	noteLine1 := "更新包由 NSGo updater 校验 Ed25519 签名与 SHA-256；"
	noteLine2 := "分发渠道安装不会自行升级。"
	var noteBody core.Node
	if pg.compact {
		noteBody = col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: 1},
			helperLine(cx, noteLine1, true),
			helperLine(cx, noteLine2, true),
		)
	} else {
		noteBody = col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
			helperLine(cx, noteLine1+noteLine2, false),
		)
	}
	note := row(core.Style{AlignItems: core.AlignStart, Gap: 7, Padding: core.Edges{Top: 16, Right: 2, Left: 2}},
		core.Icon{
			SVG: lucide.ShieldCheck(),
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(14), Height: core.Pt(14), Margin: core.Edges{Top: 2}, FlexShrink: core.NoShrink, Color: ui.ColorsOf(cx).Muted()}
			},
		},
		noteBody,
	)
	root = append(root, note)

	return col(core.Style{}, root...)
}
