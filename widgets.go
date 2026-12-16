package main

import (
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
)

// Shared small pieces. Colors always come through func() core.Color values
// from ui.ColorsOf or the theme palette, so light/dark follow the theme.

func txt(cx *core.Scope, content string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	return ui.Text(content, size, weight, color)
}

func txtf(cx *core.Scope, fn func() string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	return ui.Textf(fn, size, weight, color)
}

func col(style core.Style, children ...core.Node) core.View {
	return core.View{Style: style, Children: children}
}

func rowView(style core.Style, children ...core.Node) core.View {
	style.Direction = core.Row
	return core.View{Style: style, Children: children}
}

var fillStyle = core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MinHeight: core.Pt(0)}

func divider(cx *core.Scope) core.View {
	return core.View{StyleFunc: func() core.Style {
		return core.Style{
			Width: core.Pt(1), FlexShrink: core.NoShrink,
			Background: cx.Palette().Border,
		}
	}}
}

// sourceTile is the small colored square that marks an item's origin.
func sourceTile(cx *core.Scope, s model.Source, size core.Points) core.View {
	iconFn := iconForSource(s)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size),
				CornerRadius: size / 4,
				AlignItems:   core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink,
				Background: sourceColor(cx, s),
			}
		},
		Children: []core.Node{
			core.Icon{SVG: iconFn(), Style: core.Style{
				Width: core.Pt(size * 0.62), Height: core.Pt(size * 0.62),
				Color: core.RGB(0xFFFFFF),
			}},
		},
	}
}

func iconForSource(s model.Source) func() *core.SVG {
	switch s {
	case model.SourceTelegram:
		return lucide.Send
	case model.SourceRaindrop:
		return lucide.Droplet
	default:
		return lucide.Rss
	}
}

func iconForKind(k model.Kind) func() *core.SVG {
	switch k {
	case model.KindImage:
		return lucide.Image
	case model.KindVideo:
		return lucide.Play
	case model.KindFile, model.KindArticle:
		return lucide.FileText
	case model.KindText:
		return lucide.Send
	default:
		return lucide.Link2
	}
}

func kindLabel(k model.Kind) string {
	switch k {
	case model.KindArticle:
		return "文章"
	case model.KindImage:
		return "图片"
	case model.KindVideo:
		return "视频"
	case model.KindFile:
		return "文件"
	case model.KindText:
		return "消息"
	default:
		return "链接"
	}
}

// fmtWhen renders a compact Chinese timestamp for list rows.
func fmtWhen(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("01-02")
	}
	return t.Format("2006-01-02")
}

func fmtFull(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04")
}

func excerptOf(body string) string {
	body = strings.TrimSpace(body)
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	return body
}

func rowExcerpt(title, rawURL, body string) string {
	ex := excerptOf(body)
	if ex == "" || ex == strings.TrimSpace(title) || (rawURL != "" && ex == strings.TrimSpace(rawURL)) {
		return ""
	}
	return ex
}

func domainInitial(domain string) string {
	for _, r := range domain {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func rowThumbAvailable(it model.Item) bool {
	if len(it.Media) == 0 {
		return false
	}
	m := it.Media[0]
	if m.LocalPath != "" {
		return true
	}
	if it.Source != model.SourceTelegram {
		return false
	}
	return strings.HasPrefix(m.URL, "http://") || strings.HasPrefix(m.URL, "https://")
}

func domainLabel(it model.Item) string {
	if d := it.Domain(); d != "" {
		return d
	}
	return it.Container
}
