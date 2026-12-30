// Package store persists unified items as one JSON file. It is deliberately
// boring: a single file under the app data directory, atomic rename on save,
// and merge semantics that never lose local state (star/read) when a source
// re-sends an item.
package store

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	"collect/internal/model"
	"collect/internal/syncstate"
)

// Store is a goroutine-safe item collection backed by one JSON file.
// A nil path keeps everything in memory (tests, previews).
type Store struct {
	mu         sync.Mutex
	path       string
	contentDir string
	items      []model.Item
	index      map[itemKey]int
	deleted    map[string]bool
	syncState  syncData
	intern     map[string]string

	seq          uint64
	savedSeq     uint64
	attempts     uint64
	dirty        dirtyKind
	flushNow     bool
	saveErr      error
	closed       bool
	saverStarted bool
	wake         chan struct{}
	done         chan struct{}
	cond         *sync.Cond
}

const (
	storeSaveQuiet = 150 * time.Millisecond
	storeSaveMax   = time.Second
)

const (
	inlineContentLimit = 256
)

// Content is an item's full body and HTML, offloaded to per-item files when large.
type Content struct {
	Body          string `json:"body,omitempty"`
	ContentHTML   string `json:"content_html,omitempty"`
	ExtractedHTML string `json:"extracted_html,omitempty"`
}

// Snapshot is a read-only view of a store file. It never writes files or
// migrates content; its items keep offloaded bodies in their content files
// until Content or WithContent reads them.
type Snapshot struct {
	s *Store
}

// OpenSnapshot reads path without creating or changing any files.
func OpenSnapshot(path string) (*Snapshot, error) {
	s := &Store{path: path, index: map[itemKey]int{}, deleted: map[string]bool{}, syncState: newSyncData()}
	if path != "" {
		s.contentDir = filepath.Join(filepath.Dir(path), "content")
		if _, err := s.loadItems(path, false); err != nil {
			return nil, err
		}
	}
	for i, it := range s.items {
		s.index[keyOf(it)] = i
	}
	return &Snapshot{s: s}, nil
}

// Items returns a copy sorted by SavedAt descending (newest first).
func (sn *Snapshot) Items() []model.Item { return sn.s.Items() }

// ItemsView returns the snapshot's items without copying; callers must not modify them.
func (sn *Snapshot) ItemsView() []model.Item { return sn.s.items }

// Lookup returns the item for key with its full body and HTML filled from the store.
func (sn *Snapshot) Lookup(key string) (model.Item, bool) {
	pos, ok := sn.s.index[parseItemKey(key)]
	if !ok {
		return model.Item{}, false
	}
	return sn.s.WithContent(sn.s.items[pos]), true
}

// Content returns the full body and HTML for key.
func (sn *Snapshot) Content(key string) (Content, bool) { return sn.s.Content(key) }

// WithContent returns it with its full Body and HTML fields filled from the store.
func (sn *Snapshot) WithContent(it model.Item) model.Item { return sn.s.WithContent(it) }

// NewContentReader returns a reader for the snapshot's content files.
func (sn *Snapshot) NewContentReader() *ContentReader { return newContentReader(sn.s.contentDir) }

// ContentReader reads item content files using reusable buffers. It is not
// safe for concurrent use; slices returned by Body are valid only until the
// next call on the reader.
type ContentReader struct {
	contentDir string
	dirPrefix  []byte
	keyBuf     []byte
	pathBuf    []byte
	fileBuf    []byte
	bodyBuf    []byte
}

// NewContentReader returns a reader for the content directory next to itemsPath.
func NewContentReader(itemsPath string) *ContentReader {
	return newContentReader(filepath.Join(filepath.Dir(itemsPath), "content"))
}

func newContentReader(contentDir string) *ContentReader {
	prefix := contentDir
	if prefix != "" && !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return &ContentReader{contentDir: contentDir, dirPrefix: []byte(prefix)}
}

// Body returns the decoded body of key's content file.
func (r *ContentReader) Body(key string) ([]byte, bool) {
	return r.body([]byte(key))
}

// BodyParts is Body for the item identity source:externalID without building
// the key string.
func (r *ContentReader) BodyParts(source model.Source, externalID string) ([]byte, bool) {
	r.keyBuf = append(r.keyBuf[:0], source...)
	r.keyBuf = append(r.keyBuf, ':')
	r.keyBuf = append(r.keyBuf, externalID...)
	return r.body(r.keyBuf)
}

var bodyFieldPrefix = []byte(`{"body":"`)

func unsafeString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

func (r *ContentReader) body(key []byte) ([]byte, bool) {
	if r.contentDir == "" {
		return nil, false
	}
	sum := sha256.Sum256(key)
	r.pathBuf = append(r.pathBuf[:0], r.dirPrefix...)
	r.pathBuf = hex.AppendEncode(r.pathBuf, sum[:])
	r.pathBuf = append(r.pathBuf, ".json"...)
	f, err := os.Open(unsafeString(r.pathBuf))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	body, ok, fallback := r.readBodyPrefix(f)
	if fallback {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, false
		}
		return r.readBodyFull(f)
	}
	return body, ok
}

func (r *ContentReader) readBodyPrefix(f *os.File) ([]byte, bool, bool) {
	buf := r.fileBuf[:0]
	for {
		if len(buf) == cap(buf) {
			next := make([]byte, len(buf), max(cap(buf)*2, 16<<10))
			copy(next, buf)
			buf = next
		}
		n, err := f.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if len(buf) >= len(bodyFieldPrefix) {
			if !bytes.HasPrefix(buf, bodyFieldPrefix) {
				r.fileBuf = buf
				return nil, false, true
			}
			end, escaped, found := findBodyStringEnd(buf, len(bodyFieldPrefix))
			if found {
				r.fileBuf = buf
				src := buf[len(bodyFieldPrefix):end]
				if !escaped {
					return src, true, false
				}
				body, ok := unescapeJSONBody(r.bodyBuf[:0], src)
				if !ok {
					return nil, false, true
				}
				r.bodyBuf = body
				return body, true, false
			}
		}
		if err != nil {
			r.fileBuf = buf
			if errors.Is(err, io.EOF) {
				return nil, false, true
			}
			return nil, false, false
		}
	}
}

func (r *ContentReader) readBodyFull(f *os.File) ([]byte, bool) {
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}
	var c struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, false
	}
	r.bodyBuf = append(r.bodyBuf[:0], c.Body...)
	return r.bodyBuf, true
}

func findBodyStringEnd(buf []byte, start int) (int, bool, bool) {
	escaped := false
	for i := start; i < len(buf); i++ {
		switch buf[i] {
		case '\\':
			escaped = true
			i++
			if i >= len(buf) {
				return 0, escaped, false
			}
		case '"':
			return i, escaped, true
		}
	}
	return 0, escaped, false
}

func unescapeJSONBody(dst, src []byte) ([]byte, bool) {
	dst = dst[:0]
	start := 0
	for i := 0; i < len(src); i++ {
		if src[i] != '\\' {
			continue
		}
		dst = append(dst, src[start:i]...)
		i++
		if i >= len(src) {
			return dst, false
		}
		switch src[i] {
		case '"', '\\', '/':
			dst = append(dst, src[i])
		case 'b':
			dst = append(dst, '\b')
		case 'f':
			dst = append(dst, '\f')
		case 'n':
			dst = append(dst, '\n')
		case 'r':
			dst = append(dst, '\r')
		case 't':
			dst = append(dst, '\t')
		case 'u':
			if i+4 >= len(src) {
				return dst, false
			}
			r, ok := parseHex4(src[i+1 : i+5])
			if !ok {
				return dst, false
			}
			i += 4
			if r >= 0xD800 && r <= 0xDBFF {
				if i+6 >= len(src) || src[i+1] != '\\' || src[i+2] != 'u' {
					return dst, false
				}
				low, ok := parseHex4(src[i+3 : i+7])
				if !ok || low < 0xDC00 || low > 0xDFFF {
					return dst, false
				}
				r = 0x10000 + ((r - 0xD800) << 10) + (low - 0xDC00)
				i += 6
			} else if r >= 0xDC00 && r <= 0xDFFF {
				return dst, false
			}
			dst = utf8.AppendRune(dst, r)
		default:
			return dst, false
		}
		start = i + 1
	}
	return append(dst, src[start:]...), true
}

func parseHex4(src []byte) (rune, bool) {
	var r rune
	for _, c := range src {
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			r |= rune(c-'A') + 10
		default:
			return 0, false
		}
	}
	return r, true
}

type itemKey struct {
	source     model.Source
	externalID string
}

func keyOf(it model.Item) itemKey {
	return itemKey{source: it.Source, externalID: it.ExternalID}
}

func parseItemKey(raw string) itemKey {
	source, externalID, ok := strings.Cut(raw, ":")
	if !ok {
		return itemKey{externalID: raw}
	}
	return itemKey{source: model.Source(source), externalID: externalID}
}

var sharedZones sync.Map

type zoneKey struct {
	name   string
	offset int
}

func canonicalTime(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	loc := t.Location()
	if loc == time.UTC || loc == time.Local {
		return t
	}
	name, offset := t.Zone()
	if offset == 0 {
		return t.UTC()
	}
	key := zoneKey{name: name, offset: offset}
	if cached, ok := sharedZones.Load(key); ok {
		return t.In(cached.(*time.Location))
	}
	shared, _ := sharedZones.LoadOrStore(key, time.FixedZone(name, offset))
	return t.In(shared.(*time.Location))
}

func canonicalSource(source model.Source) model.Source {
	switch source {
	case model.SourceTelegram:
		return model.SourceTelegram
	case model.SourceRaindrop:
		return model.SourceRaindrop
	case model.SourceRSS:
		return model.SourceRSS
	case model.SourceYouTube:
		return model.SourceYouTube
	}
	return source
}

func canonicalKind(kind model.Kind) model.Kind {
	switch kind {
	case model.KindLink:
		return model.KindLink
	case model.KindText:
		return model.KindText
	case model.KindArticle:
		return model.KindArticle
	case model.KindImage:
		return model.KindImage
	case model.KindVideo:
		return model.KindVideo
	case model.KindFile:
		return model.KindFile
	}
	return kind
}

func (s *Store) internString(raw string) string {
	if raw == "" {
		return ""
	}
	if s.intern == nil {
		s.intern = map[string]string{}
	}
	if cached, ok := s.intern[raw]; ok {
		return cached
	}
	s.intern[raw] = raw
	return raw
}

func (s *Store) canonicalItem(it model.Item) model.Item {
	it.Source = canonicalSource(it.Source)
	it.Kind = canonicalKind(it.Kind)
	it.Container = s.internString(it.Container)
	it.FeedURL = s.internString(it.FeedURL)
	it.SavedAt = canonicalTime(it.SavedAt)
	it.SyncedAt = canonicalTime(it.SyncedAt)
	if it.URL != "" && it.URL == it.ExternalID {
		it.URL = it.ExternalID
	}
	return it
}

type dirtyKind uint8

const (
	dirtyItems dirtyKind = 1 << iota
	dirtyDeleted
	dirtySync
)

// Open loads the file at path if present; a missing file starts empty.
func Open(path string) (*Store, error) {
	s := &Store{path: path, index: map[itemKey]int{}, deleted: map[string]bool{}, syncState: newSyncData()}
	if path == "" {
		return s, nil
	}
	s.wake = make(chan struct{}, 1)
	s.done = make(chan struct{})
	s.contentDir = filepath.Join(filepath.Dir(path), "content")
	s.cond = sync.NewCond(&s.mu)
	migrated, err := s.loadItems(path, true)
	if err != nil {
		return nil, err
	}
	for i, it := range s.items {
		s.index[keyOf(it)] = i
	}
	if migrated {
		_ = saveItemsFile(path, s.items)
	}
	if err := decodeJSONFile(deletedPath(path), &s.deleted); err != nil {
		return nil, err
	}
	if err := decodeJSONFile(syncPath(path), &s.syncState); err != nil {
		return nil, err
	}
	if s.syncState.States == nil {
		s.syncState.States = map[string]syncstate.ItemState{}
	}
	if err := s.seedSyncLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// Items returns a copy sorted by SavedAt descending (newest first).
func (s *Store) Items() []model.Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Item, len(s.items))
	copy(out, s.items)
	sortBySavedDesc(out)
	return out
}

// HasItem reports whether the store already holds the given source item.
func (s *Store) HasItem(source model.Source, externalID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.index[itemKey{source: source, externalID: externalID}]
	return ok
}

// Upsert merges incoming items by Key. Local state (Starred, Unread) always
// wins over the incoming copy; content fields refresh, except extracted
// full-text state survives summary-only refreshes.
// It returns how many items were newly added.
func (s *Store) Upsert(incoming []model.Item) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(incoming) == 0 {
		return 0
	}
	added := 0
	for _, incomingItem := range incoming {
		it := s.canonicalItem(incomingItem)
		key := it.Key()
		ik := keyOf(it)
		if s.deleted[key] {
			continue
		}
		st, hasState := s.syncState.States[key]
		if pos, ok := s.index[ik]; ok {
			old := s.items[pos]
			if hasState {
				it.Starred, it.Unread = st.Starred, !st.Read
			} else {
				it.Starred, it.Unread = old.Starred, old.Unread
			}
			keepOldContent := false
			if strings.TrimSpace(old.URL) == strings.TrimSpace(it.URL) {
				if !it.FullText {
					if old.FullText {
						keepOldContent = true
						it.Body = old.Body
						it.ContentHTML = old.ContentHTML
						it.ExtractedHTML = old.ExtractedHTML
						it.FullText = true
						it.Offloaded = old.Offloaded
					}
					if old.FullTextChecked {
						it.FullTextChecked = true
					}
				}
				if old.HTMLChecked && !it.HTMLChecked {
					it.HTMLChecked = true
				}
			}
			if len(it.Media) > 0 {
				copyMedia := false
				for i := range it.Media {
					if it.Media[i].LocalPath == "" && i < len(old.Media) && old.Media[i].LocalPath != "" {
						copyMedia = true
						break
					}
				}
				if copyMedia {
					media := append([]model.Media(nil), it.Media...)
					for i := range media {
						if media[i].LocalPath == "" && i < len(old.Media) && old.Media[i].LocalPath != "" {
							media[i].LocalPath = old.Media[i].LocalPath
						}
					}
					it.Media = media
				}
			}
			if keepOldContent {
				s.items[pos] = it
				continue
			}
			s.items[pos] = s.storeContentLocked(key, it, Content{Body: it.Body, ContentHTML: it.ContentHTML, ExtractedHTML: it.ExtractedHTML})
			continue
		}
		if hasState {
			it.Starred, it.Unread = st.Starred, !st.Read
		}
		s.items = append(s.items, s.storeContentLocked(key, it, Content{Body: it.Body, ContentHTML: it.ContentHTML, ExtractedHTML: it.ExtractedHTML}))
		s.index[ik] = len(s.items) - 1
		added++
	}
	s.markDirtyLocked(dirtyItems)
	return added
}

// ToggleStar flips the starred flag, records the local sync op and reports the new state.
// Call Flush or Close to wait for persistence.
func (s *Store) ToggleStar(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[parseItemKey(key)]
	if !ok {
		return false
	}
	s.items[pos].Starred = !s.items[pos].Starred
	starred := s.items[pos].Starred
	kind := syncstate.OpUnstar
	if starred {
		kind = syncstate.OpStar
	}
	s.recordLocalOpLocked(syncstate.Op{Key: key, Kind: kind, At: time.Now().UnixMilli()})
	s.markDirtyLocked(dirtyItems | dirtySync)
	return starred
}

// DeleteItem removes the item at key, records the local sync op and reports what was removed.
// Call Flush or Close to wait for persistence.
func (s *Store) DeleteItem(key string) (model.Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[parseItemKey(key)]
	if !ok {
		return model.Item{}, false
	}
	removed := s.items[pos]
	copy(s.items[pos:], s.items[pos+1:])
	s.items = s.items[:len(s.items)-1]
	s.index = make(map[itemKey]int, len(s.items))
	for i, it := range s.items {
		s.index[keyOf(it)] = i
	}
	s.removeContentFile(key)
	if s.deleted == nil {
		s.deleted = map[string]bool{}
	}
	s.deleted[key] = true
	s.recordLocalOpLocked(syncstate.Op{Key: key, Kind: syncstate.OpDelete, At: time.Now().UnixMilli()})
	s.markDirtyLocked(dirtyItems | dirtyDeleted | dirtySync)
	return removed, true
}

// SetExtractedText records extracted article fields without overwriting fields
// refreshed by sync, provided the item URL is unchanged.
func (s *Store) SetExtractedText(key, rawURL, body, extractedHTML string, fullText, fullTextChecked, htmlChecked bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[parseItemKey(key)]
	if !ok || strings.TrimSpace(s.items[pos].URL) != strings.TrimSpace(rawURL) {
		return false
	}
	it := s.items[pos]
	cur := s.currentContentLocked(key, it)
	if it.FullText && !fullText {
		body = cur.Body
		fullText = true
		fullTextChecked = fullTextChecked || it.FullTextChecked
		if cur.ExtractedHTML != "" {
			extractedHTML = cur.ExtractedHTML
		}
	}
	if extractedHTML == "" && !fullText {
		extractedHTML = cur.ExtractedHTML
	}
	htmlChecked = htmlChecked || it.HTMLChecked
	if cur.Body == body && cur.ExtractedHTML == extractedHTML && it.FullText == fullText && it.FullTextChecked == fullTextChecked && it.HTMLChecked == htmlChecked {
		return false
	}
	if cur.Body != body || cur.ExtractedHTML != extractedHTML {
		it = s.storeContentLocked(key, it, Content{Body: body, ContentHTML: cur.ContentHTML, ExtractedHTML: extractedHTML})
	}
	it.FullText = fullText
	it.FullTextChecked = fullTextChecked
	it.HTMLChecked = htmlChecked
	s.items[pos] = it
	s.markDirtyLocked(dirtyItems)
	return true
}

// DeleteRSSFeed removes every unstarred RSS item belonging to feedURL,
// including items stored before FeedURL was recorded when their Container
// matches one of containers or a Container observed for feedURL. Starred
// items stay in the collection.
func (s *Store) DeleteRSSFeed(feedURL string, containers ...string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	feedURL = strings.TrimSpace(feedURL)
	aliases := map[string]bool{}
	for _, container := range containers {
		if alias := normalizeFeedAlias(container); alias != "" {
			aliases[alias] = true
		}
	}
	for _, it := range s.items {
		if it.Source != model.SourceRSS || strings.TrimSpace(it.FeedURL) != feedURL {
			continue
		}
		if alias := normalizeFeedAlias(it.Container); alias != "" {
			aliases[alias] = true
		}
	}
	kept := s.items[:0]
	removed := 0
	for _, it := range s.items {
		if !it.Starred && rssItemBelongsToFeed(it, feedURL, aliases) {
			s.removeContentFile(it.Key())
			removed++
			continue
		}
		kept = append(kept, it)
	}
	if removed == 0 {
		return 0
	}
	s.items = kept
	s.index = make(map[itemKey]int, len(kept))
	for i, it := range kept {
		s.index[keyOf(it)] = i
	}
	s.markDirtyLocked(dirtyItems)
	return removed
}

func rssItemBelongsToFeed(it model.Item, feedURL string, aliases map[string]bool) bool {
	if it.Source != model.SourceRSS {
		return false
	}
	itemFeedURL := strings.TrimSpace(it.FeedURL)
	if feedURL != "" && itemFeedURL == feedURL {
		return true
	}
	return itemFeedURL == "" && aliases[normalizeFeedAlias(it.Container)]
}

func normalizeFeedAlias(title string) string {
	return strings.ToLower(strings.TrimSpace(title))
}

// ReconcileRSSFeeds links legacy RSS items without FeedURL to active feeds by
// Container title and removes unstarred RSS items that no longer belong to a
// subscribed feed. feeds maps active feed URLs to container aliases. When an
// active feed has no known alias, unmatched legacy items are kept because they
// may belong to that feed.
func (s *Store) ReconcileRSSFeeds(feeds map[string][]string) (removed, linked int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return 0, 0
	}
	active := make(map[string]bool, len(feeds))
	aliases := make(map[string]map[string]bool, len(feeds))
	for url, containers := range feeds {
		url = strings.TrimSpace(url)
		if url == "" {
			continue
		}
		active[url] = true
		set := map[string]bool{}
		for _, container := range containers {
			if alias := normalizeFeedAlias(container); alias != "" {
				set[alias] = true
			}
		}
		aliases[url] = set
	}
	for _, it := range s.items {
		if it.Source != model.SourceRSS {
			continue
		}
		url := strings.TrimSpace(it.FeedURL)
		if url == "" || !active[url] {
			continue
		}
		if alias := normalizeFeedAlias(it.Container); alias != "" {
			aliases[url][alias] = true
		}
	}
	urls := make([]string, 0, len(active))
	for url := range active {
		urls = append(urls, url)
	}
	sort.Strings(urls)
	unresolved := false
	aliasToURL := map[string]string{}
	ambiguous := map[string]bool{}
	for _, url := range urls {
		if len(aliases[url]) == 0 {
			unresolved = true
			continue
		}
		for alias := range aliases[url] {
			if prev, ok := aliasToURL[alias]; ok && prev != url {
				ambiguous[alias] = true
				continue
			}
			aliasToURL[alias] = url
		}
	}
	for alias := range ambiguous {
		delete(aliasToURL, alias)
	}
	kept := s.items[:0]
	for _, it := range s.items {
		if it.Source != model.SourceRSS {
			kept = append(kept, it)
			continue
		}
		if url := strings.TrimSpace(it.FeedURL); url != "" {
			if active[url] || it.Starred {
				kept = append(kept, it)
				continue
			}
			s.removeContentFile(it.Key())
			removed++
			continue
		}
		if url, ok := aliasToURL[normalizeFeedAlias(it.Container)]; ok {
			it.FeedURL = url
			linked++
			kept = append(kept, it)
			continue
		}
		if !unresolved && !it.Starred {
			s.removeContentFile(it.Key())
			removed++
			continue
		}
		kept = append(kept, it)
	}
	if removed == 0 && linked == 0 {
		return 0, 0
	}
	s.items = kept
	s.index = make(map[itemKey]int, len(kept))
	for i, it := range kept {
		s.index[keyOf(it)] = i
	}
	s.markDirtyLocked(dirtyItems)
	return removed, linked
}

// SetMediaLocalPath records a downloaded first-media local path. Reports whether the item exists.
func (s *Store) SetMediaLocalPath(key, localPath string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[parseItemKey(key)]
	if !ok || len(s.items[pos].Media) == 0 {
		return false
	}
	media := append([]model.Media(nil), s.items[pos].Media...)
	media[0].LocalPath = localPath
	s.items[pos].Media = media
	s.markDirtyLocked(dirtyItems)
	return true
}

// SetMediaLocalPaths records downloaded first-media local paths for existing
// media items that do not have one yet, scheduling one persistence write. Returns how many changed.
func (s *Store) SetMediaLocalPaths(paths map[string]string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := 0
	for key, localPath := range paths {
		if localPath == "" {
			continue
		}
		pos, ok := s.index[parseItemKey(key)]
		if !ok || len(s.items[pos].Media) == 0 || s.items[pos].Media[0].LocalPath != "" {
			continue
		}
		media := append([]model.Media(nil), s.items[pos].Media...)
		media[0].LocalPath = localPath
		s.items[pos].Media = media
		changed++
	}
	if changed > 0 {
		s.markDirtyLocked(dirtyItems)
	}
	return changed
}

// MarkRead clears the unread flag; opening an item counts as reading it.
func (s *Store) MarkRead(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pos, ok := s.index[parseItemKey(key)]; ok && s.items[pos].Unread {
		s.items[pos].Unread = false
		s.recordLocalOpLocked(syncstate.Op{Key: key, Kind: syncstate.OpRead, At: time.Now().UnixMilli()})
		s.markDirtyLocked(dirtyItems | dirtySync)
		return true
	}
	return false
}

func deletedPath(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasSuffix(path, ".json") {
		return strings.TrimSuffix(path, ".json") + ".deleted.json"
	}
	return path + ".deleted.json"
}

func (s *Store) loadItems(path string, offload bool) (bool, error) {
	return s.scanItems(path, offload, func(it model.Item) error {
		s.items = append(s.items, it)
		return nil
	})
}

// ScanSnapshot reads path without retaining items or writing files, using the
// same canonicalization and content marker checks as OpenSnapshot.
func ScanSnapshot(path string, visit func(model.Item) error) error {
	if path == "" {
		return nil
	}
	s := &Store{contentDir: filepath.Join(filepath.Dir(path), "content")}
	_, err := s.scanItems(path, false, visit)
	return err
}

func (s *Store) scanItems(path string, offload bool, visit func(model.Item) error) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	tok, err := dec.Token()
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if tok == nil {
		return false, nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '[' {
		return false, fmt.Errorf("items file: expected JSON array, got %v", tok)
	}
	migrated := false
	for dec.More() {
		var it model.Item
		if err := dec.Decode(&it); err != nil {
			return false, err
		}
		it = s.canonicalItem(it)
		if offload {
			if it.Offloaded {
				if trimmed := truncateUTF8(it.Body, inlineContentLimit); len(trimmed) != len(it.Body) {
					it.Body = trimmed
					migrated = true
				}
			} else if s.offloadItem(&it) {
				migrated = true
			}
		}
		if !it.Offloaded && s.contentDir != "" {
			if _, err := os.Stat(s.contentPath(it.Key())); err == nil {
				it.Offloaded = true
			}
		}
		if err := visit(it); err != nil {
			return migrated, err
		}
	}
	if _, err := dec.Token(); err != nil {
		return false, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return false, errors.New("items file: trailing data after JSON array")
		}
		return false, err
	}
	return migrated, nil
}

func splitContent(it model.Item) (model.Item, Content, bool) {
	content := Content{Body: it.Body, ContentHTML: it.ContentHTML, ExtractedHTML: it.ExtractedHTML}
	if len(it.Body)+len(it.ContentHTML)+len(it.ExtractedHTML) <= inlineContentLimit {
		return it, content, false
	}
	meta := it
	meta.Body = truncateUTF8(it.Body, inlineContentLimit)
	meta.ContentHTML = ""
	meta.ExtractedHTML = ""
	meta.Offloaded = true
	return meta, content, true
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := 0
	for i := range s {
		if i > max {
			break
		}
		cut = i
	}
	return strings.Clone(s[:cut])
}

// offloadItem moves an item's large content to its content file and strips it
// from it. It reports whether the item was offloaded.
func (s *Store) offloadItem(it *model.Item) bool {
	if s.contentDir == "" {
		return false
	}
	meta, content, offloaded := splitContent(*it)
	if !offloaded {
		return false
	}
	if err := s.writeContentFile(it.Key(), content); err != nil {
		return false
	}
	*it = meta
	return true
}

func (s *Store) contentPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.contentDir, fmt.Sprintf("%x.json", sum))
}

func (s *Store) readContentFile(key string) (Content, bool) {
	if s.contentDir == "" {
		return Content{}, false
	}
	f, err := os.Open(s.contentPath(key))
	if err != nil {
		return Content{}, false
	}
	defer f.Close()
	var c Content
	if err := json.NewDecoder(f).Decode(&c); err != nil {
		return Content{}, false
	}
	return c, true
}

func (s *Store) writeContentFile(key string, c Content) error {
	return writeJSONAtomic(s.contentPath(key), func(w io.Writer) error { return encodeJSONValue(w, c) })
}

func (s *Store) removeContentFile(key string) {
	if s.contentDir == "" {
		return
	}
	_ = os.Remove(s.contentPath(key))
}

func (s *Store) currentContentLocked(key string, it model.Item) Content {
	if c, ok := s.readContentFile(key); ok {
		return c
	}
	return Content{Body: it.Body, ContentHTML: it.ContentHTML, ExtractedHTML: it.ExtractedHTML}
}

func (s *Store) storeContentLocked(key string, it model.Item, content Content) model.Item {
	it.Body, it.ContentHTML, it.ExtractedHTML = content.Body, content.ContentHTML, content.ExtractedHTML
	if s.contentDir == "" {
		it.Offloaded = false
		return it
	}
	meta, _, offloaded := splitContent(it)
	if !offloaded {
		meta.Offloaded = false
		s.removeContentFile(key)
		return meta
	}
	if err := s.writeContentFile(key, content); err != nil {
		return it
	}
	return meta
}

// Content returns the full body and HTML for key. Small items keep them inline;
// large ones are read from their content file.
func (s *Store) Content(key string) (Content, bool) {
	s.mu.Lock()
	pos, ok := s.index[parseItemKey(key)]
	if !ok {
		s.mu.Unlock()
		return Content{}, false
	}
	it := s.items[pos]
	s.mu.Unlock()
	if it.Offloaded {
		if c, ok := s.readContentFile(key); ok {
			return c, true
		}
	}
	return Content{Body: it.Body, ContentHTML: it.ContentHTML, ExtractedHTML: it.ExtractedHTML}, true
}

// WithContent returns it with its full Body and HTML fields filled from the store.
func (s *Store) WithContent(it model.Item) model.Item {
	if c, ok := s.Content(it.Key()); ok {
		it.Body, it.ContentHTML, it.ExtractedHTML = c.Body, c.ContentHTML, c.ExtractedHTML
	}
	return it
}

func decodeJSONFile(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	if err := json.NewDecoder(f).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func writeJSONAtomic(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 256<<10)
	if err := write(w); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := w.Flush(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func encodeJSONValue(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func writeItemsJSON(w io.Writer, items []model.Item) error {
	if _, err := io.WriteString(w, "["); err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for i := range items {
		if i > 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		if err := enc.Encode(&items[i]); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "]\n")
	return err
}

func (s *Store) markDirtyLocked(kind dirtyKind) {
	if s.path == "" || s.closed || kind == 0 {
		return
	}
	s.dirty |= kind
	s.seq++
	if !s.saverStarted {
		s.saverStarted = true
		go s.runSaver()
	}
	s.signalLocked()
}

func (s *Store) signalLocked() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Store) runSaver() {
	for {
		select {
		case <-s.done:
			return
		case <-s.wake:
		}
		if !s.waitToSave() {
			return
		}
		s.savePending()
	}
}

func (s *Store) waitToSave() bool {
	quiet := time.NewTimer(storeSaveQuiet)
	defer quiet.Stop()
	limit := time.NewTimer(storeSaveMax)
	defer limit.Stop()
	for {
		s.mu.Lock()
		immediate := s.flushNow
		s.mu.Unlock()
		if immediate {
			return true
		}
		select {
		case <-s.done:
			return false
		case <-s.wake:
			quiet.Reset(storeSaveQuiet)
		case <-quiet.C:
			return true
		case <-limit.C:
			return true
		}
	}
}

func (s *Store) savePending() {
	s.mu.Lock()
	kind := s.dirty
	if kind == 0 {
		s.flushNow = false
		s.mu.Unlock()
		return
	}
	var items []model.Item
	if kind&dirtyItems != 0 {
		items = append([]model.Item(nil), s.items...)
	}
	var deleted map[string]bool
	if kind&dirtyDeleted != 0 {
		deleted = make(map[string]bool, len(s.deleted))
		for k, v := range s.deleted {
			deleted[k] = v
		}
	}
	var syncCopy syncData
	if kind&dirtySync != 0 {
		syncCopy = s.cloneSyncStateLocked()
	}
	seq := s.seq
	s.flushNow = false
	s.dirty &^= kind
	s.mu.Unlock()

	var succeeded dirtyKind
	var err error
	if kind&dirtyItems != 0 {
		if err = saveItemsFile(s.path, items); err == nil {
			succeeded |= dirtyItems
		}
	}
	if err == nil && kind&dirtyDeleted != 0 {
		if err = saveDeletedFile(s.path, deleted); err == nil {
			succeeded |= dirtyDeleted
		}
	}
	if err == nil && kind&dirtySync != 0 {
		if err = saveSyncFile(s.path, syncCopy); err == nil {
			succeeded |= dirtySync
		}
	}

	s.mu.Lock()
	if err != nil {
		s.dirty |= kind &^ succeeded
		s.saveErr = err
	} else {
		s.saveErr = nil
	}
	if seq > s.savedSeq {
		s.savedSeq = seq
	}
	s.attempts++
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Flush waits for pending writes to finish and returns the last write error.
func (s *Store) Flush() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.saveErr
	}
	for {
		if s.savedSeq >= s.seq && s.dirty == 0 {
			return s.saveErr
		}
		if s.savedSeq >= s.seq && s.saveErr != nil {
			return s.saveErr
		}
		start := s.attempts
		s.flushNow = true
		s.signalLocked()
		for s.attempts == start && !s.closed {
			s.cond.Wait()
		}
		if s.closed {
			return s.saveErr
		}
	}
}

// Close flushes pending writes and stops the background saver.
func (s *Store) Close() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.saveErr
	}
	s.closed = true
	for {
		if s.savedSeq >= s.seq && s.dirty == 0 {
			break
		}
		if s.savedSeq >= s.seq && s.saveErr != nil {
			break
		}
		start := s.attempts
		s.flushNow = true
		s.signalLocked()
		for s.attempts == start {
			s.cond.Wait()
		}
	}
	err := s.saveErr
	close(s.done)
	return err
}

func saveItemsFile(path string, items []model.Item) error {
	return writeJSONAtomic(path, func(w io.Writer) error { return writeItemsJSON(w, items) })
}

func saveDeletedFile(path string, deleted map[string]bool) error {
	return writeJSONAtomic(deletedPath(path), func(w io.Writer) error { return encodeJSONValue(w, deleted) })
}

func sortBySavedDesc(items []model.Item) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].SavedAt.After(items[j].SavedAt) })
}
