package kit

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"collect/internal/model"
	uikit "collect/internal/ui/theme"
)

// Shared small pieces. Colors always come through func() core.Color values
// from ui.ColorsOf or the theme palette, so light/dark follow the theme.

func Txt(cx *core.Scope, content string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	return core.Text{Content: content, Style: core.Style{FontSize: size, FontWeight: weight},
		StyleFunc: func() core.Style { return core.Style{Color: color()} }}
}

func Txtf(cx *core.Scope, fn func() string, size core.Points, weight core.FontWeight, color func() core.Color) core.Text {
	t := Txt(cx, "", size, weight, color)
	t.ContentFunc = fn
	return t
}

func Col(style core.Style, children ...core.Node) core.View {
	return core.View{Style: style, Children: children}
}

func RowView(style core.Style, children ...core.Node) core.View {
	style.Direction = core.Row
	return core.View{Style: style, Children: children}
}

var FillStyle = core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MinHeight: core.Pt(0)}

func Divider(cx *core.Scope) core.View {
	return core.View{StyleFunc: func() core.Style {
		return core.Style{
			Width: core.Pt(1), FlexShrink: core.NoShrink,
			Background: cx.Palette().Border,
		}
	}}
}

// sourceTile is the small colored square that marks an item's origin.
func SourceTile(cx *core.Scope, s model.Source, size core.Points) core.View {
	iconFn := IconForSource(s)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size),
				CornerRadius: size / 4,
				AlignItems:   core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink,
				Background: uikit.SourceColor(cx, s),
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

func SourceGlyphTile(cx *core.Scope, s model.Source, size core.Points) core.View {
	iconFn := IconForSource(s)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width: core.Pt(size), Height: core.Pt(size),
				CornerRadius: size / 4,
				AlignItems:   core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink,
				Background: uikit.SourceTint(cx, s),
			}
		},
		Children: []core.Node{
			core.Icon{SVG: iconFn(), StyleFunc: func() core.Style {
				return core.Style{
					Width: core.Pt(size * 0.56), Height: core.Pt(size * 0.56),
					Color: uikit.SourceColor(cx, s),
				}
			}},
		},
	}
}

var filledStar = core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11.525 2.295a.53.53 0 0 1 .95 0l2.31 4.679a2.123 2.123 0 0 0 1.595 1.16l5.166.756a.53.53 0 0 1 .294.904l-3.736 3.638a2.123 2.123 0 0 0-.611 1.878l.882 5.14a.53.53 0 0 1-.771.56l-4.618-2.428a2.122 2.122 0 0 0-1.973 0L6.396 21.01a.53.53 0 0 1-.77-.56l.881-5.139a2.122 2.122 0 0 0-.611-1.879L2.16 9.795a.53.53 0 0 1 .294-.906l5.165-.755a2.122 2.122 0 0 0 1.597-1.16z" /></svg>`))

func FilledStar() *core.SVG { return filledStar }

// lucide v0.6.0 ships no Youtube glyph; keep the brand mark inline.
var youtubeIcon = core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 17a24.12 24.12 0 0 1 0-10 2 2 0 0 1 1.4-1.4 49.56 49.56 0 0 1 16.2 0A2 2 0 0 1 21.5 7a24.12 24.12 0 0 1 0 10 2 2 0 0 1-1.4 1.4 49.55 49.55 0 0 1-16.2 0A2 2 0 0 1 2.5 17" /><path d="m10 15 5-3-5-3z" /></svg>`))

func YouTubeIcon() *core.SVG { return youtubeIcon }

func IconForSource(s model.Source) func() *core.SVG {
	switch s {
	case model.SourceTelegram:
		return lucide.Send
	case model.SourceRaindrop:
		return lucide.Droplet
	case model.SourceYouTube:
		return YouTubeIcon
	default:
		return lucide.Rss
	}
}

func IconForKind(k model.Kind) func() *core.SVG {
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

func KindLabel(k model.Kind) string {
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
func FmtWhen(t time.Time) string {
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

func FmtFull(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04")
}

func ExcerptOf(body string) string {
	body = strings.TrimSpace(body)
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	return body
}

func RowExcerpt(title, rawURL, body string) string {
	ex := ExcerptOf(body)
	if ex == "" || ex == strings.TrimSpace(title) || (rawURL != "" && ex == strings.TrimSpace(rawURL)) {
		return ""
	}
	return ex
}

func DomainInitial(domain string) string {
	for _, r := range domain {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func RowMeta(it model.Item) string {
	if d := it.Domain(); d != "" {
		return d
	}
	if len(it.Media) > 0 {
		m := it.Media[0]
		label := KindLabel(it.Kind)
		switch {
		case strings.EqualFold(m.MIME, "application/pdf"):
			label = "PDF"
		case strings.HasPrefix(m.MIME, "video/"):
			label = "视频"
		case strings.HasPrefix(m.MIME, "image/"):
			label = "图片"
		}
		if m.Width > 0 && m.Height > 0 {
			return fmt.Sprintf("%s · %d×%d", label, m.Width, m.Height)
		}
		return label
	}
	return KindLabel(it.Kind)
}

func InlinePreview(it model.Item) (src string, video bool, ok bool) {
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

func MediaMetaLabel(it model.Item) string {
	if len(it.Media) == 0 {
		return KindLabel(it.Kind)
	}
	m := it.Media[0]
	s := KindLabel(it.Kind)
	if m.MIME != "" {
		s += " · " + m.MIME
	}
	if m.Width > 0 && m.Height > 0 {
		s += fmt.Sprintf(" · %d×%d", m.Width, m.Height)
	}
	return s
}

func MediaSummaryHint(it model.Item) string {
	if _, _, ok := InlinePreview(it); ok {
		if it.Source == model.SourceYouTube {
			return "上方为 YouTube 视频封面。"
		}
		if it.Kind == model.KindLink {
			return "上方为链接预览图。"
		}
		return "上方为内联预览（Telegram 图片自动加载高清原图）。"
	}
	if it.Source == model.SourceTelegram {
		if it.Kind == model.KindVideo {
			return "缩略图在打开时自动下载（需已登录 Telegram）。"
		}
		if it.Kind == model.KindImage {
			return "高清原图在打开时自动下载（需已登录 Telegram）。"
		}
		if it.Kind == model.KindLink && len(it.Media) > 0 && strings.HasPrefix(it.Media[0].MIME, "image/") {
			return "链接预览图在打开时自动下载（需已登录 Telegram）。"
		}
	}
	return "该媒体暂无内联预览。"
}

func DetailParagraphs(title, rawURL, body string) []string {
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

func SearchInput(cx *core.Scope, ref *core.Ref, query func() string, setQuery func(string), setEditing func(bool)) core.Node {
	return ui.Input{
		Ref:         ref,
		TestID:      "search",
		Placeholder: "搜索标题与正文",
		Value:       query,
		OnChange:    setQuery,
		OnFocus:     func() { setEditing(true) },
		OnBlur:      func() { setEditing(false) },
	}
}
