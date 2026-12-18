// Package store persists unified items as one JSON file. It is deliberately
// boring: a single file under the app data directory, atomic rename on save,
// and merge semantics that never lose local state (star/read) when a source
// re-sends an item.
package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"collect/internal/model"
	"collect/internal/syncstate"
)

// Store is a goroutine-safe item collection backed by one JSON file.
// A nil path keeps everything in memory (tests, previews).
type Store struct {
	mu        sync.Mutex
	path      string
	items     []model.Item
	index     map[string]int // Key -> position in items
	deleted   map[string]bool
	syncState syncData
}

// Open loads the file at path if present; a missing file starts empty.
func Open(path string) (*Store, error) {
	s := &Store{path: path, index: map[string]int{}, deleted: map[string]bool{}, syncState: newSyncData()}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &s.items); err != nil {
			return nil, err
		}
	}
	for i, it := range s.items {
		s.index[it.Key()] = i
	}
	deletedData, err := os.ReadFile(deletedPath(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if len(deletedData) > 0 {
		if err := json.Unmarshal(deletedData, &s.deleted); err != nil {
			return nil, err
		}
	}
	if path != "" {
		syncData, err := os.ReadFile(syncPath(path))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if len(syncData) > 0 {
			if err := json.Unmarshal(syncData, &s.syncState); err != nil {
				return nil, err
			}
		}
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

// Upsert merges incoming items by Key. Local state (Starred, Unread) always
// wins over the incoming copy; content fields refresh, except extracted
// full-text state survives summary-only refreshes.
// It returns how many items were newly added.
func (s *Store) Upsert(incoming []model.Item) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	for _, it := range incoming {
		if s.deleted[it.Key()] {
			continue
		}
		st, hasState := s.syncState.States[it.Key()]
		if pos, ok := s.index[it.Key()]; ok {
			old := s.items[pos]
			if hasState {
				it.Starred, it.Unread = st.Starred, !st.Read
			} else {
				it.Starred, it.Unread = old.Starred, old.Unread
			}
			if strings.TrimSpace(old.URL) == strings.TrimSpace(it.URL) {
				if !it.FullText {
					if old.FullText {
						it.Body = old.Body
						it.FullText = true
						if old.ExtractedHTML != "" {
							it.ExtractedHTML = old.ExtractedHTML
						} else if old.ContentHTML != "" {
							it.ContentHTML = old.ContentHTML
						}
					}
					if old.FullTextChecked {
						it.FullTextChecked = true
					}
				}
				if old.HTMLChecked && !it.HTMLChecked {
					it.HTMLChecked = true
				}
			}
			for i := range it.Media {
				if it.Media[i].LocalPath == "" && i < len(old.Media) && old.Media[i].LocalPath != "" {
					it.Media[i].LocalPath = old.Media[i].LocalPath
				}
			}
			s.items[pos] = it
			continue
		}
		if hasState {
			it.Starred, it.Unread = st.Starred, !st.Read
		}
		s.index[it.Key()] = len(s.items)
		s.items = append(s.items, it)
		added++
	}
	_ = s.saveLocked()
	return added
}

// ToggleStar flips the starred flag and persists. Reports the new state.
func (s *Store) ToggleStar(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[key]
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
	_ = s.saveLocked()
	_ = s.saveSyncLocked()
	return starred
}

// DeleteItem removes the item at key and persists, reporting what was removed.
func (s *Store) DeleteItem(key string) (model.Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[key]
	if !ok {
		return model.Item{}, false
	}
	removed := s.items[pos]
	copy(s.items[pos:], s.items[pos+1:])
	s.items = s.items[:len(s.items)-1]
	s.index = make(map[string]int, len(s.items))
	for i, it := range s.items {
		s.index[it.Key()] = i
	}
	if s.deleted == nil {
		s.deleted = map[string]bool{}
	}
	s.deleted[key] = true
	s.recordLocalOpLocked(syncstate.Op{Key: key, Kind: syncstate.OpDelete, At: time.Now().UnixMilli()})
	_ = s.saveLocked()
	_ = s.saveDeletedLocked()
	_ = s.saveSyncLocked()
	return removed, true
}

// SetExtractedText records extracted article fields without overwriting fields
// refreshed by sync, provided the item URL is unchanged.
func (s *Store) SetExtractedText(key, rawURL, body, extractedHTML string, fullText, fullTextChecked, htmlChecked bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[key]
	if !ok || strings.TrimSpace(s.items[pos].URL) != strings.TrimSpace(rawURL) {
		return false
	}
	it := &s.items[pos]
	if it.FullText && !fullText {
		body = it.Body
		fullText = true
		fullTextChecked = fullTextChecked || it.FullTextChecked
		if it.ExtractedHTML != "" {
			extractedHTML = it.ExtractedHTML
		}
	}
	if extractedHTML == "" && !fullText {
		extractedHTML = it.ExtractedHTML
	}
	htmlChecked = htmlChecked || it.HTMLChecked
	if it.Body == body && it.ExtractedHTML == extractedHTML && it.FullText == fullText && it.FullTextChecked == fullTextChecked && it.HTMLChecked == htmlChecked {
		return false
	}
	it.Body = body
	it.ExtractedHTML = extractedHTML
	it.FullText = fullText
	it.FullTextChecked = fullTextChecked
	it.HTMLChecked = htmlChecked
	_ = s.saveLocked()
	return true
}

// DeleteRSSFeed removes every unstarred RSS item belonging to feedURL,
// including items stored before FeedURL was recorded when their Container
// matches container. Starred items stay in the collection.
func (s *Store) DeleteRSSFeed(feedURL, container string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	feedURL = strings.TrimSpace(feedURL)
	container = strings.TrimSpace(container)
	kept := s.items[:0]
	removed := 0
	for _, it := range s.items {
		if !it.Starred && rssItemBelongsToFeed(it, feedURL, container) {
			removed++
			continue
		}
		kept = append(kept, it)
	}
	if removed == 0 {
		return 0
	}
	s.items = kept
	s.index = make(map[string]int, len(kept))
	for i, it := range kept {
		s.index[it.Key()] = i
	}
	_ = s.saveLocked()
	return removed
}

func rssItemBelongsToFeed(it model.Item, feedURL, container string) bool {
	if it.Source != model.SourceRSS {
		return false
	}
	itemFeedURL := strings.TrimSpace(it.FeedURL)
	if feedURL != "" && itemFeedURL == feedURL {
		return true
	}
	return itemFeedURL == "" && container != "" && strings.EqualFold(strings.TrimSpace(it.Container), container)
}

// SetMediaLocalPath records a downloaded first-media local path. Reports whether the item exists.
func (s *Store) SetMediaLocalPath(key, localPath string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos, ok := s.index[key]
	if !ok || len(s.items[pos].Media) == 0 {
		return false
	}
	s.items[pos].Media[0].LocalPath = localPath
	_ = s.saveLocked()
	return true
}

// SetMediaLocalPaths records downloaded first-media local paths for existing
// media items that do not have one yet, saving once. Returns how many changed.
func (s *Store) SetMediaLocalPaths(paths map[string]string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := 0
	for key, localPath := range paths {
		if localPath == "" {
			continue
		}
		pos, ok := s.index[key]
		if !ok || len(s.items[pos].Media) == 0 || s.items[pos].Media[0].LocalPath != "" {
			continue
		}
		s.items[pos].Media[0].LocalPath = localPath
		changed++
	}
	if changed > 0 {
		_ = s.saveLocked()
	}
	return changed
}

// MarkRead clears the unread flag; opening an item counts as reading it.
func (s *Store) MarkRead(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pos, ok := s.index[key]; ok && s.items[pos].Unread {
		s.items[pos].Unread = false
		s.recordLocalOpLocked(syncstate.Op{Key: key, Kind: syncstate.OpRead, At: time.Now().UnixMilli()})
		_ = s.saveLocked()
		_ = s.saveSyncLocked()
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

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, data)
}

func (s *Store) saveDeletedLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.deleted, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(deletedPath(s.path), data)
}

func sortBySavedDesc(items []model.Item) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].SavedAt.After(items[j].SavedAt) })
}
