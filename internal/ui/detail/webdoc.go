package detail

import (
	"fmt"
	"html"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
	"collect/internal/ui/kit"
)

func richBodyHTML(it *model.Item) string {
	if it == nil {
		return ""
	}
	if h := strings.TrimSpace(it.ExtractedHTML); h != "" {
		return h
	}
	return strings.TrimSpace(it.ContentHTML)
}

func cssColor(c core.Color) string {
	r, g, b, a := c.Components()
	ri, gi, bi := int(r*255+0.5), int(g*255+0.5), int(b*255+0.5)
	if a >= 0.999 {
		return fmt.Sprintf("#%02x%02x%02x", ri, gi, bi)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%.2f)", ri, gi, bi, a)
}

const articleLinkScript = `(function () {
  if (window.__collectLinkHook) return;
  window.__collectLinkHook = true;
  document.addEventListener('click', function (e) {
    var el = e.target;
    while (el && el.nodeType === 1 && el.tagName !== 'A') el = el.parentElement;
    if (!el || el.tagName !== 'A') return;
    var href = el.getAttribute('href') || '';
    if (href.charAt(0) === '#') return;
    e.preventDefault();
    if (window.nsgo && window.nsgo.postMessage) {
      window.nsgo.postMessage('collect-link:' + el.href);
    }
  }, true);
})();`

const richDocumentTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<style>
  :root { color-scheme: light dark; }
  * { box-sizing: border-box; }
  html, body {
    margin: 0;
    padding: 0;
    background: @@BG@@;
    color: @@TEXT@@;
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Helvetica Neue", Arial, sans-serif;
    font-size: 15px;
    line-height: 24px;
    -webkit-text-size-adjust: 100%;
  }
  body { padding: 2px 30px 38px; }
  .collect-article { max-width: 720px; margin: 0 auto; }
  .collect-article p { margin: 0 0 13px; }
  .collect-article h1 { font-size: 24px; line-height: 32px; margin: 8px 0 14px; letter-spacing: -0.2px; }
  .collect-article h2 { font-size: 20px; line-height: 28px; margin: 24px 0 10px; }
  .collect-article h3 { font-size: 17px; line-height: 24px; margin: 20px 0 8px; }
  .collect-article h4, .collect-article h5, .collect-article h6 { font-size: 15px; line-height: 22px; margin: 16px 0 6px; }
  .collect-article a { color: @@ACCENT@@; text-decoration: none; }
  .collect-article a:visited { color: @@ACCENT@@; }
  .collect-article img { max-width: 100%; height: auto; border-radius: 8px; margin: 10px auto; display: block; }
  .collect-article figure { margin: 16px 0; }
  .collect-article figcaption { font-size: 12px; line-height: 18px; color: @@MUTED@@; margin-top: 4px; }
  .collect-article ul, .collect-article ol { padding-left: 22px; margin: 8px 0 14px; }
  .collect-article li { margin: 4px 0; }
  .collect-article blockquote { margin: 14px 0; padding: 2px 0 2px 14px; border-left: 3px solid @@BORDER@@; color: @@MUTED@@; }
  .collect-article code { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 13px; background: @@SURFACE@@; padding: 1px 4px; border-radius: 4px; }
  .collect-article pre { background: @@SURFACE@@; padding: 12px; border-radius: 10px; overflow-x: auto; font-size: 12.5px; line-height: 1.5; }
  .collect-article pre code { background: transparent; padding: 0; }
  .collect-article hr { border: 0; border-top: 1px solid @@BORDER@@; margin: 20px 0; }
  .collect-article table { width: 100%; border-collapse: collapse; display: block; overflow-x: auto; margin: 10px 0 14px; font-size: 13px; }
  .collect-article th, .collect-article td { border: 1px solid @@BORDER@@; padding: 6px 8px; text-align: left; }
  .collect-article th { background: @@SURFACE@@; }
  .collect-article video, .collect-article audio { max-width: 100%; border-radius: 8px; display: block; margin: 12px auto; }
  .collect-link-card {
    display: flex; align-items: center; gap: 12px; margin: 28px 0 16px; padding: 14px;
    border: 1px solid @@BORDER@@; border-radius: 12px; color: inherit; text-decoration: none;
  }
  .collect-link-initial {
    width: 38px; height: 38px; border-radius: 9px; background: @@SURFACE@@;
    display: flex; align-items: center; justify-content: center;
    font-size: 14px; font-weight: 700; color: @@MUTED@@; flex-shrink: 0;
  }
  .collect-link-text { min-width: 0; flex: 1; display: block; }
  .collect-link-url { display: block; color: @@ACCENT@@; font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .collect-link-host { display: block; color: @@MUTED@@; font-size: 11.5px; margin-top: 2px; }
  .collect-prov {
    display: grid; grid-template-columns: max-content 1fr; gap: 8px 18px;
    border-top: 1px solid @@BORDER@@; margin-top: 18px; padding-top: 14px; font-size: 12.5px;
  }
  .collect-prov dt { color: @@MUTED@@; font-weight: 600; }
  .collect-prov dd { margin: 0; min-width: 0; word-break: break-word; }
  .collect-tags { display: flex; flex-wrap: wrap; gap: 6px; margin: 0 0 16px; }
  .collect-tag { border: 1px solid @@BORDER@@; border-radius: 999px; padding: 3px 9px; font-size: 12px; color: @@TEXT@@; background: @@SURFACE@@; }
</style>
</head>
<body>
<main class="collect-article">
@@BODY@@
@@LINK_CARD@@
@@TAGS@@
<dl class="collect-prov">
@@PROV@@
</dl>
</main>
</body>
</html>`

func buildRichDocument(it *model.Item, bodyHTML string, pal core.Palette, compact bool) string {
	var linkCard, tags, prov strings.Builder
	if it.URL != "" {
		domain := it.Domain()
		initial := "?"
		if domain != "" {
			initial = kit.DomainInitial(domain)
		}
		linkCard.WriteString(`<a class="collect-link-card" href="`)
		linkCard.WriteString(html.EscapeString(it.URL))
		linkCard.WriteString(`"><span class="collect-link-initial">`)
		linkCard.WriteString(html.EscapeString(initial))
		linkCard.WriteString(`</span><span class="collect-link-text"><span class="collect-link-url">`)
		linkCard.WriteString(html.EscapeString(it.URL))
		linkCard.WriteString(`</span><span class="collect-link-host">`)
		linkCard.WriteString(html.EscapeString(domain + " · 在浏览器中打开原文"))
		linkCard.WriteString(`</span></span></a>`)
	}
	if len(it.Tags) > 0 {
		tags.WriteString(`<div class="collect-tags">`)
		for _, tag := range it.Tags {
			tags.WriteString(`<span class="collect-tag">#`)
			tags.WriteString(html.EscapeString(tag))
			tags.WriteString(`</span>`)
		}
		tags.WriteString(`</div>`)
	}
	provRow := func(label, value string) {
		prov.WriteString(`<dt>`)
		prov.WriteString(html.EscapeString(label))
		prov.WriteString(`</dt><dd>`)
		prov.WriteString(html.EscapeString(value))
		prov.WriteString(`</dd>`)
	}
	sourceLine := it.Source.Label()
	if it.Container != "" {
		sourceLine += " · " + it.Container
	}
	provRow("来源", sourceLine)
	provRow("外部 ID", it.ExternalID)
	provRow("收藏时间（来源侧）", kit.FmtFull(it.SavedAt))
	provRow("同步时间（本机）", kit.FmtFull(it.SyncedAt))
	status := "已读"
	if it.Unread {
		status = "未读"
	}
	if it.Starred {
		status += " · 已星标"
	}
	if it.Archived() {
		status += " · 已归档"
	}
	provRow("本地状态", status)

	doc := strings.NewReplacer(
		"@@BG@@", cssColor(pal.Background),
		"@@TEXT@@", cssColor(pal.Text),
		"@@MUTED@@", cssColor(pal.TextMuted),
		"@@BORDER@@", cssColor(pal.Border),
		"@@SURFACE@@", cssColor(pal.Surface),
		"@@ACCENT@@", cssColor(pal.Accent),
		"@@BODY@@", bodyHTML,
		"@@LINK_CARD@@", linkCard.String(),
		"@@TAGS@@", tags.String(),
		"@@PROV@@", prov.String(),
	).Replace(richDocumentTemplate)
	return doc
}
