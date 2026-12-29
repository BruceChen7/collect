package rss

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/go-shiori/dom"
	"golang.org/x/net/html"

	"collect/internal/model"
)

// ArticleExtractor fetches one linked page and extracts its readable text.
type ArticleExtractor struct {
	HTTP              *http.Client
	AllowPrivateHosts bool
	clientOnce        sync.Once
	client            *http.Client
}

type ExtractedArticle struct {
	Text string
	HTML string
}

func (e *ArticleExtractor) Extract(ctx context.Context, rawURL string) (string, error) {
	article, err := e.ExtractArticle(ctx, rawURL)
	return article.Text, err
}

func (e *ArticleExtractor) ExtractArticle(ctx context.Context, rawURL string) (ExtractedArticle, error) {
	return extractArticleContent(ctx, e.httpClient(), rawURL)
}

func (e *ArticleExtractor) httpClient() *http.Client {
	e.clientOnce.Do(func() {
		e.client = clientForArticle(e.HTTP, e.AllowPrivateHosts)
	})
	return e.client
}

var articleURLField = regexp.MustCompile(`(?i)Article URL:\s*(https?://[^\s]+)`)

func FullTextURL(it model.Item) string {
	if m := articleURLField.FindStringSubmatch(it.Body); len(m) == 2 {
		return strings.TrimRight(m[1], `.,;:!?)]}"'`)
	}
	if strings.HasPrefix(it.URL, "http://") || strings.HasPrefix(it.URL, "https://") {
		return it.URL
	}
	return ""
}

func NeedsFullText(it model.Item) bool {
	if it.Source != model.SourceRSS || it.Kind != model.KindArticle || it.HTMLChecked || it.ExtractedHTML != "" {
		return false
	}
	rawURL := FullTextURL(it)
	return rawURL != "" && !isVideoPageURL(rawURL)
}

func isVideoPageURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "youtu.be" {
		return true
	}
	for _, suffix := range []string{"youtube.com", "youtube-nocookie.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func ApplyExtracted(it model.Item, extracted ExtractedArticle) (model.Item, bool) {
	text := strings.TrimSpace(extracted.Text)
	htmlOut := strings.TrimSpace(extracted.HTML)
	if text == "" && htmlOut != "" {
		text = HTMLToText(htmlOut)
	}
	bodyChanged := false
	if text != "" && len(text) > len(strings.TrimSpace(it.Body)) {
		it.Body = text
		if htmlOut != "" {
			it.ExtractedHTML = htmlOut
		}
		it.FullText = true
		bodyChanged = true
	}
	flagsChanged := false
	if !it.FullTextChecked {
		it.FullTextChecked = true
		flagsChanged = true
	}
	if !it.HTMLChecked {
		it.HTMLChecked = true
		flagsChanged = true
	}
	return it, bodyChanged || flagsChanged
}

var (
	blockElements = map[string]bool{
		"address": true, "article": true, "aside": true, "blockquote": true, "body": true,
		"br": true, "dd": true, "div": true, "dl": true, "dt": true, "figcaption": true,
		"figure": true, "footer": true, "h1": true, "h2": true, "h3": true, "h4": true,
		"h5": true, "h6": true, "header": true, "hr": true, "li": true, "main": true,
		"nav": true, "ol": true, "p": true, "pre": true, "section": true, "table": true,
		"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true, "tr": true,
		"ul": true,
	}
	skippedElements = map[string]bool{
		"head": true, "noscript": true, "script": true, "style": true, "svg": true, "template": true,
	}
)

func nodeTextBlocks(root *html.Node) string {
	if root == nil {
		return ""
	}
	var blocks []string
	var buf strings.Builder
	flush := func() {
		if s := strings.Join(strings.Fields(buf.String()), " "); s != "" {
			blocks = append(blocks, s)
		}
		buf.Reset()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			buf.WriteString(n.Data)
			return
		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			if skippedElements[tag] {
				return
			}
			if blockElements[tag] {
				flush()
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				flush()
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	flush()
	return strings.Join(blocks, "\n\n")
}

func lineTextBlocks(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	blocks := make([]string, 0, len(lines))
	for _, line := range lines {
		if s := strings.Join(strings.Fields(line), " "); s != "" {
			blocks = append(blocks, s)
		}
	}
	return strings.Join(blocks, "\n\n")
}

func pruneHiddenElements(root *html.Node) {
	for c := root.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && isHiddenElement(c) {
			root.RemoveChild(c)
		} else {
			pruneHiddenElements(c)
		}
		c = next
	}
}

func isHiddenElement(n *html.Node) bool {
	var styleRaw string
	for _, a := range n.Attr {
		switch strings.ToLower(a.Key) {
		case "hidden":
			return true
		case "style":
			styleRaw = a.Val
		}
	}
	if styleRaw == "" {
		return false
	}
	style := parseInlineStyle(styleRaw)
	if style["display"] == "none" {
		return true
	}
	if visibility := style["visibility"]; visibility == "hidden" || visibility == "collapse" {
		return true
	}
	return isClippedZeroBox(n, style)
}

func parseInlineStyle(raw string) map[string]string {
	out := map[string]string{}
	for _, decl := range strings.Split(raw, ";") {
		key, val, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.ToLower(strings.TrimSpace(val))
		val = strings.TrimSpace(strings.TrimSuffix(val, "!important"))
		if key != "" {
			out[key] = val
		}
	}
	return out
}

var inlineNonReplacedElements = map[string]bool{
	"a": true, "abbr": true, "b": true, "bdi": true, "bdo": true, "cite": true, "code": true,
	"data": true, "dfn": true, "em": true, "i": true, "kbd": true, "mark": true, "q": true,
	"s": true, "samp": true, "small": true, "span": true, "strong": true, "sub": true,
	"sup": true, "time": true, "u": true, "var": true,
}

func isClippedZeroBox(n *html.Node, style map[string]string) bool {
	if !isZeroCSSLength(style["width"]) || !isZeroCSSLength(style["height"]) {
		return false
	}
	display := style["display"]
	if inlineNonReplacedElements[strings.ToLower(n.Data)] && (display == "" || display == "inline") {
		return false
	}
	clipped := func(v string) bool { return v == "hidden" || v == "clip" }
	if clipped(style["overflow"]) {
		return true
	}
	return clipped(style["overflow-x"]) && clipped(style["overflow-y"])
}

func isZeroCSSLength(raw string) bool {
	raw = strings.TrimSpace(raw)
	i := 0
	for i < len(raw) && ((raw[i] >= '0' && raw[i] <= '9') || raw[i] == '+' || raw[i] == '-' || raw[i] == '.') {
		i++
	}
	if i == 0 {
		return false
	}
	n, err := strconv.ParseFloat(raw[:i], 64)
	if err != nil || n != 0 {
		return false
	}
	switch strings.TrimSpace(raw[i:]) {
	case "", "px", "em", "rem", "%", "pt", "pc", "in", "cm", "mm", "vw", "vh", "vmin", "vmax", "ch", "ex":
		return true
	}
	return false
}

func articleText(art readability.Article) string {
	if blocks := nodeTextBlocks(art.Node); blocks != "" {
		return blocks
	}
	var buf strings.Builder
	if err := art.RenderText(&buf); err != nil {
		return ""
	}
	return lineTextBlocks(buf.String())
}

func isBlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func restrictedDialContext(dialer *net.Dialer) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if ip, perr := netip.ParseAddr(host); perr == nil {
			if isBlockedIP(ip) {
				return nil, fmt.Errorf("blocked non-public address %s", host)
			}
			return dialer.DialContext(ctx, network, address)
		}
		lookupNet := "ip"
		if network == "tcp4" {
			lookupNet = "ip4"
		} else if network == "tcp6" {
			lookupNet = "ip6"
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, lookupNet, host)
		if err != nil {
			return nil, err
		}
		var dialErr error
		for _, ip := range ips {
			if isBlockedIP(ip) {
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			dialErr = err
		}
		if dialErr != nil {
			return nil, dialErr
		}
		return nil, fmt.Errorf("blocked non-public address for %s", host)
	}
}

func clientForArticle(base *http.Client, allowPrivate bool) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	clone := *base
	if !allowPrivate {
		var tr *http.Transport
		if ht, ok := base.Transport.(*http.Transport); ok && ht != nil {
			tr = ht.Clone()
		} else if base.Transport == nil {
			tr = http.DefaultTransport.(*http.Transport).Clone()
		}
		if tr != nil {
			tr.DialContext = restrictedDialContext(&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second})
			tr.MaxIdleConns = 8
			tr.MaxIdleConnsPerHost = 4
			tr.MaxConnsPerHost = 4
			tr.IdleConnTimeout = 30 * time.Second
			clone.Transport = tr
		}
	}
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("stopped after 5 redirects")
		}
		if !strings.EqualFold(req.URL.Scheme, "http") && !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("blocked redirect scheme %q", req.URL.Scheme)
		}
		return nil
	}
	return &clone
}

func extractArticleContent(ctx context.Context, client *http.Client, rawURL string) (ExtractedArticle, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ExtractedArticle{}, err
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return ExtractedArticle{}, fmt.Errorf("blocked article scheme %q", u.Scheme)
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ExtractedArticle{}, err
	}
	req.Header.Set("User-Agent", "collect/0.1 rss-reader (+local-first collector)")
	resp, err := client.Do(req)
	if err != nil {
		return ExtractedArticle{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ExtractedArticle{}, fmt.Errorf("article %s: %s", rawURL, resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mt := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
		if mt != "text/html" && mt != "application/xhtml+xml" {
			return ExtractedArticle{}, fmt.Errorf("article %s: unexpected content type %q", rawURL, ct)
		}
	}
	doc, err := dom.Parse(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ExtractedArticle{}, err
	}
	pruneHiddenElements(doc)
	parser := readability.NewParser()
	art, err := parser.ParseAndMutate(doc, u)
	if err != nil {
		return ExtractedArticle{}, err
	}
	text := strings.TrimSpace(articleText(art))
	var rawHTML strings.Builder
	if err := art.RenderHTML(&rawHTML); err != nil {
		return ExtractedArticle{Text: text}, nil
	}
	htmlOut := SanitizeHTML(rawHTML.String(), rawURL)
	if text == "" && htmlOut != "" {
		text = HTMLToText(htmlOut)
	}
	return ExtractedArticle{Text: text, HTML: htmlOut}, nil
}
