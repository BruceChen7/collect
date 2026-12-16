package settings

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const raindropDesc = "把 Raindrop 收藏同步进收件箱；只读远端，本地星标与归档不受影响。"

func raindropBody(cx *core.Scope, pg page) core.Node {
	p := pg.p
	colors := ui.ColorsOf(cx)
	onFocus, onBlur := pg.focusHandlers()

	statusFn := func() string {
		if strings.TrimSpace(p.Token.Draft()) != "" {
			if p.Token.Saved() {
				return "已修改 · 点击保存后替换钥匙串中的 token"
			}
			return "尚未保存 · 点击保存后写入系统钥匙串"
		}
		return p.Token.StateText()
	}
	statusText := pg.paraf(statusFn, 12, colors.Muted)
	statusText.MaxLines = 3

	statusRow := row(core.Style{AlignItems: core.AlignStart, Gap: 6},
		core.Icon{
			SVG: lucide.ShieldCheck(),
			StyleFunc: func() core.Style {
				c := ui.ColorsOf(cx).Muted()
				switch p.Token.State() {
				case tokenStateSaved, tokenStateEnv:
					c = ui.ColorsOf(cx).Accent()
				}
				return core.Style{Width: core.Pt(13), Height: core.Pt(13), Margin: core.Edges{Top: 2}, Color: c}
			},
		},
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, statusText),
	)

	placeholder := func() string {
		if pg.compact {
			if p.Token.Saved() {
				return "已保存 · 输入新 token 替换"
			}
			return "粘贴 Test token"
		}
		if p.Token.Saved() {
			return "已保存 · 输入新 token 可替换"
		}
		return "粘贴 app.raindrop.io → Settings → Integrations 的 Test token"
	}

	tokenInput := pg.input(ui.Input{
		TestID: "raindropToken", Label: "Raindrop Test token", Masked: true,
		PlaceholderFunc: placeholder,
		Value:           p.Token.Draft, OnChange: p.Token.SetDraft,
		OnFocus: onFocus, OnBlur: onBlur,
	})
	var fieldTop core.Node
	if pg.compact {
		fieldTop = col(core.Style{Gap: 2},
			fieldLabel(cx, "Raindrop Test token"),
			helperLine(cx, "app.raindrop.io → Settings → Integrations", true),
		)
	} else {
		fieldTop = row(core.Style{AlignItems: core.AlignCenter, Gap: 12},
			fieldLabel(cx, "Raindrop Test token"),
			spacer(),
			helperLine(cx, "app.raindrop.io → Settings → Integrations", false),
		)
	}
	field := col(core.Style{Gap: 7},
		fieldTop,
		tokenInput,
		statusRow,
	)

	actions := row(core.Style{AlignItems: core.AlignCenter, Gap: 8},
		core.Show{When: func() bool { return p.Token.Saved() }, Then: func(*core.Scope) core.Node {
			return pg.dangerTextButton(cx, ui.Button{
				Text: "清除已保存的 token", TestID: "clearToken", OnPress: p.Token.OnClear,
			})
		}},
		spacer(),
		pg.button(ui.Button{
			Text: "保存 token", Variant: ui.ButtonPrimary, TestID: "saveToken",
			Disabled: func() bool { return strings.TrimSpace(p.Token.Draft()) == "" },
			OnPress:  p.Token.OnSave,
		}),
	)

	cardNode := pg.groupCard(field, actions)
	if pg.compact {
		cardNode = pg.groupCard(field, col(core.Style{Gap: 8}, actions))
	}

	note := row(core.Style{AlignItems: core.AlignStart, Gap: 8, Padding: core.Symmetric(0, 2)},
		core.Icon{
			SVG: lucide.Info(),
			StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(14), Height: core.Pt(14), Margin: core.Edges{Top: 2}, FlexShrink: core.NoShrink, Color: ui.ColorsOf(cx).Muted()}
			},
		},
		col(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
			helperLine(cx, "环境变量 RAINDROP_TOKEN 优先于钥匙串，仅作开发覆盖；平台无安全存储时回落到环境变量。", pg.compact),
		),
	)

	return col(core.Style{Gap: 18},
		col(core.Style{Gap: 8},
			sectionRow(sectionLabel(cx, "凭据"), spacer(), tokenStatePill(cx, pg)),
			cardNode,
		),
		note,
	)
}
