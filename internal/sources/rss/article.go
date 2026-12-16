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
	"strings"
	"time"

	"codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"

	"collect/internal/model"
)

// ArticleExtractor fetches one linked page and extracts its readable text.
type ArticleExtractor struct {
	HTTP              *http.Client
	AllowPrivateHosts bool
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
	client := e.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	return extractArticleContent(ctx, clientForArticle(client, e.AllowPrivateHosts), rawURL)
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
	return FullTextURL(it) != ""
}

func ApplyExtracted(it model.Item, extracted ExtractedArticle) (model.Item, bool) {
	text := strings.TrimSpace(extracted.Text)
	htmlOut := strings.TrimSpace(extracted.HTML)
	if text == "" && htmlOut != "" {
		text = HTMLToText(htmlOut)
	}
	if text == "" {
		return it, false
	}
	if len(text) <= len(strings.TrimSpace(it.Body)) {
		changed := false
		if !it.FullTextChecked {
			it.FullTextChecked = true
			changed = true
		}
		if !it.HTMLChecked {
			it.HTMLChecked = true
			changed = true
		}
		return it, changed
	}
	it.Body = text
	if htmlOut != "" {
		it.ExtractedHTML = htmlOut
	}
	it.FullText = true
	it.FullTextChecked = true
	it.HTMLChecked = true
	return it, true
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
	art, err := readability.FromReader(io.LimitReader(resp.Body, 4<<20), u)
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
