package x

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"collect/internal/model"
	source "collect/internal/sources/sourceutil"
)

type LinkPreview struct {
	Title  string
	Body   string
	Author string
	URL    string
	Media  *model.Media
}

func (p LinkPreview) Empty() bool {
	return p.Title == "" && p.Body == "" && p.Author == "" && p.URL == "" && p.Media == nil
}

var (
	xStatusURLPattern = regexp.MustCompile(`(?i)^https?://(?:www\.|mobile\.)?(?:x\.com|twitter\.com|fxtwitter\.com|fixupx\.com|fixvx\.com|vxtwitter\.com)/(?:i/web|([A-Za-z0-9_]{1,20}))/status/(\d+)`)
	xParagraphPattern = regexp.MustCompile(`(?s)<p[^>]*>(.*?)</p>`)
	xTagPattern       = regexp.MustCompile(`<[^>]*>`)
	xBreakPattern     = regexp.MustCompile(`(?i)<br\s*/?>`)

	xSyndicationBase = "https://cdn.syndication.twimg.com"
	xOEmbedBase      = "https://publish.twitter.com"
)

func ParseXStatusURL(raw string) (canonical, handle, id string, ok bool) {
	m := xStatusURLPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", "", "", false
	}
	handle = strings.TrimSpace(m[1])
	id = m[2]
	if handle == "" {
		handle = "i"
	}
	return xCanonicalURL(handle, id), handle, id, true
}

func IsXStatusURL(raw string) bool {
	_, _, _, ok := ParseXStatusURL(raw)
	return ok
}

func xCanonicalURL(handle, id string) string {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if handle == "" || strings.EqualFold(handle, "web") {
		handle = "i"
	}
	return "https://x.com/" + handle + "/status/" + id
}

func NeedsXPreview(it model.Item) bool {
	if it.Source != model.SourceTelegram || it.Kind != model.KindLink {
		return false
	}
	if !IsXStatusURL(it.URL) {
		return false
	}
	title := strings.TrimSpace(it.Title)
	return title == "" || title == strings.TrimSpace(it.URL)
}

func ApplyXPreview(it model.Item, p LinkPreview) (model.Item, bool) {
	if p.Empty() {
		return it, false
	}
	before := it
	oldTitle := strings.TrimSpace(it.Title)
	oldURL := strings.TrimSpace(it.URL)
	oldBody := strings.TrimSpace(it.Body)
	bare := oldTitle == "" || oldTitle == oldURL
	if p.URL != "" {
		it.URL = p.URL
	}
	if p.Author != "" && (bare || it.Author == "") {
		it.Author = p.Author
	}
	if bare {
		if p.Title != "" {
			it.Title = source.Trunc(p.Title, 120)
		}
		if p.Body != "" {
			it.Body = p.Body
		} else if oldBody == oldURL {
			it.Body = ""
		}
	}
	if p.Media != nil && len(it.Media) == 0 {
		m := *p.Media
		if m.MIME == "" {
			m.MIME = "image/jpeg"
		}
		it.Media = []model.Media{m}
	}
	changed := it.Title != before.Title || it.Body != before.Body || it.URL != before.URL || it.Author != before.Author
	if !changed && len(it.Media) != len(before.Media) {
		changed = true
	}
	if !changed && len(it.Media) > 0 && len(before.Media) > 0 && it.Media[0] != before.Media[0] {
		changed = true
	}
	return it, changed
}

func FetchXPreview(ctx context.Context, client *http.Client, rawURL string) (LinkPreview, error) {
	canonical, handle, id, ok := ParseXStatusURL(rawURL)
	if !ok {
		return LinkPreview{}, fmt.Errorf("x: not a status URL")
	}
	if client == nil {
		client = http.DefaultClient
	}
	p, err := fetchXSyndication(ctx, client, handle, id)
	if err == nil && !p.Empty() {
		return p, nil
	}
	p2, err2 := fetchXOEmbed(ctx, client, canonical, handle, id)
	if err2 == nil && !p2.Empty() {
		return p2, nil
	}
	if err != nil {
		return LinkPreview{}, err
	}
	if err2 != nil {
		return LinkPreview{}, err2
	}
	return LinkPreview{}, fmt.Errorf("x: empty preview")
}

func xGet(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 collect/0.1")
	req.Header.Set("Accept", "application/json, text/html")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("x preview: %s", resp.Status)
	}
	return data, nil
}

type xTweetResult struct {
	Text      string `json:"text"`
	NoteTweet *struct {
		Text string `json:"text"`
	} `json:"note_tweet"`
	User struct {
		Name       string `json:"name"`
		ScreenName string `json:"screen_name"`
	} `json:"user"`
	Entities struct {
		URLs []struct {
			URL         string `json:"url"`
			ExpandedURL string `json:"expanded_url"`
		} `json:"urls"`
		Media []struct {
			URL string `json:"url"`
		} `json:"media"`
	} `json:"entities"`
	MediaDetails []xMediaDetail `json:"mediaDetails"`
	Photos       []struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"photos"`
	Card struct {
		BindingValues map[string]xCardBinding `json:"binding_values"`
	} `json:"card"`
}

type xMediaDetail struct {
	Type          string `json:"type"`
	MediaURLHTTPS string `json:"media_url_https"`
	OriginalInfo  struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"original_info"`
}

type xCardBinding struct {
	StringValue string `json:"string_value"`
	ImageValue  *struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"image_value"`
}

func fetchXSyndication(ctx context.Context, client *http.Client, handle, id string) (LinkPreview, error) {
	endpoint := xSyndicationBase + "/tweet-result?id=" + url.QueryEscape(id) + "&lang=en&token=x"
	data, err := xGet(ctx, client, endpoint)
	if err != nil {
		return LinkPreview{}, err
	}
	return parseXSyndication(data, handle, id)
}

func parseXSyndication(data []byte, handle, id string) (LinkPreview, error) {
	var tweet xTweetResult
	if err := json.Unmarshal(data, &tweet); err != nil {
		return LinkPreview{}, fmt.Errorf("x: decode syndication: %w", err)
	}
	text := tweet.Text
	if tweet.NoteTweet != nil && strings.TrimSpace(tweet.NoteTweet.Text) != "" {
		text = tweet.NoteTweet.Text
	}
	text = cleanTweetText(text, tweet)
	cardTitle, cardDescription := xCardText(tweet)
	if text == "" {
		text = cardTitle
		if cardDescription != "" {
			if text != "" {
				text += "\n\n"
			}
			text += cardDescription
		}
	}
	author := formatXAuthor(tweet.User.Name, tweet.User.ScreenName)
	canonicalHandle := handle
	if strings.TrimSpace(tweet.User.ScreenName) != "" {
		canonicalHandle = tweet.User.ScreenName
	}
	canonical := xCanonicalURL(canonicalHandle, id)
	media := xMediaFromSyndication(tweet)
	if text == "" && author == "" && media == nil {
		return LinkPreview{}, fmt.Errorf("x: empty syndication result")
	}
	title := author
	if title == "" {
		title = source.Trunc(source.FirstLine(text), 120)
	}
	if title == "" {
		title = canonical
	}
	return LinkPreview{
		Title:  title,
		Body:   text,
		Author: author,
		URL:    canonical,
		Media:  media,
	}, nil
}

func cleanTweetText(text string, tweet xTweetResult) string {
	type replacement struct{ from, to string }
	var replacements []replacement
	for _, media := range tweet.Entities.Media {
		if media.URL != "" {
			replacements = append(replacements, replacement{media.URL, ""})
		}
	}
	for _, link := range tweet.Entities.URLs {
		if link.URL == "" {
			continue
		}
		to := link.ExpandedURL
		if to == "" {
			to = link.URL
		}
		replacements = append(replacements, replacement{link.URL, to})
	}
	sort.Slice(replacements, func(i, j int) bool {
		return len(replacements[i].from) > len(replacements[j].from)
	})
	for _, r := range replacements {
		text = strings.ReplaceAll(text, r.from, r.to)
	}
	text = html.UnescapeString(text)
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	text = strings.Join(lines, "\n")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(text)
}

func xCardText(tweet xTweetResult) (title, description string) {
	title = strings.TrimSpace(tweet.Card.BindingValues["title"].StringValue)
	description = strings.TrimSpace(tweet.Card.BindingValues["description"].StringValue)
	return title, description
}

func formatXAuthor(name, handle string) string {
	name = strings.TrimSpace(name)
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	switch {
	case name != "" && handle != "":
		return name + " (@" + handle + ")"
	case handle != "":
		return "@" + handle
	default:
		return name
	}
}

func xImageMIME(raw string) string {
	u, err := url.Parse(raw)
	if err == nil {
		switch {
		case strings.EqualFold(u.Query().Get("format"), "png") || strings.HasSuffix(strings.ToLower(u.Path), ".png"):
			return "image/png"
		case strings.EqualFold(u.Query().Get("format"), "webp") || strings.HasSuffix(strings.ToLower(u.Path), ".webp"):
			return "image/webp"
		case strings.EqualFold(u.Query().Get("format"), "gif") || strings.HasSuffix(strings.ToLower(u.Path), ".gif"):
			return "image/gif"
		}
	}
	return "image/jpeg"
}

func xMediaFromSyndication(tweet xTweetResult) *model.Media {
	for _, m := range tweet.MediaDetails {
		if m.MediaURLHTTPS == "" {
			continue
		}
		return &model.Media{
			URL:    m.MediaURLHTTPS,
			MIME:   xImageMIME(m.MediaURLHTTPS),
			Width:  m.OriginalInfo.Width,
			Height: m.OriginalInfo.Height,
		}
	}
	for _, p := range tweet.Photos {
		if p.URL == "" {
			continue
		}
		return &model.Media{URL: p.URL, MIME: xImageMIME(p.URL), Width: p.Width, Height: p.Height}
	}
	type image struct {
		url           string
		width, height int
	}
	var best image
	for _, key := range []string{
		"photo_image_full_size_large",
		"photo_image_full_size",
		"summary_photo_image_large",
		"thumbnail_image",
		"summary_photo_image",
	} {
		binding, ok := tweet.Card.BindingValues[key]
		if ok && binding.ImageValue != nil && binding.ImageValue.URL != "" {
			return &model.Media{
				URL:    binding.ImageValue.URL,
				MIME:   xImageMIME(binding.ImageValue.URL),
				Width:  binding.ImageValue.Width,
				Height: binding.ImageValue.Height,
			}
		}
	}
	keys := make([]string, 0, len(tweet.Card.BindingValues))
	for key := range tweet.Card.BindingValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		binding := tweet.Card.BindingValues[key]
		if binding.ImageValue == nil || binding.ImageValue.URL == "" {
			continue
		}
		area := binding.ImageValue.Width * binding.ImageValue.Height
		if best.url == "" || area > best.width*best.height {
			best = image{binding.ImageValue.URL, binding.ImageValue.Width, binding.ImageValue.Height}
		}
	}
	if best.url != "" {
		return &model.Media{URL: best.url, MIME: xImageMIME(best.url), Width: best.width, Height: best.height}
	}
	return nil
}

type xOEmbed struct {
	AuthorName string `json:"author_name"`
	AuthorURL  string `json:"author_url"`
	HTML       string `json:"html"`
}

func fetchXOEmbed(ctx context.Context, client *http.Client, canonical, handle, id string) (LinkPreview, error) {
	endpoint := xOEmbedBase + "/oembed?url=" + url.QueryEscape(canonical) + "&omit_script=1&dnt=true"
	data, err := xGet(ctx, client, endpoint)
	if err != nil {
		return LinkPreview{}, err
	}
	return parseXOEmbed(data, handle, id)
}

func parseXOEmbed(data []byte, handle, id string) (LinkPreview, error) {
	var oembed xOEmbed
	if err := json.Unmarshal(data, &oembed); err != nil {
		return LinkPreview{}, fmt.Errorf("x: decode oembed: %w", err)
	}
	text := ""
	if m := xParagraphPattern.FindStringSubmatch(oembed.HTML); len(m) > 1 {
		body := xBreakPattern.ReplaceAllString(m[1], "\n")
		body = xTagPattern.ReplaceAllString(body, "")
		text = strings.TrimSpace(html.UnescapeString(body))
	}
	authorHandle := handle
	if oembed.AuthorURL != "" {
		if u, err := url.Parse(oembed.AuthorURL); err == nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) > 0 && parts[len(parts)-1] != "" {
				authorHandle = parts[len(parts)-1]
			}
		}
	}
	author := formatXAuthor(oembed.AuthorName, authorHandle)
	canonical := xCanonicalURL(authorHandle, id)
	title := author
	if title == "" {
		title = source.Trunc(source.FirstLine(text), 120)
	}
	if title == "" && text == "" {
		return LinkPreview{}, fmt.Errorf("x: empty oembed result")
	}
	return LinkPreview{Title: title, Body: text, Author: author, URL: canonical}, nil
}
