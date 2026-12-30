package rss

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"collect/internal/model"
)

const (
	rssMaxFeedBytes    = 16 << 20
	rssMaxItemsPerFeed = 100
	rssKnownStopRun    = 1
	atomNamespace      = "http://www.w3.org/2005/Atom"
)

type feedStop struct {
	known func(string) bool
	run   int
}

func newFeedStop(known func(string) bool) *feedStop {
	if known == nil {
		return nil
	}
	return &feedStop{known: known}
}

func (s *feedStop) hit(id string) bool {
	if s == nil || s.known == nil {
		return false
	}
	if s.known(id) {
		s.run++
		return s.run >= rssKnownStopRun
	}
	s.run = 0
	return false
}

func (s *feedStop) knownID(id string) bool {
	if s == nil || s.known == nil {
		return false
	}
	id = strings.TrimSpace(id)
	return id != "" && s.known(id)
}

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
	HTTP *http.Client
}

func (a *RSS) Source() model.Source { return model.SourceRSS }

// Fetch retrieves one feed and updates its validators. A 304 returns no
// items and no error.
func (a *RSS) Fetch(ctx context.Context, f *Feed) ([]model.Item, error) {
	return a.fetch(ctx, f, nil)
}

// FetchIncremental fetches a feed, stopping early once several consecutive
// items are already known. Feeds are usually newest-first, so this skips the
// unchanged tail instead of downloading the whole history on every poll.
func (a *RSS) FetchIncremental(ctx context.Context, f *Feed, known func(externalID string) bool) ([]model.Item, error) {
	return a.fetch(ctx, f, known)
}

func (a *RSS) fetch(ctx context.Context, f *Feed, known func(string) bool) ([]model.Item, error) {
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
	br := bufio.NewReader(resp.Body)
	first, err := peekFeedByte(br)
	if err != nil {
		return nil, err
	}
	if first == '{' {
		data, err := io.ReadAll(io.LimitReader(br, rssMaxFeedBytes))
		if err != nil {
			return nil, err
		}
		return parseJSONFeed(data, f.Title, f.URL)
	}
	dec := xml.NewDecoder(io.LimitReader(br, rssMaxFeedBytes))
	items, ok := decodeXMLFeed(dec, f.Title, f.URL, newFeedStop(known))
	if !ok {
		return nil, fmt.Errorf("rss: unrecognized feed format (expected RSS, Atom, or JSON Feed)")
	}
	return items, nil
}

func peekFeedByte(r *bufio.Reader) (byte, error) {
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		}
		if err := r.UnreadByte(); err != nil {
			return 0, err
		}
		return b, nil
	}
}

// ParseFeed decodes one feed document (RSS 2.0, Atom, or JSON Feed) into
// items. feedTitle falls back to the document's own title when empty.
func ParseFeed(data []byte, feedTitle, feedURL string) ([]model.Item, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return parseJSONFeed(data, feedTitle, feedURL)
	}
	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	if items, ok := decodeXMLFeed(dec, feedTitle, feedURL, nil); ok {
		return items, nil
	}
	return nil, fmt.Errorf("rss: unrecognized feed format (expected RSS, Atom, or JSON Feed)")
}

func decodeXMLFeed(dec *xml.Decoder, feedTitle, feedURL string, stop *feedStop) ([]model.Item, bool) {
	root, err := nextXMLElement(dec)
	if err != nil {
		return nil, false
	}
	switch {
	case root.Name.Local == "rss":
		return parseRSSRoot(dec, root, feedTitle, feedURL, stop)
	case root.Name.Local == "feed" && root.Name.Space == atomNamespace:
		return parseAtomRoot(dec, root, feedTitle, feedURL, stop)
	default:
		return nil, false
	}
}

type rssItemDoc struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	GUID        string   `xml:"guid"`
	Description string   `xml:"description"`
	Encoded     string   `xml:"encoded"`
	PubDate     string   `xml:"pubDate"`
	Author      string   `xml:"author"`
	Categories  []string `xml:"category"`
}

func nextXMLElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se, nil
		}
	}
}

func rssItemFromDoc(ri rssItemDoc, title, feedURL string, now time.Time) (model.Item, bool) {
	link := resolveFeedLink(feedURL, ri.Link)
	id := ri.GUID
	if id == "" {
		id = link
	}
	if id == "" {
		return model.Item{}, false
	}
	base := link
	if base == "" {
		base = feedURL
	}
	contentHTML, body := sanitizeFeedHTML(ri.Encoded, base)
	fullText := body != ""
	if !fullText {
		contentHTML, body = sanitizeFeedHTML(ri.Description, base)
	}
	return model.Item{
		Source:      model.SourceRSS,
		ExternalID:  id,
		Kind:        model.KindArticle,
		Title:       firstNonEmpty(ri.Title, link),
		Body:        body,
		ContentHTML: contentHTML,
		FullText:    fullText,
		HTMLChecked: fullText,
		URL:         link,
		Author:      ri.Author,
		Tags:        ri.Categories,
		Container:   title,
		FeedURL:     feedURL,
		Unread:      true,
		SavedAt:     parseFeedTime(ri.PubDate),
		SyncedAt:    now,
	}, true
}

func parseRSSItemStream(dec *xml.Decoder, start xml.StartElement, feedURL string, stop *feedStop) (rssItemDoc, bool, bool) {
	var doc rssItemDoc
	known := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return doc, false, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				if err := dec.DecodeElement(&doc.Title, &t); err != nil {
					return doc, false, false
				}
			case "link":
				var raw string
				if err := dec.DecodeElement(&raw, &t); err != nil {
					return doc, false, false
				}
				doc.Link = raw
				if strings.TrimSpace(doc.GUID) == "" {
					known = stop.knownID(resolveFeedLink(feedURL, raw))
				}
			case "guid":
				if err := dec.DecodeElement(&doc.GUID, &t); err != nil {
					return doc, false, false
				}
				if strings.TrimSpace(doc.GUID) != "" {
					known = stop.knownID(doc.GUID)
				}
			case "description":
				if err := dec.DecodeElement(&doc.Description, &t); err != nil {
					return doc, false, false
				}
			case "encoded":
				if known {
					return doc, true, true
				}
				if err := dec.DecodeElement(&doc.Encoded, &t); err != nil {
					return doc, false, false
				}
			case "pubDate":
				if err := dec.DecodeElement(&doc.PubDate, &t); err != nil {
					return doc, false, false
				}
			case "author":
				if err := dec.DecodeElement(&doc.Author, &t); err != nil {
					return doc, false, false
				}
			case "category":
				var category string
				if err := dec.DecodeElement(&category, &t); err != nil {
					return doc, false, false
				}
				doc.Categories = append(doc.Categories, category)
			default:
				if err := dec.Skip(); err != nil {
					return doc, false, false
				}
			}
		case xml.EndElement:
			if t.Name == start.Name {
				return doc, false, true
			}
		}
	}
}

func parseRSSChannel(dec *xml.Decoder, feedTitle, feedURL string, now time.Time, stop *feedStop) ([]model.Item, string, bool, bool, bool) {
	title := ""
	items := make([]model.Item, 0)
	hasItem := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, "", false, false, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				var raw string
				if err := dec.DecodeElement(&raw, &t); err != nil {
					return nil, "", false, false, false
				}
				if title == "" {
					title = raw
				}
			case "item":
				hasItem = true
				ri, earlyStopped, ok := parseRSSItemStream(dec, t, feedURL, stop)
				if !ok {
					return nil, "", false, false, false
				}
				if earlyStopped {
					return items, title, hasItem, true, true
				}
				container := feedTitle
				if container == "" {
					container = title
				}
				if it, ok := rssItemFromDoc(ri, container, feedURL, now); ok {
					items = append(items, it)
					if stop.hit(it.ExternalID) || len(items) >= rssMaxItemsPerFeed {
						return items, title, hasItem, true, true
					}
				}
			default:
				if err := dec.Skip(); err != nil {
					return nil, "", false, false, false
				}
			}
		case xml.EndElement:
			if t.Name.Local == "channel" {
				if feedTitle == "" && title != "" {
					for i := range items {
						items[i].Container = title
					}
				}
				return items, title, hasItem, false, true
			}
		}
	}
}

func parseRSSRoot(dec *xml.Decoder, root xml.StartElement, feedTitle, feedURL string, stop *feedStop) ([]model.Item, bool) {
	now := time.Now()
	var items []model.Item
	title := ""
	hasItem := false
	hasChannel := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "channel" {
				if err := dec.Skip(); err != nil {
					return nil, false
				}
				continue
			}
			parsed, channelTitle, channelHasItem, stopped, ok := parseRSSChannel(dec, feedTitle, feedURL, now, stop)
			if !ok {
				return nil, false
			}
			hasChannel = true
			items = parsed
			title = channelTitle
			hasItem = channelHasItem
			if stopped {
				if feedTitle == "" && title != "" {
					for i := range items {
						items[i].Container = title
					}
				}
				return items, true
			}
		case xml.EndElement:
			if t.Name == root.Name {
				if !hasChannel || title == "" && !hasItem {
					return nil, false
				}
				return items, true
			}
		}
	}
}

type atomEntryDoc struct {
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
}

func atomItemFromDoc(e atomEntryDoc, title, feedURL string, now time.Time) (model.Item, bool) {
	link := ""
	for _, l := range e.Links {
		if l.Rel == "" || l.Rel == "alternate" {
			link = resolveFeedLink(feedURL, l.Href)
			break
		}
	}
	id := firstNonEmpty(e.ID, link)
	if id == "" {
		return model.Item{}, false
	}
	tags := make([]string, 0, len(e.Categories))
	for _, c := range e.Categories {
		tags = append(tags, c.Term)
	}
	when := firstNonEmpty(e.Published, e.Updated)
	base := link
	if base == "" {
		base = feedURL
	}
	contentHTML, body := sanitizeFeedHTML(e.Content, base)
	fullText := body != ""
	if !fullText {
		contentHTML, body = sanitizeFeedHTML(e.Summary, base)
	}
	return model.Item{
		Source:      model.SourceRSS,
		ExternalID:  id,
		Kind:        model.KindArticle,
		Title:       firstNonEmpty(e.Title, link),
		Body:        body,
		ContentHTML: contentHTML,
		FullText:    fullText,
		HTMLChecked: fullText,
		URL:         link,
		Author:      e.Author.Name,
		Tags:        tags,
		Container:   title,
		FeedURL:     feedURL,
		Unread:      true,
		SavedAt:     parseFeedTime(when),
		SyncedAt:    now,
	}, true
}

func parseAtomEntryStream(dec *xml.Decoder, start xml.StartElement, feedURL string, stop *feedStop) (atomEntryDoc, bool, bool) {
	var e atomEntryDoc
	known := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return e, false, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				if err := dec.DecodeElement(&e.Title, &t); err != nil {
					return e, false, false
				}
			case "id":
				if err := dec.DecodeElement(&e.ID, &t); err != nil {
					return e, false, false
				}
				if strings.TrimSpace(e.ID) != "" {
					known = stop.knownID(e.ID)
				}
			case "link":
				var link struct {
					Rel  string `xml:"rel,attr"`
					Href string `xml:"href,attr"`
				}
				if err := dec.DecodeElement(&link, &t); err != nil {
					return e, false, false
				}
				e.Links = append(e.Links, struct {
					Rel  string `xml:"rel,attr"`
					Href string `xml:"href,attr"`
				}{Rel: link.Rel, Href: link.Href})
				if strings.TrimSpace(e.ID) == "" && (link.Rel == "" || link.Rel == "alternate") {
					known = stop.knownID(resolveFeedLink(feedURL, link.Href))
				}
			case "summary":
				if known {
					return e, true, true
				}
				if err := dec.DecodeElement(&e.Summary, &t); err != nil {
					return e, false, false
				}
			case "content":
				if known {
					return e, true, true
				}
				if err := dec.DecodeElement(&e.Content, &t); err != nil {
					return e, false, false
				}
			case "updated":
				if err := dec.DecodeElement(&e.Updated, &t); err != nil {
					return e, false, false
				}
			case "published":
				if err := dec.DecodeElement(&e.Published, &t); err != nil {
					return e, false, false
				}
			case "author":
				var author struct {
					Name string `xml:"name"`
				}
				if err := dec.DecodeElement(&author, &t); err != nil {
					return e, false, false
				}
				e.Author.Name = author.Name
			case "category":
				var category struct {
					Term string `xml:"term,attr"`
				}
				if err := dec.DecodeElement(&category, &t); err != nil {
					return e, false, false
				}
				e.Categories = append(e.Categories, struct {
					Term string `xml:"term,attr"`
				}{Term: category.Term})
			default:
				if err := dec.Skip(); err != nil {
					return e, false, false
				}
			}
		case xml.EndElement:
			if t.Name == start.Name {
				return e, false, true
			}
		}
	}
}

func parseAtomRoot(dec *xml.Decoder, root xml.StartElement, feedTitle, feedURL string, stop *feedStop) ([]model.Item, bool) {
	now := time.Now()
	docTitle := ""
	items := make([]model.Item, 0)
	hasEntry := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				var raw string
				if err := dec.DecodeElement(&raw, &t); err != nil {
					return nil, false
				}
				if docTitle == "" {
					docTitle = raw
				}
			case "entry":
				hasEntry = true
				e, earlyStopped, ok := parseAtomEntryStream(dec, t, feedURL, stop)
				if !ok {
					return nil, false
				}
				if earlyStopped {
					if feedTitle == "" && docTitle != "" {
						for i := range items {
							items[i].Container = docTitle
						}
					}
					return items, true
				}
				title := feedTitle
				if title == "" {
					title = docTitle
				}
				if it, ok := atomItemFromDoc(e, title, feedURL, now); ok {
					items = append(items, it)
					if stop.hit(it.ExternalID) || len(items) >= rssMaxItemsPerFeed {
						if feedTitle == "" && docTitle != "" {
							for i := range items {
								items[i].Container = docTitle
							}
						}
						return items, true
					}
				}
			default:
				if err := dec.Skip(); err != nil {
					return nil, false
				}
			}
		case xml.EndElement:
			if t.Name == root.Name {
				if !hasEntry {
					return nil, false
				}
				if feedTitle == "" && docTitle != "" {
					for i := range items {
						items[i].Container = docTitle
					}
				}
				return items, true
			}
		}
	}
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
			Summary       string   `json:"summary"`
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
		link := resolveFeedLink(feedURL, ji.URL)
		id := firstNonEmpty(ji.ID, link)
		if id == "" {
			continue
		}
		author := ""
		if len(ji.Authors) > 0 {
			author = ji.Authors[0].Name
		}
		base := link
		if base == "" {
			base = feedURL
		}
		var contentHTML, body string
		fullText := strings.TrimSpace(ji.ContentText) != ""
		if fullText {
			body = strings.TrimSpace(ji.ContentText)
			contentHTML = TextToHTML(ji.ContentText)
		} else {
			contentHTML, body = sanitizeFeedHTML(ji.ContentHTML, base)
			fullText = body != ""
		}
		if !fullText {
			contentHTML, body = sanitizeFeedHTML(ji.Summary, base)
		}
		items = append(items, model.Item{
			Source:      model.SourceRSS,
			ExternalID:  id,
			Kind:        model.KindArticle,
			Title:       firstNonEmpty(ji.Title, link),
			Body:        body,
			ContentHTML: contentHTML,
			FullText:    fullText,
			HTMLChecked: fullText,
			URL:         link,
			Author:      author,
			Tags:        ji.Tags,
			Container:   title,
			FeedURL:     feedURL,
			Unread:      true,
			SavedAt:     parseFeedTime(ji.DatePublished),
			SyncedAt:    now,
		})
		if len(items) >= rssMaxItemsPerFeed {
			break
		}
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
	dec := xml.NewDecoder(bytes.NewReader(data))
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

func sanitizeFeedHTML(raw, base string) (string, string) {
	if strings.TrimSpace(raw) == "" {
		return "", ""
	}
	htmlOut := SanitizeHTML(raw, base)
	return htmlOut, HTMLToText(htmlOut)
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

func resolveFeedLink(feedURL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || feedURL == "" {
		return raw
	}
	base, err := url.Parse(feedURL)
	if err != nil {
		return raw
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return base.ResolveReference(ref).String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
