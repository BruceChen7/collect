package settings

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/ui/kit"
)

const (
	desktopDialogRadius  core.Points = 14
	desktopCardRadius    core.Points = 12
	mobileCardRadius     core.Points = 16
	desktopControlHeight core.Points = 32
	mobileControlHeight  core.Points = 44
	desktopControlRadius core.Points = 8
	mobileControlRadius  core.Points = 12
)

const (
	tokenStateSaved       = "saved"
	tokenStateEnv         = "env"
	tokenStateUnavailable = "unavailable"
	tokenStateError       = "error"
)

type page struct {
	cx      *core.Scope
	p       Props
	compact bool
}

func (pg page) text(content string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	return kit.Txt(pg.cx, content, size, weight, color)
}

func (pg page) textf(fn func() string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	return kit.Txtf(pg.cx, fn, size, weight, color)
}

func (pg page) paraf(fn func() string, size core.Points, color func() core.Color) core.Text {
	t := kit.Txtf(pg.cx, fn, size, core.FontWeightNormal, color)
	t.Style.LineHeight = size * 1.45
	return t
}

func (pg page) button(b ui.Button) ui.Button {
	if pg.compact {
		b.Style = b.Style.Merge(core.Style{Height: core.Pt(mobileControlHeight), Padding: core.Symmetric(0, 14), CornerRadius: mobileControlRadius})
		b.TextStyle = b.TextStyle.Merge(core.Style{FontSize: 14.5})
		return b
	}
	b.Style = b.Style.Merge(core.Style{Height: core.Pt(desktopControlHeight)})
	return b
}

func (pg page) dangerTextButton(cx *core.Scope, b ui.Button) ui.Button {
	b.Variant = ui.ButtonGhost
	b.TextStyle = b.TextStyle.Merge(core.Style{Color: ui.ColorsOf(cx).Danger()})
	return pg.button(b)
}

func (pg page) input(in ui.Input) ui.Input {
	if pg.compact {
		in.Style = in.Style.Merge(core.Style{Height: core.Pt(mobileControlHeight), FontSize: 15, CornerRadius: mobileControlRadius})
		return in
	}
	in.Style = in.Style.Merge(core.Style{Height: core.Pt(desktopControlHeight)})
	return in
}

func (pg page) iconButton(b ui.IconButton) ui.IconButton {
	if pg.compact {
		b.Size = mobileControlHeight
		b.IconSize = 19
		return b
	}
	b.Size = 30
	b.IconSize = 16
	return b
}

func (pg page) focusHandlers() (func(), func()) {
	return func() { pg.p.SetEditing(true) }, func() { pg.p.SetEditing(false) }
}

func cardWithRadius(cx *core.Scope, radius core.Points, padding core.Edges, gap core.Points, children ...core.Node) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Background: c.Surface(), BorderWidth: 1, BorderColor: c.Border(),
				CornerRadius: radius, Padding: padding, Gap: gap,
			}
		},
		Children: children,
	}
}

func (pg page) card(padding core.Edges, gap core.Points, children ...core.Node) core.Node {
	radius := desktopCardRadius
	if pg.compact {
		radius = mobileCardRadius
	}
	return cardWithRadius(pg.cx, radius, padding, gap, children...)
}

func (pg page) groupCard(children ...core.Node) core.Node {
	return pg.card(core.Symmetric(12, 14), 12, children...)
}

func (pg page) flushCard(children ...core.Node) core.Node {
	return pg.card(core.Symmetric(4, 6), 0, children...)
}

func row(style core.Style, children ...core.Node) core.View {
	return kit.RowView(style, children...)
}

func col(style core.Style, children ...core.Node) core.View {
	return kit.Col(style, children...)
}

func spacer() core.Node {
	return core.View{Style: core.Style{FlexGrow: 1}}
}

func hairline(cx *core.Scope) core.Node {
	return core.View{StyleFunc: func() core.Style {
		return core.Style{Height: core.Pt(1), Background: ui.ColorsOf(cx).Border()}
	}}
}

func sectionLabel(cx *core.Scope, title string) core.Node {
	return kit.Txt(cx, title, 12, core.FontWeightSemibold, ui.ColorsOf(cx).Muted)
}

func sectionRow(children ...core.Node) core.Node {
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(0, 2), MinHeight: core.Pt(22)}, children...)
}

func helperLine(cx *core.Scope, content string, compact bool) core.Text {
	size := core.Points(12)
	if compact {
		size = 12.5
	}
	t := kit.Txt(cx, content, size, core.FontWeightNormal, ui.ColorsOf(cx).Muted)
	t.Style.LineHeight = size * 1.45
	return t
}

func fieldLabel(cx *core.Scope, content string) core.Node {
	return kit.Txt(cx, content, 12.5, core.FontWeightSemibold, ui.ColorsOf(cx).Muted)
}

func iconTile(cx *core.Scope, icon func() *core.SVG, size core.Points) core.Node {
	return spinningIconTile(cx, icon, size, nil)
}

func spinningIconTile(cx *core.Scope, icon func() *core.SVG, size core.Points, spin func() bool) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 4,
				Background: c.Background(), BorderWidth: 1, BorderColor: c.Border(),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
			}
		},
		Children: []core.Node{core.Icon{
			SVG: icon(),
			StyleFunc: func() core.Style {
				style := core.Style{Width: core.Pt(size * 0.5), Height: core.Pt(size * 0.5), Color: ui.ColorsOf(cx).Muted()}
				if spin != nil && spin() && !ui.ReduceMotion(cx) {
					style.Animation = core.KeyframeAnimation{Keyframes: core.KeyframesSpin}
				}
				return style
			},
		}},
	}
}

func letterTile(cx *core.Scope, letter func() string, size core.Points) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 4,
				Background: c.Background(), BorderWidth: 1, BorderColor: c.Border(),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
			}
		},
		Children: []core.Node{kit.Txtf(cx, letter, size*0.39, core.FontWeightSemibold, ui.ColorsOf(cx).Muted)},
	}
}

func checkCircle(cx *core.Scope, size core.Points) core.Node {
	return core.View{
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2,
				Background: ui.Alpha(c.Accent(), 0.12),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink,
			}
		},
		Children: []core.Node{core.Icon{
			SVG: lucide.Check(),
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(size * 0.6), Height: core.Pt(size * 0.6), Color: ui.ColorsOf(cx).Accent()}
			},
		}},
	}
}

func statusDot(cx *core.Scope, active func() bool) core.Node {
	return core.View{StyleFunc: func() core.Style {
		c := ui.ColorsOf(cx)
		bg := c.Muted()
		if active() {
			bg = c.Accent()
		}
		return core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, FlexShrink: core.NoShrink, Background: bg}
	}}
}

func isErrorMsg(s string) bool {
	return strings.Contains(s, "失败") || strings.Contains(s, "无效") || strings.Contains(s, "错误") || strings.Contains(s, "已订阅过")
}

func paneMessage(cx *core.Scope, pg page, pane string) core.Node {
	msg := pg.p.Message
	return core.Show{
		When: func() bool {
			return pg.p.MessagePane() == pane && strings.TrimSpace(msg()) != ""
		},
		Then: func(*core.Scope) core.Node {
			return row(core.Style{AlignItems: core.AlignStart, Gap: 7, Padding: core.Symmetric(2, 2)},
				core.Icon{
					SVG: lucide.Info(),
					StyleFunc: func() core.Style {
						c := ui.ColorsOf(cx).Muted()
						if isErrorMsg(msg()) {
							c = ui.ColorsOf(cx).Danger()
						}
						return core.Style{Width: core.Pt(14), Height: core.Pt(14), Margin: core.Edges{Top: 2}, Color: c}
					},
				},
				core.Text{
					TestID:      "settingsMessage",
					ContentFunc: msg,
					Style:       core.Style{LineHeight: 19},
					StyleFunc: func() core.Style {
						c := ui.ColorsOf(cx).Muted()
						if isErrorMsg(msg()) {
							c = ui.ColorsOf(cx).Danger()
						}
						return core.Style{FontSize: 12, Color: c}
					},
				},
			)
		},
	}
}

func inlineFeedback(cx *core.Scope, msg func() string, testID string) core.Node {
	return core.Show{
		When: func() bool { return strings.TrimSpace(msg()) != "" },
		Then: func(*core.Scope) core.Node {
			return core.View{
				TestID: testID, Style: core.Style{Padding: core.Symmetric(0, 2)},
				Children: []core.Node{core.Text{
					ContentFunc: msg,
					Style:       core.Style{LineHeight: 18},
					StyleFunc: func() core.Style {
						c := ui.ColorsOf(cx).Muted()
						if isErrorMsg(msg()) {
							c = ui.ColorsOf(cx).Danger()
						}
						return core.Style{FontSize: 12, Color: c}
					},
				}},
			}
		},
	}
}

func feedInitial(title, rawURL string) func() string {
	return func() string {
		s := strings.TrimSpace(title)
		if s == "" {
			s = strings.TrimSpace(rawURL)
		}
		for _, r := range s {
			return string(unicode.ToUpper(r))
		}
		return "?"
	}
}

func tokenStatePill(cx *core.Scope, pg page) core.Node {
	dirty := func() bool { return strings.TrimSpace(pg.p.Token.Draft()) != "" }
	accent := func() bool {
		if dirty() {
			return false
		}
		st := pg.p.Token.State()
		return st == tokenStateSaved || st == tokenStateEnv
	}
	danger := func() bool {
		if dirty() {
			return false
		}
		st := pg.p.Token.State()
		return st == tokenStateError || st == tokenStateUnavailable
	}
	label := func() string {
		if dirty() {
			return "待保存"
		}
		switch pg.p.Token.State() {
		case tokenStateSaved:
			return "已保存"
		case tokenStateEnv:
			return "环境变量生效中"
		case tokenStateUnavailable:
			return "无安全存储"
		case tokenStateError:
			return "读取失败"
		default:
			return "未保存"
		}
	}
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
		Children: []core.Node{
			core.Show{When: accent, Then: func(*core.Scope) core.Node {
				return core.Icon{SVG: lucide.Check(), StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(11), Height: core.Pt(11), Color: ui.ColorsOf(cx).Accent()}
				}}
			}},
			kit.Txtf(cx, label, 11, core.FontWeightSemibold, func() core.Color {
				if accent() {
					return ui.ColorsOf(cx).Accent()
				}
				if danger() {
					return ui.ColorsOf(cx).Danger()
				}
				return ui.ColorsOf(cx).Muted()
			}),
		},
	}
}

func tokenRailStatus(pg page) string {
	switch pg.p.Token.State() {
	case tokenStateSaved:
		return "token 已保存"
	case tokenStateEnv:
		return "环境变量生效中"
	case tokenStateUnavailable:
		return "无安全存储"
	case tokenStateError:
		return "钥匙串读取失败"
	default:
		return "未配置"
	}
}

func telegramRailStatus(pg page) string {
	switch {
	case pg.p.Telegram.WaitingCode():
		return "等待验证码"
	case pg.p.Telegram.WaitingPassword():
		return "等待两步验证"
	case !pg.p.Telegram.ShowLoginForm():
		return "已登录"
	case pg.p.Telegram.SessionSaved():
		return "已登录"
	default:
		return "未登录"
	}
}

func telegramStateTitle(pg page) string {
	switch {
	case pg.p.Telegram.WaitingCode():
		return "等待验证码"
	case pg.p.Telegram.WaitingPassword():
		return "等待两步验证"
	case pg.p.Telegram.SessionSaved():
		return "已登录"
	default:
		return "未连接"
	}
}

func rssCountText(pg page) string {
	if n := len(pg.p.RSS.Feeds()); n > 0 {
		return fmt.Sprintf("%d 个订阅", n)
	}
	return "还没有订阅"
}
