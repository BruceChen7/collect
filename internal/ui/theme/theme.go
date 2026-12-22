package theme

import (
	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
)

// New builds the app's visual system: semantic palette roles for
// light and dark, plus named source colors. Components read roles through
// ui.ColorsOf / cx.Palette, never raw hex; only this file carries literals.
func New() *core.Theme {
	t := core.DefaultTheme().Clone()

	light := &t.Light
	light.Background = core.RGB(0xFFFFFF)
	light.Surface = core.RGB(0xF5F5F2)
	light.SurfaceHover = core.RGB(0xEDEDE9)
	light.SurfacePressed = core.RGB(0xE3E3DE)
	light.Border = core.RGB(0xE4E4DE)
	light.Text = core.RGB(0x1C1C1E)
	light.TextMuted = core.RGB(0x6E6E73)
	light.Accent = core.RGB(0x0066E6)
	light.AccentText = core.RGB(0xFFFFFF)
	light.AccentHover = light.AccentText.Faded(0.10).Over(light.Accent)
	light.AccentPressed = light.AccentText.Faded(0.18).Over(light.Accent)
	light.Selection = core.RGB(0xE9E9E5)
	light.Focus = light.Accent
	light.Scrollbar = core.RGB(0xB9B9B2)
	light.Danger = core.RGB(0xD70015)

	dark := &t.Dark
	dark.Background = core.RGB(0x1E1E20)
	dark.Surface = core.RGB(0x2A2A2D)
	dark.SurfaceHover = core.RGB(0x353539)
	dark.SurfacePressed = core.RGB(0x404047)
	dark.Border = core.RGB(0x3A3A3E)
	dark.Text = core.RGB(0xF5F5F7)
	dark.TextMuted = core.RGB(0xA1A1A6)
	dark.Accent = core.RGB(0x0A84FF)
	dark.AccentText = core.RGB(0xFFFFFF)
	dark.AccentHover = dark.AccentText.Faded(0.10).Over(dark.Accent)
	dark.AccentPressed = dark.AccentText.Faded(0.18).Over(dark.Accent)
	dark.Selection = core.RGB(0x3A3A3E)
	dark.Focus = dark.Accent
	dark.Scrollbar = core.RGB(0x6E6E73)
	dark.Danger = core.RGB(0xFF6961)

	for _, p := range []*core.Palette{&t.Light, &t.Dark} {
		p.SetColor("src-telegram", core.RGB(0x2AABEE))
		p.SetColor("src-raindrop", core.RGB(0x0D9488))
		p.SetColor("src-rss", core.RGB(0xEA680A))
		p.SetColor("src-youtube", core.RGB(0xFF0033))
		p.SetColor("star", core.RGB(0xE3A008))
	}
	t.Light.SetColor("accent-deep", core.RGB(0x0B5FD0))
	t.Dark.SetColor("accent-deep", core.RGB(0x0B6FD6))
	t.Light.SetColor("line-soft", core.RGB(0xEFEFEA))
	t.Dark.SetColor("line-soft", core.RGB(0x2F2F33))
	return t
}

func RowSelection(cx *core.Scope) core.Color {
	p := cx.Palette()
	return p.Accent.Faded(0.07).Over(p.Background)
}

func LineSoft(cx *core.Scope) core.Color {
	p := cx.Palette()
	if c, ok := p.Color("line-soft"); ok {
		return c
	}
	return p.Border
}

// SourceColor resolves a source's named theme color reactively.
func SourceColor(cx *core.Scope, s model.Source) core.Color {
	p := cx.Palette()
	name := "src-" + string(s)
	if c, ok := p.Color(name); ok {
		return c
	}
	return p.TextMuted
}

// starColor resolves the star accent reactively.
func StarColor(cx *core.Scope) core.Color {
	p := cx.Palette()
	if c, ok := p.Color("star"); ok {
		return c
	}
	return p.Accent
}

func SourceTint(cx *core.Scope, s model.Source) core.Color {
	return SourceColor(cx, s).Faded(0.14).Over(cx.Palette().Background)
}

func ActionGradient(cx *core.Scope) []core.Gradient {
	p := cx.Palette()
	return []core.Gradient{core.LinearGradient(180, p.AccentText.Faded(0.18).Over(p.Accent), p.Accent)}
}

func ActionHoverGradient(cx *core.Scope) []core.Gradient {
	p := cx.Palette()
	return []core.Gradient{core.LinearGradient(180, p.AccentText.Faded(0.24).Over(p.AccentHover), p.AccentHover)}
}

func ActionShadows(cx *core.Scope) []core.BoxShadow {
	p := cx.Palette()
	return []core.BoxShadow{
		{Offset: core.Point{Y: 1}, Blur: 2, Color: p.Accent.Faded(0.30)},
		{Inset: true, Offset: core.Point{Y: 1}, Color: p.AccentText.Faded(0.24)},
	}
}

func ActionBorder(cx *core.Scope) core.Color {
	p := cx.Palette()
	if c, ok := p.Color("accent-deep"); ok {
		return c
	}
	return p.Accent
}
