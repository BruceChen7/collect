package rss

import (
	stdhtml "html"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

var allowedElements = map[string]bool{
	"a": true, "abbr": true, "article": true, "aside": true, "audio": true, "b": true,
	"blockquote": true, "br": true, "caption": true, "cite": true, "code": true, "col": true,
	"colgroup": true, "dd": true, "del": true, "details": true, "div": true, "dl": true,
	"dt": true, "em": true, "figcaption": true, "figure": true, "footer": true, "h1": true,
	"h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hr": true,
	"i": true, "img": true, "ins": true, "kbd": true, "li": true, "main": true, "mark": true,
	"ol": true, "p": true, "pre": true, "q": true, "s": true, "samp": true, "section": true,
	"small": true, "source": true, "span": true, "strong": true, "sub": true, "summary": true,
	"sup": true, "table": true, "tbody": true, "td": true, "tfoot": true, "th": true,
	"thead": true, "time": true, "tr": true, "u": true, "ul": true, "var": true, "video": true,
	"math": true, "mrow": true, "mi": true, "mn": true, "mo": true, "ms": true, "mtext": true,
	"mfrac": true, "msqrt": true, "mroot": true, "msub": true, "msup": true, "msubsup": true,
	"munder": true, "mover": true, "munderover": true, "mtable": true, "mtr": true, "mtd": true,
	"mspace": true, "semantics": true, "annotation": true,
}

var droppedElements = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "iframe": true,
	"object": true, "embed": true, "svg": true, "canvas": true, "form": true, "input": true,
	"button": true, "select": true, "textarea": true, "link": true, "meta": true, "base": true,
	"head": true, "title": true,
}

var globalAttributes = map[string]bool{
	"title": true, "lang": true, "dir": true,
}

var mathAttributes = map[string]bool{
	"xmlns": true, "display": true, "mathvariant": true, "stretchy": true, "fence": true,
	"separator": true, "lspace": true, "rspace": true, "accent": true, "accentunder": true,
	"columnalign": true, "rowalign": true, "columnspacing": true, "rowspacing": true,
	"columnspan": true, "rowspan": true, "linethickness": true, "scriptlevel": true,
	"displaystyle": true, "movablelimits": true, "largeop": true, "minsize": true,
	"maxsize": true, "symmetric": true, "width": true, "height": true, "depth": true,
	"voffset": true, "encoding": true, "close": true, "open": true, "separators": true,
}

var tagAttributes = map[string]map[string]bool{
	"a":          {"href": true},
	"img":        {"src": true, "alt": true, "width": true, "height": true, "loading": true},
	"video":      {"src": true, "poster": true, "width": true, "height": true, "preload": true, "loop": true, "muted": true, "playsinline": true, "controls": true},
	"audio":      {"src": true, "preload": true, "loop": true, "muted": true, "controls": true},
	"source":     {"src": true, "type": true, "media": true},
	"td":         {"colspan": true, "rowspan": true},
	"th":         {"colspan": true, "rowspan": true, "scope": true},
	"ol":         {"start": true, "type": true},
	"li":         {"value": true},
	"col":        {"span": true},
	"colgroup":   {"span": true},
	"details":    {"open": true},
	"time":       {"datetime": true},
	"blockquote": {"cite": true},
	"del":        {"cite": true, "datetime": true},
	"ins":        {"cite": true, "datetime": true},
	"q":          {"cite": true},
}

var mathTags = map[string]bool{
	"math": true, "mrow": true, "mi": true, "mn": true, "mo": true, "ms": true,
	"mtext": true, "mfrac": true, "msqrt": true, "mroot": true, "msub": true,
	"msup": true, "msubsup": true, "munder": true, "mover": true, "munderover": true,
	"mtable": true, "mtr": true, "mtd": true, "mspace": true, "semantics": true,
	"annotation": true,
}

func SanitizeHTML(raw, baseURL string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return ""
	}
	var base *url.URL
	if baseURL != "" {
		base, _ = url.Parse(baseURL)
	}
	body := findElement(doc, "body")
	if body == nil {
		return ""
	}
	var buf strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		for _, n := range sanitizeNodes(c, base) {
			_ = html.Render(&buf, n)
		}
	}
	return strings.TrimSpace(buf.String())
}

func findElement(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := findElement(c, tag); got != nil {
			return got
		}
	}
	return nil
}

func sanitizeNodes(n *html.Node, base *url.URL) []*html.Node {
	switch n.Type {
	case html.TextNode:
		return []*html.Node{{Type: html.TextNode, Data: n.Data}}
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if droppedElements[tag] {
			return nil
		}
		if !allowedElements[tag] {
			var out []*html.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				out = append(out, sanitizeNodes(c, base)...)
			}
			return out
		}
		node := &html.Node{Type: html.ElementNode, Data: tag, DataAtom: n.DataAtom, Namespace: n.Namespace}
		rawAttrs := attributeMap(n)
		if tag == "img" {
			promoteLazyImage(rawAttrs)
		}
		keys := make([]string, 0, len(rawAttrs))
		for k := range rawAttrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if !attributeAllowed(tag, key) {
				continue
			}
			val := strings.TrimSpace(rawAttrs[key])
			switch key {
			case "href", "cite", "src", "poster":
				val = cleanURL(val, base, tag == "img")
				if key == "href" && val == "" {
					continue
				}
			}
			node.Attr = append(node.Attr, html.Attribute{Key: key, Val: val})
		}
		if tag == "a" {
			node.Attr = setAttr(node.Attr, "rel", "noopener noreferrer nofollow")
		}
		if tag == "img" {
			node.Attr = setAttr(node.Attr, "referrerpolicy", "no-referrer")
		}
		if tag == "video" || tag == "audio" {
			node.Attr = setAttr(node.Attr, "controls", "")
			node.Attr = removeAttr(node.Attr, "autoplay")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			for _, child := range sanitizeNodes(c, base) {
				node.AppendChild(child)
			}
		}
		return []*html.Node{node}
	}
	return nil
}

func attributeMap(n *html.Node) map[string]string {
	out := make(map[string]string, len(n.Attr))
	for _, a := range n.Attr {
		out[strings.ToLower(a.Key)] = a.Val
	}
	return out
}

func promoteLazyImage(attrs map[string]string) {
	src := strings.TrimSpace(attrs["src"])
	if src != "" && !strings.HasPrefix(strings.ToLower(src), "data:") {
		return
	}
	for _, key := range []string{"data-src", "data-original", "data-actualsrc", "data-lazy-src"} {
		if v := strings.TrimSpace(attrs[key]); v != "" {
			attrs["src"] = v
			return
		}
	}
	for _, key := range []string{"data-srcset", "srcset"} {
		if ss := strings.TrimSpace(attrs[key]); ss != "" {
			first := strings.TrimSpace(strings.Split(ss, ",")[0])
			if fields := strings.Fields(first); len(fields) > 0 {
				attrs["src"] = fields[0]
				return
			}
		}
	}
}

func attributeAllowed(tag, key string) bool {
	if strings.HasPrefix(key, "on") || key == "style" || key == "class" || key == "id" {
		return false
	}
	if globalAttributes[key] {
		return true
	}
	if mathTags[tag] && mathAttributes[key] {
		return true
	}
	if attrs := tagAttributes[tag]; attrs != nil && attrs[key] {
		return true
	}
	return false
}

func cleanURL(raw string, base *url.URL, imageDataOK bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") || strings.HasPrefix(lower, "file:") {
		return ""
	}
	if strings.HasPrefix(raw, "#") {
		return raw
	}
	if strings.HasPrefix(lower, "data:") {
		if imageDataOK {
			for _, prefix := range []string{"data:image/png;", "data:image/jpeg;", "data:image/gif;", "data:image/webp;", "data:image/avif;"} {
				if strings.HasPrefix(lower, prefix) {
					return raw
				}
			}
		}
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if !u.IsAbs() && base != nil {
		u = base.ResolveReference(u)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.String()
	case "mailto", "tel":
		if !imageDataOK {
			return u.String()
		}
	}
	return ""
}

func setAttr(attrs []html.Attribute, key, val string) []html.Attribute {
	for i := range attrs {
		if strings.EqualFold(attrs[i].Key, key) {
			attrs[i].Val = val
			return attrs
		}
	}
	return append(attrs, html.Attribute{Key: key, Val: val})
}

func removeAttr(attrs []html.Attribute, key string) []html.Attribute {
	out := attrs[:0]
	for _, a := range attrs {
		if !strings.EqualFold(a.Key, key) {
			out = append(out, a)
		}
	}
	return out
}

func HTMLToText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(nodeTextBlocks(doc))
}

func TextToHTML(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	parts := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n")
	var buf strings.Builder
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		escaped := stdhtml.EscapeString(p)
		escaped = strings.ReplaceAll(escaped, "\n", "<br>")
		buf.WriteString("<p>")
		buf.WriteString(escaped)
		buf.WriteString("</p>")
	}
	return buf.String()
}
