package mcpserver

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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

// bodyReader supplies item bodies during a search. Readers are not shared
// between goroutines; the string returned by Body may be a temporary view and
// must not outlive the next call on the same reader.
type bodyReader interface {
	Body(i int) string
	Release()
}

type searchSource interface {
	Len() int
	Filtered(i int, q SearchQuery) bool
	Score(i int, body string, terms []string, query string, fold bool) (int, bool)
	Summary(i int, body string, terms []string, fold bool) SearchItem
	Before(i, j int) bool
}

type sliceBodyReader struct {
	items  []model.Item
	bodies []string
}

func (r *sliceBodyReader) Body(i int) string {
	if r.bodies != nil && i < len(r.bodies) {
		return r.bodies[i]
	}
	return r.items[i].Body
}

func (r *sliceBodyReader) Release() {}

type sliceSource struct {
	items []model.Item
}

func (s sliceSource) Len() int { return len(s.items) }

func (s sliceSource) Filtered(i int, q SearchQuery) bool {
	return matchesFilters(s.items[i], q)
}

func (s sliceSource) Score(i int, body string, terms []string, query string, fold bool) (int, bool) {
	return scoreItem(s.items[i], body, terms, query, fold)
}

func (s sliceSource) Summary(i int, body string, terms []string, fold bool) SearchItem {
	return summarize(s.items[i], body, terms, fold)
}

func (s sliceSource) Before(i, j int) bool {
	a, b := s.items[i], s.items[j]
	if !a.SavedAt.Equal(b.SavedAt) {
		return a.SavedAt.After(b.SavedAt)
	}
	return lessItemKey(a, b)
}

func searchItemsContext(ctx context.Context, items []model.Item, bodies []string, q SearchQuery) (SearchResult, error) {
	return runSearch(ctx, sliceSource{items: items}, q, func() bodyReader {
		return &sliceBodyReader{items: items, bodies: bodies}
	})
}

func runSearch(ctx context.Context, src searchSource, q SearchQuery, newReader func() bodyReader) (SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	query := strings.ToLower(strings.TrimSpace(q.Query))
	terms := strings.Fields(query)
	fold := needsUnicodeFold(terms)
	order, err := scanMatches(ctx, src, q, terms, query, fold, newReader)
	if err != nil {
		return SearchResult{}, err
	}
	total := len(order)
	result := SearchResult{Total: total, Offset: q.Offset, Items: make([]SearchItem, 0)}
	if q.Offset >= total {
		return result, nil
	}
	end := total
	if q.Limit > 0 && q.Offset+q.Limit < end {
		end = q.Offset + q.Limit
	}
	reader := newReader()
	defer reader.Release()
	for _, idx := range order[q.Offset:end] {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		i := int(idx)
		result.Items = append(result.Items, src.Summary(i, reader.Body(i), terms, fold))
	}
	result.Count = len(result.Items)
	result.HasMore = end < total
	return result, nil
}

func scanMatches(ctx context.Context, src searchSource, q SearchQuery, terms []string, query string, fold bool, newReader func() bodyReader) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	itemCount := src.Len()
	if itemCount == 0 {
		return nil, nil
	}
	scores := make([]int32, itemCount)
	if len(terms) == 0 {
		for i := range itemCount {
			if i&63 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if src.Filtered(i, q) {
				scores[i] = 1
			}
		}
	} else {
		workers := min(runtime.GOMAXPROCS(0), 8, itemCount)
		var next atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				reader := newReader()
				defer reader.Release()
				for {
					if ctx.Err() != nil {
						return
					}
					i := int(next.Add(1) - 1)
					if i >= itemCount {
						return
					}
					if !src.Filtered(i, q) {
						continue
					}
					score, ok := src.Score(i, reader.Body(i), terms, query, fold)
					if ok {
						scores[i] = int32(score)
					}
				}
			}()
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	count := 0
	for _, s := range scores {
		if s > 0 {
			count++
		}
	}
	order := make([]int32, 0, count)
	for i, s := range scores {
		if s > 0 {
			order = append(order, int32(i))
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		sa, sb := scores[a], scores[b]
		if sa != sb {
			return sa > sb
		}
		return src.Before(int(a), int(b))
	})
	return order, nil
}

func lessItemKey(a, b model.Item) bool {
	if a.Source != b.Source {
		return a.Source < b.Source
	}
	return a.ExternalID < b.ExternalID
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
	text, clipped := joinFieldsPrefix(body[start:end], maxRunes)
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

func joinFieldsPrefix(s string, maxRunes int) (string, bool) {
	var b strings.Builder
	b.Grow(min(len(s), maxRunes*3))
	count := 0
	started := false
	pendingSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if started {
				pendingSpace = true
			}
			continue
		}
		if pendingSpace {
			if count >= maxRunes {
				return b.String(), true
			}
			b.WriteByte(' ')
			count++
			pendingSpace = false
			if count >= maxRunes {
				return b.String(), true
			}
		}
		if count >= maxRunes {
			return b.String(), true
		}
		b.WriteRune(r)
		count++
		started = true
	}
	return b.String(), false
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
