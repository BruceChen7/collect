package mcpserver

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"collect/internal/model"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 100
	defaultBodyChars   = 20000
	maxBodyChars       = 200000
	maxSnippetRunes    = 280
)

type SearchQuery struct {
	Query   string
	Source  string
	Tag     string
	Starred *bool
	Unread  *bool
	Limit   int
	Offset  int
}

type SearchItem struct {
	Key       string    `json:"key"`
	Source    string    `json:"source"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	URL       string    `json:"url,omitempty"`
	Author    string    `json:"author,omitempty"`
	Container string    `json:"container,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	Excerpt   string    `json:"excerpt,omitempty"`
	Starred   bool      `json:"starred"`
	Unread    bool      `json:"unread"`
	SavedAt   time.Time `json:"saved_at"`
}

type SearchResult struct {
	Total   int          `json:"total"`
	Count   int          `json:"count"`
	Offset  int          `json:"offset"`
	HasMore bool         `json:"has_more"`
	Items   []SearchItem `json:"items"`
}

func normalizeSearchQuery(q SearchQuery) (SearchQuery, error) {
	q.Query = strings.TrimSpace(q.Query)
	q.Source = strings.ToLower(strings.TrimSpace(q.Source))
	switch model.Source(q.Source) {
	case "", model.SourceTelegram, model.SourceRaindrop, model.SourceRSS, model.SourceYouTube:
	default:
		return q, fmt.Errorf("unknown source %q: use telegram, raindrop, rss or youtube", q.Source)
	}
	q.Tag = strings.TrimSpace(q.Tag)
	if q.Limit == 0 {
		q.Limit = defaultSearchLimit
	}
	if q.Limit < 0 || q.Limit > maxSearchLimit {
		return q, fmt.Errorf("limit must be between 0 and %d", maxSearchLimit)
	}
	if q.Offset < 0 {
		return q, fmt.Errorf("offset must be >= 0")
	}
	return q, nil
}

func searchItems(items []model.Item, bodies []string, q SearchQuery) SearchResult {
	res, _ := searchItemsContext(context.Background(), items, bodies, q)
	return res
}

func searchItemsContext(ctx context.Context, items []model.Item, bodies []string, q SearchQuery) (SearchResult, error) {
	query := strings.ToLower(strings.TrimSpace(q.Query))
	terms := strings.Fields(query)
	fold := needsUnicodeFold(terms)
	type match struct {
		item  model.Item
		body  string
		score int
	}
	matches := make([]match, 0)
	for i, it := range items {
		if i&63 == 0 {
			if err := ctx.Err(); err != nil {
				return SearchResult{}, err
			}
		}
		if !matchesFilters(it, q) {
			continue
		}
		body := bodyAt(items, bodies, i)
		score := 1
		if len(terms) > 0 {
			var ok bool
			score, ok = scoreItem(it, body, terms, query, fold)
			if !ok {
				continue
			}
		}
		matches = append(matches, match{item: it, body: body, score: score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if !matches[i].item.SavedAt.Equal(matches[j].item.SavedAt) {
			return matches[i].item.SavedAt.After(matches[j].item.SavedAt)
		}
		return matches[i].item.Key() < matches[j].item.Key()
	})
	total := len(matches)
	result := SearchResult{Total: total, Offset: q.Offset, Items: make([]SearchItem, 0)}
	if q.Offset >= total {
		return result, nil
	}
	end := total
	if q.Limit > 0 && q.Offset+q.Limit < end {
		end = q.Offset + q.Limit
	}
	for _, m := range matches[q.Offset:end] {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		result.Items = append(result.Items, summarize(m.item, m.body, terms, fold))
	}
	result.Count = len(result.Items)
	result.HasMore = end < total
	return result, nil
}

func matchesFilters(it model.Item, q SearchQuery) bool {
	if q.Source != "" && string(it.Source) != q.Source {
		return false
	}
	if q.Starred != nil && it.Starred != *q.Starred {
		return false
	}
	if q.Unread != nil && it.Unread != *q.Unread {
		return false
	}
	if q.Tag != "" && !hasTag(it.Tags, q.Tag) {
		return false
	}
	return true
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), want) {
			return true
		}
	}
	return false
}

func scoreItem(it model.Item, body string, terms []string, query string, fold bool) (int, bool) {
	score := 0
	for _, term := range terms {
		switch {
		case containsFold(it.Title, term, fold):
			score += 40
		case string(it.Source) == term || strings.EqualFold(it.Source.Label(), term):
			score += 15
		case containsFold(it.Author, term, fold) || containsFold(it.Container, term, fold) || tagsContainFold(it.Tags, term, fold):
			score += 20
		case containsFold(it.URL, term, fold):
			score += 10
		case containsFold(body, term, fold):
			score += 5
		default:
			return 0, false
		}
	}
	if len(terms) > 1 {
		if containsFold(it.Title, query, fold) {
			score += 30
		} else if containsFold(body, query, fold) {
			score += 5
		}
	}
	if it.Starred {
		score++
	}
	return score, true
}

func tagsContainFold(tags []string, lowerNeedle string, fold bool) bool {
	for _, tag := range tags {
		if containsFold(tag, lowerNeedle, fold) {
			return true
		}
	}
	return false
}

func bodyAt(items []model.Item, bodies []string, i int) string {
	if bodies != nil && i < len(bodies) {
		return bodies[i]
	}
	return items[i].Body
}

func summarize(it model.Item, body string, terms []string, fold bool) SearchItem {
	out := SearchItem{
		Key:       it.Key(),
		Source:    string(it.Source),
		Kind:      string(it.Kind),
		Title:     it.Title,
		URL:       it.URL,
		Author:    it.Author,
		Container: it.Container,
		Excerpt:   makeSnippet(body, terms, fold, maxSnippetRunes),
		Starred:   it.Starred,
		Unread:    it.Unread,
		SavedAt:   it.SavedAt,
	}
	if len(it.Tags) > 0 {
		out.Tags = append([]string(nil), it.Tags...)
	}
	return out
}

func makeSnippet(body string, terms []string, fold bool, maxRunes int) string {
	if body == "" {
		return ""
	}
	start, end := 0, len(body)
	first, firstLen := -1, 0
	for _, term := range terms {
		idx := foldIndex(body, term, fold)
		if idx >= 0 && (first < 0 || idx < first) {
			first, firstLen = idx, len(term)
		}
	}
	if first >= 0 {
		start = first - 120
		if start < 0 {
			start = 0
		}
		for start > 0 && !utf8.RuneStart(body[start]) {
			start--
		}
		end = first + firstLen + 240
		if end > len(body) {
			end = len(body)
		}
		for end < len(body) && !utf8.RuneStart(body[end]) {
			end++
		}
	}
	raw := strings.Join(strings.Fields(body[start:end]), " ")
	text, clipped := truncateRunes(raw, maxRunes)
	if text == "" {
		return ""
	}
	if start > 0 {
		text = "…" + text
	}
	if end < len(body) || clipped {
		text += "…"
	}
	return text
}

func truncateRunes(s string, max int) (string, bool) {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s, false
	}
	i := 0
	for idx := range s {
		if i == max {
			return s[:idx], true
		}
		i++
	}
	return s, false
}

func sliceBody(body string, offset, max int) (string, int, bool) {
	total := utf8.RuneCountInString(body)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return "", total, false
	}
	start := runeOffsetBytes(body, offset)
	stop := offset + max
	if stop >= total {
		return body[start:], total, false
	}
	return body[start:runeOffsetBytes(body, stop)], total, true
}

func runeOffsetBytes(s string, n int) int {
	if n <= 0 {
		return 0
	}
	i := 0
	for idx := range s {
		if i == n {
			return idx
		}
		i++
	}
	return len(s)
}

func needsUnicodeFold(terms []string) bool {
	for _, term := range terms {
		nonASCII, cased := false, false
		for _, r := range term {
			if r >= 0x80 {
				nonASCII = true
			}
			if unicode.ToUpper(r) != unicode.ToLower(r) {
				cased = true
			}
		}
		if nonASCII && cased {
			return true
		}
	}
	return false
}

func containsFold(haystack, lowerNeedle string, fold bool) bool {
	if lowerNeedle == "" {
		return true
	}
	return foldIndex(haystack, lowerNeedle, fold) >= 0
}

func foldIndex(haystack, lowerNeedle string, fold bool) int {
	if lowerNeedle == "" {
		return -1
	}
	if idx := strings.Index(haystack, lowerNeedle); idx >= 0 {
		return idx
	}
	if fold {
		return strings.Index(strings.ToLower(haystack), lowerNeedle)
	}
	if !isASCII(lowerNeedle) {
		return -1
	}
	last := len(haystack) - len(lowerNeedle)
	for i := 0; i <= last; i++ {
		if asciiLower(haystack[i]) != lowerNeedle[0] {
			continue
		}
		j := 1
		for ; j < len(lowerNeedle); j++ {
			if asciiLower(haystack[i+j]) != lowerNeedle[j] {
				break
			}
		}
		if j == len(lowerNeedle) {
			return i
		}
	}
	return -1
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
