package sources

import (
	"context"
	"encoding/json"
	"encoding/xml"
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

	"github.com/go-shiori/go-readability"

	"collect/internal/model"
)

// Feed is one subscribed feed plus its conditional-request state. The caller
// persists ETag/LastModified between polls.
type Feed struct {
	URL          string
	Title        string
	ETag         string
	LastModified string
}

// RSS polls feeds directly: no feed-reader backend. It speaks RSS 2.0, Atom
// and JSON Feed, sends conditional GETs, and treats 304 as "nothing new".
type RSS struct {
	HTTP              *http.Client
	ExtractFullText   bool
	AllowPrivateHosts bool
}

func (a *RSS) Source() model.Source { return model.SourceRSS }

// Fetch retrieves one feed and updates its validators. A 304 returns no
// items and no error.
func (a *RSS) Fetch(ctx context.Context, f *Feed) ([]model.Item, error) {
	client := a.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "collect/0.1 rss-reader (+local-first collector)")
	if f.ETag != "" {
		req.Header.Set("If-None-Match", f.ETag)
	}
	if f.LastModified != "" {
		req.Header.Set("If-Modified-Since", f.LastModified)
	}
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/feed+json, application/xml, text/xml")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rss %s: %w", f.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rss %s: %s", f.URL, resp.Status)
	}
	if et := resp.Header.Get("ETag"); et != "" {
		f.ETag = et
	}
	if lm := resp.Header.Get("Last-Modified"); lm != "" {
		f.LastModified = lm
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	items, err := ParseFeed(data, f.Title, f.URL)
	if err != nil {
		return nil, err
	}
	if a.ExtractFullText {
		a.extractFullTexts(ctx, client, items)
	}
	return items, nil
}

// ParseFeed decodes one feed document (RSS 2.0, Atom, or JSON Feed) into
// items. feedTitle falls back to the document's own title when empty.
func ParseFeed(data []byte, feedTitle, feedURL string) ([]model.Item, error) {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "{") {
		return parseJSONFeed(data, feedTitle, feedURL)
	}
	if items, ok := tryRSS(data, feedTitle, feedURL); ok {
		return items, nil
	}
	if items, ok := tryAtom(data, feedTitle, feedURL); ok {
		return items, nil
	}
	return nil, fmt.Errorf("rss: unrecognized feed format (expected RSS, Atom, or JSON Feed)")
}

type rssDoc struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Title string `xml:"title"`
		Items []struct {
			Title       string   `xml:"title"`
			Link        string   `xml:"link"`
			GUID        string   `xml:"guid"`
			Description string   `xml:"description"`
			Encoded     string   `xml:"encoded"`
			PubDate     string   `xml:"pubDate"`
			Author      string   `xml:"author"`
			Categories  []string `xml:"category"`
		} `xml:"item"`
	} `xml:"channel"`
}

func tryRSS(data []byte, feedTitle, feedURL string) ([]model.Item, bool) {
	var doc rssDoc
	if err := xml.Unmarshal(data, &doc); err != nil || doc.Channel.Title == "" && len(doc.Channel.Items) == 0 {
		return nil, false
	}
	title := feedTitle
	if title == "" {
		title = doc.Channel.Title
	}
	now := time.Now()
	items := make([]model.Item, 0, len(doc.Channel.Items))
	for _, ri := range doc.Channel.Items {
		id := ri.GUID
		if id == "" {
			id = ri.Link
		}
		if id == "" {
			continue
		}
		body := stripHTML(firstNonEmpty(ri.Encoded, ri.Description))
		items = append(items, model.Item{
			Source:     model.SourceRSS,
			ExternalID: id,
			Kind:       model.KindArticle,
			Title:      firstNonEmpty(ri.Title, ri.Link),
			Body:       body,
			URL:        ri.Link,
			Author:     ri.Author,
			Tags:       ri.Categories,
			Container:  title,
			Unread:     true,
			SavedAt:    parseFeedTime(ri.PubDate),
			SyncedAt:   now,
		})
	}
	return items, true
}

type atomDoc struct {
	XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string   `xml:"title"`
	Entries []struct {
		Title     string `xml:"title"`
		ID        string `xml:"id"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
		Updated   string `xml:"updated"`
		Published string `xml:"published"`
		Author    struct {
			Name string `xml:"name"`
		} `xml:"author"`
		Links []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Categories []struct {
			Term string `xml:"term,attr"`
		} `xml:"category"`
	} `xml:"entry"`
}

func tryAtom(data []byte, feedTitle, feedURL string) ([]model.Item, bool) {
	var doc atomDoc
	if err := xml.Unmarshal(data, &doc); err != nil || len(doc.Entries) == 0 {
		return nil, false
	}
	title := feedTitle
	if title == "" {
		title = doc.Title
	}
	now := time.Now()
	items := make([]model.Item, 0, len(doc.Entries))
	for _, e := range doc.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		id := firstNonEmpty(e.ID, link)
		if id == "" {
			continue
		}
		tags := make([]string, 0, len(e.Categories))
		for _, c := range e.Categories {
			tags = append(tags, c.Term)
		}
		when := firstNonEmpty(e.Published, e.Updated)
		items = append(items, model.Item{
			Source:     model.SourceRSS,
			ExternalID: id,
			Kind:       model.KindArticle,
			Title:      firstNonEmpty(e.Title, link),
			Body:       stripHTML(firstNonEmpty(e.Content, e.Summary)),
			URL:        link,
			Author:     e.Author.Name,
			Tags:       tags,
			Container:  title,
			Unread:     true,
			SavedAt:    parseFeedTime(when),
			SyncedAt:   now,
		})
	}
	return items, true
}

func parseJSONFeed(data []byte, feedTitle, feedURL string) ([]model.Item, error) {
	var doc struct {
		Title string `json:"title"`
		Items []struct {
			ID            string   `json:"id"`
			URL           string   `json:"url"`
			Title         string   `json:"title"`
			ContentText   string   `json:"content_text"`
			ContentHTML   string   `json:"content_html"`
			DatePublished string   `json:"date_published"`
			Tags          []string `json:"tags"`
			Authors       []struct {
				Name string `json:"name"`
			} `json:"authors"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("rss: decode JSON feed: %w", err)
	}
	title := feedTitle
	if title == "" {
		title = doc.Title
	}
	now := time.Now()
	items := make([]model.Item, 0, len(doc.Items))
	for _, ji := range doc.Items {
		id := firstNonEmpty(ji.ID, ji.URL)
		if id == "" {
			continue
		}
		author := ""
		if len(ji.Authors) > 0 {
			author = ji.Authors[0].Name
		}
		body := ji.ContentText
		if body == "" {
			body = stripHTML(ji.ContentHTML)
		}
		items = append(items, model.Item{
			Source:     model.SourceRSS,
			ExternalID: id,
			Kind:       model.KindArticle,
			Title:      firstNonEmpty(ji.Title, ji.URL),
			Body:       body,
			URL:        ji.URL,
			Author:     author,
			Tags:       ji.Tags,
			Container:  title,
			Unread:     true,
			SavedAt:    parseFeedTime(ji.DatePublished),
			SyncedAt:   now,
		})
	}
	return items, nil
}

type opmlOutline struct {
	Text    string `xml:"text,attr"`
	Title   string `xml:"title,attr,omitempty"`
	Type    string `xml:"type,attr"`
	XMLURL  string `xml:"xmlUrl,attr"`
	HTMLURL string `xml:"htmlUrl,attr,omitempty"`
}

type opmlDoc struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Head    struct {
		Title string `xml:"title"`
	} `xml:"head"`
	Body struct {
		Outlines []opmlOutline `xml:"outline"`
	} `xml:"body"`
}

func BuildOPML(feeds []Feed) []byte {
	var doc opmlDoc
	doc.Version = "1.0"
	doc.Head.Title = "Collect subscriptions"
	for _, f := range feeds {
		title := f.Title
		if title == "" {
			title = f.URL
		}
		doc.Body.Outlines = append(doc.Body.Outlines, opmlOutline{
			Text: title, Title: f.Title, Type: "rss", XMLURL: f.URL,
		})
	}
	data, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return []byte(xml.Header)
	}
	return append([]byte(xml.Header), data...)
}

// ParseOPML collects every outline carrying an xmlUrl attribute, at any
// nesting depth (subscription exports nest outlines under group outlines).
func ParseOPML(data []byte) ([]Feed, error) {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	var feeds []Feed
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, fmt.Errorf("opml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "outline" {
			continue
		}
		attrs := map[string]string{}
		for _, a := range se.Attr {
			attrs[a.Name.Local] = a.Value
		}
		if url := attrs["xmlUrl"]; url != "" {
			feeds = append(feeds, Feed{URL: url, Title: firstNonEmpty(attrs["title"], attrs["text"], url)})
		}
	}
	return feeds, nil
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

// stripHTML removes markup for plain-text bodies generated from feed HTML.
func stripHTML(s string) string {
	s = htmlTag.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&#39;", "'")
	return strings.Join(strings.Fields(s), " ")
}

func parseFeedTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{
		time.RFC1123Z, time.RFC1123,
		"Mon, 02 Jan 2006 15:04:05 -0700",
		time.RFC3339Nano, time.RFC3339,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (a *RSS) extractFullTexts(ctx context.Context, client *http.Client, items []model.Item) {
	done := 0
	for i := range items {
		if done >= 10 {
			break
		}
		if len(items[i].Body) >= 600 || !strings.HasPrefix(items[i].URL, "http") {
			continue
		}
		done++
		actx, cancel := context.WithTimeout(ctx, 15*time.Second)
		text, err := extractArticleText(actx, clientForArticle(client, a.AllowPrivateHosts), items[i].URL)
		cancel()
		if err == nil && len(text) > len(items[i].Body) {
			items[i].Body = text
		}
	}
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
		ips, err := net.DefaultResolver.LookupNetIP(ctx, network, host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if isBlockedIP(ip) {
				continue
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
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

func extractArticleText(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("blocked article scheme %q", u.Scheme)
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "collect/0.1 rss-reader (+local-first collector)")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("article %s: %s", rawURL, resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mt := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
		if mt != "text/html" && mt != "application/xhtml+xml" {
			return "", fmt.Errorf("article %s: unexpected content type %q", rawURL, ct)
		}
	}
	art, err := readability.FromReader(io.LimitReader(resp.Body, 4<<20), u)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(art.TextContent)
	if text == "" {
		text = stripHTML(art.Content)
	}
	return text, nil
}
