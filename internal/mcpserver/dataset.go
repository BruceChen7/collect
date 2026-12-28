package mcpserver

import (
	"bytes"
	"strings"
	"time"
	"unsafe"

	"collect/internal/model"
	"collect/internal/store"
)

type strRef struct {
	off    uint32
	length uint32
}

type mediaRecord struct {
	url       strRef
	mime      strRef
	localPath strRef
	width     int32
	height    int32
}

const (
	flagStarred uint8 = 1 << iota
	flagUnread
	flagFullText
	flagOffloaded
)

const (
	itemBytesHint = 700
	arenaPercent  = 30
)

type dataset struct {
	arena []byte

	sources     []strRef
	kinds       []strRef
	externalIDs []strRef
	titles      []strRef
	urls        []strRef
	authors     []strRef
	containers  []strRef
	feedURLs    []strRef
	bodies      []strRef
	tagStart    []uint32
	tagRefs     []strRef
	mediaStart  []uint32
	media       []mediaRecord
	flags       []uint8
	savedAt     []time.Time
	syncedAt    []time.Time

	lookup []int32
}

func loadDataset(path string, size int64) (*dataset, error) {
	est := int(size / itemBytesHint)
	if est < 16 {
		est = 16
	}
	d := &dataset{
		sources:     make([]strRef, 0, est),
		kinds:       make([]strRef, 0, est),
		externalIDs: make([]strRef, 0, est),
		titles:      make([]strRef, 0, est),
		urls:        make([]strRef, 0, est),
		authors:     make([]strRef, 0, est),
		containers:  make([]strRef, 0, est),
		feedURLs:    make([]strRef, 0, est),
		bodies:      make([]strRef, 0, est),
		flags:       make([]uint8, 0, est),
		savedAt:     make([]time.Time, 0, est),
		syncedAt:    make([]time.Time, 0, est),
		tagStart:    make([]uint32, 1, est+1),
		mediaStart:  make([]uint32, 1, est+1),
	}
	if size > 0 {
		d.arena = make([]byte, 0, size*arenaPercent/100)
	}
	intern := make(map[string]strRef, est/4)
	internString := func(s string) strRef {
		if s == "" {
			return strRef{}
		}
		if ref, ok := intern[s]; ok {
			return ref
		}
		ref := d.addString(s)
		intern[s] = ref
		return ref
	}
	err := store.ScanSnapshot(path, func(it model.Item) error {
		d.sources = append(d.sources, internString(string(it.Source)))
		d.kinds = append(d.kinds, internString(string(it.Kind)))
		d.externalIDs = append(d.externalIDs, d.addString(it.ExternalID))
		d.titles = append(d.titles, d.addString(it.Title))
		d.urls = append(d.urls, d.addString(it.URL))
		d.authors = append(d.authors, internString(it.Author))
		d.containers = append(d.containers, internString(it.Container))
		d.feedURLs = append(d.feedURLs, internString(it.FeedURL))
		if it.Offloaded {
			d.bodies = append(d.bodies, strRef{})
		} else {
			d.bodies = append(d.bodies, d.addString(it.Body))
		}
		for _, tag := range it.Tags {
			d.tagRefs = append(d.tagRefs, internString(tag))
		}
		d.tagStart = append(d.tagStart, uint32(len(d.tagRefs)))
		for _, m := range it.Media {
			d.media = append(d.media, mediaRecord{
				url:       d.addString(m.URL),
				mime:      internString(m.MIME),
				localPath: d.addString(m.LocalPath),
				width:     int32(m.Width),
				height:    int32(m.Height),
			})
		}
		d.mediaStart = append(d.mediaStart, uint32(len(d.media)))
		var flags uint8
		if it.Starred {
			flags |= flagStarred
		}
		if it.Unread {
			flags |= flagUnread
		}
		if it.FullText {
			flags |= flagFullText
		}
		if it.Offloaded {
			flags |= flagOffloaded
		}
		d.flags = append(d.flags, flags)
		d.savedAt = append(d.savedAt, it.SavedAt)
		d.syncedAt = append(d.syncedAt, it.SyncedAt)
		return nil
	})
	if err != nil {
		return nil, err
	}
	d.buildLookup()
	return d, nil
}

func (d *dataset) addString(s string) strRef {
	if s == "" {
		return strRef{}
	}
	off := len(d.arena)
	d.arena = append(d.arena, s...)
	return strRef{off: uint32(off), length: uint32(len(s))}
}

func (d *dataset) bytes(ref strRef) []byte {
	if ref.length == 0 {
		return nil
	}
	return d.arena[ref.off : ref.off+ref.length]
}

func (d *dataset) str(ref strRef) string {
	if ref.length == 0 {
		return ""
	}
	return unsafe.String(&d.arena[ref.off], int(ref.length))
}

func (d *dataset) buildLookup() {
	size := 16
	for size < len(d.externalIDs)*2 {
		size <<= 1
	}
	d.lookup = make([]int32, size)
	mask := uint32(size - 1)
	for i := range d.externalIDs {
		h := hashParts(d.str(d.sources[i]), d.str(d.externalIDs[i]))
		for pos := h & mask; ; pos = (pos + 1) & mask {
			if d.lookup[pos] == 0 {
				d.lookup[pos] = int32(i + 1)
				break
			}
		}
	}
}

func hashParts(source, externalID string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(source); i++ {
		h ^= uint32(source[i])
		h *= 16777619
	}
	h ^= ':'
	h *= 16777619
	for i := 0; i < len(externalID); i++ {
		h ^= uint32(externalID[i])
		h *= 16777619
	}
	return h
}

func (d *dataset) index(key string) (int, bool) {
	if len(d.lookup) == 0 {
		return 0, false
	}
	source, externalID, ok := strings.Cut(key, ":")
	if !ok {
		source, externalID = "", key
	}
	mask := uint32(len(d.lookup) - 1)
	h := hashParts(source, externalID)
	for pos := h & mask; ; pos = (pos + 1) & mask {
		v := d.lookup[pos]
		if v == 0 {
			return 0, false
		}
		i := int(v - 1)
		if d.str(d.sources[i]) == source && d.str(d.externalIDs[i]) == externalID {
			return i, true
		}
	}
}

func (d *dataset) key(i int) string {
	return d.str(d.sources[i]) + ":" + d.str(d.externalIDs[i])
}

func (d *dataset) Len() int { return len(d.externalIDs) }

func (d *dataset) Filtered(i int, q SearchQuery) bool {
	if q.Source != "" && d.str(d.sources[i]) != q.Source {
		return false
	}
	flags := d.flags[i]
	if q.Starred != nil && (flags&flagStarred != 0) != *q.Starred {
		return false
	}
	if q.Unread != nil && (flags&flagUnread != 0) != *q.Unread {
		return false
	}
	if q.Tag != "" && !d.hasTag(i, q.Tag) {
		return false
	}
	return true
}

func (d *dataset) hasTag(i int, want string) bool {
	start, end := d.tagStart[i], d.tagStart[i+1]
	for _, ref := range d.tagRefs[start:end] {
		if strings.EqualFold(strings.TrimSpace(d.str(ref)), want) {
			return true
		}
	}
	return false
}

func (d *dataset) tagsContainFold(i int, lowerNeedle string, fold bool) bool {
	start, end := d.tagStart[i], d.tagStart[i+1]
	for _, ref := range d.tagRefs[start:end] {
		if containsFold(d.str(ref), lowerNeedle, fold) {
			return true
		}
	}
	return false
}

func (d *dataset) Score(i int, body string, terms []string, query string, fold bool) (int, bool) {
	source := d.str(d.sources[i])
	title := d.str(d.titles[i])
	url := d.str(d.urls[i])
	author := d.str(d.authors[i])
	container := d.str(d.containers[i])
	score := 0
	for _, term := range terms {
		switch {
		case containsFold(title, term, fold):
			score += 40
		case source == term || strings.EqualFold(model.Source(source).Label(), term):
			score += 15
		case containsFold(author, term, fold) || containsFold(container, term, fold) || d.tagsContainFold(i, term, fold):
			score += 20
		case containsFold(url, term, fold):
			score += 10
		case containsFold(body, term, fold):
			score += 5
		default:
			return 0, false
		}
	}
	if len(terms) > 1 {
		if containsFold(title, query, fold) {
			score += 30
		} else if containsFold(body, query, fold) {
			score += 5
		}
	}
	if d.flags[i]&flagStarred != 0 {
		score++
	}
	return score, true
}

func (d *dataset) Summary(i int, body string, terms []string, fold bool) SearchItem {
	flags := d.flags[i]
	out := SearchItem{
		Key:       d.key(i),
		Source:    d.str(d.sources[i]),
		Kind:      d.str(d.kinds[i]),
		Title:     d.str(d.titles[i]),
		URL:       d.str(d.urls[i]),
		Author:    d.str(d.authors[i]),
		Container: d.str(d.containers[i]),
		Excerpt:   makeSnippet(body, terms, fold, maxSnippetRunes),
		Starred:   flags&flagStarred != 0,
		Unread:    flags&flagUnread != 0,
		SavedAt:   d.savedAt[i],
	}
	if refs := d.itemTags(i); len(refs) > 0 {
		out.Tags = make([]string, len(refs))
		for k, ref := range refs {
			out.Tags[k] = d.str(ref)
		}
	}
	return out
}

func (d *dataset) Before(i, j int) bool {
	if !d.savedAt[i].Equal(d.savedAt[j]) {
		return d.savedAt[i].After(d.savedAt[j])
	}
	if c := bytes.Compare(d.bytes(d.sources[i]), d.bytes(d.sources[j])); c != 0 {
		return c < 0
	}
	return bytes.Compare(d.bytes(d.externalIDs[i]), d.bytes(d.externalIDs[j])) < 0
}

func (d *dataset) itemTags(i int) []strRef {
	return d.tagRefs[d.tagStart[i]:d.tagStart[i+1]]
}

func (d *dataset) item(i int) model.Item {
	flags := d.flags[i]
	it := model.Item{
		Source:     model.Source(d.str(d.sources[i])),
		ExternalID: d.str(d.externalIDs[i]),
		Kind:       model.Kind(d.str(d.kinds[i])),
		Title:      d.str(d.titles[i]),
		Body:       d.str(d.bodies[i]),
		URL:        d.str(d.urls[i]),
		Author:     d.str(d.authors[i]),
		Container:  d.str(d.containers[i]),
		FeedURL:    d.str(d.feedURLs[i]),
		Starred:    flags&flagStarred != 0,
		Unread:     flags&flagUnread != 0,
		FullText:   flags&flagFullText != 0,
		Offloaded:  flags&flagOffloaded != 0,
		SavedAt:    d.savedAt[i],
		SyncedAt:   d.syncedAt[i],
	}
	if refs := d.itemTags(i); len(refs) > 0 {
		it.Tags = make([]string, len(refs))
		for k, ref := range refs {
			it.Tags[k] = d.str(ref)
		}
	}
	if start, end := d.mediaStart[i], d.mediaStart[i+1]; start < end {
		it.Media = make([]model.Media, 0, end-start)
		for _, m := range d.media[start:end] {
			it.Media = append(it.Media, model.Media{
				URL:       d.str(m.url),
				MIME:      d.str(m.mime),
				LocalPath: d.str(m.localPath),
				Width:     int(m.width),
				Height:    int(m.height),
			})
		}
	}
	return it
}

func (d *dataset) inlineBody(i int) string {
	return d.str(d.bodies[i])
}

func (d *dataset) offloaded(i int) bool {
	return d.flags[i]&flagOffloaded != 0
}

func (d *dataset) source(i int) model.Source {
	return model.Source(d.str(d.sources[i]))
}

func (d *dataset) externalID(i int) string {
	return d.str(d.externalIDs[i])
}
