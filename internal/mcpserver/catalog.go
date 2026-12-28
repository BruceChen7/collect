package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
	"unsafe"

	"collect/internal/model"
	"collect/internal/store"
)

const defaultIdleRelease = 30 * time.Second

type Catalog struct {
	path        string
	idleRelease time.Duration

	mu       sync.Mutex
	current  *snapshot
	lastUsed time.Time
	timer    *time.Timer
}

type snapshot struct {
	stamp   fileStamp
	info    os.FileInfo
	path    string
	data    *dataset
	readers sync.Pool
}

type fileStamp struct {
	modTime time.Time
	size    int64
}

func NewCatalog(dataDir string) *Catalog {
	return &Catalog{
		path:        filepath.Join(dataDir, "items.json"),
		idleRelease: defaultIdleRelease,
	}
}

func (c *Catalog) Search(q SearchQuery) (SearchResult, error) {
	return c.SearchContext(context.Background(), q)
}

func (c *Catalog) SearchContext(ctx context.Context, q SearchQuery) (SearchResult, error) {
	norm, err := normalizeSearchQuery(q)
	if err != nil {
		return SearchResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	snap, err := c.snapshot()
	if err != nil {
		return SearchResult{}, err
	}
	return runSearch(ctx, snap.data, norm, snap.newBodyReader)
}

func (c *Catalog) Item(key string) (model.Item, bool, error) {
	snap, err := c.snapshot()
	if err != nil {
		return model.Item{}, false, err
	}
	idx, ok := snap.data.index(key)
	if !ok {
		return model.Item{}, false, nil
	}
	it := snap.data.item(idx)
	if snap.data.offloaded(idx) {
		reader := store.NewContentReader(c.path)
		if body, ok := reader.BodyParts(it.Source, it.ExternalID); ok {
			it.Body = string(body)
		}
	}
	return it, true, nil
}

func (c *Catalog) snapshot() (*snapshot, error) {
	info, err := os.Stat(c.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("Collect data file not found: %s (set --data-dir or %s)", c.path, DataDirEnv)
		}
		return nil, fmt.Errorf("read Collect data file %s: %w", c.path, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil && c.current.sameFile(info) {
		c.touchLocked()
		return c.current, nil
	}
	data, err := loadDataset(c.path, info.Size())
	if err != nil {
		return nil, fmt.Errorf("load Collect data file %s: %w", c.path, err)
	}
	c.current = &snapshot{
		stamp: fileStamp{modTime: info.ModTime(), size: info.Size()},
		info:  info,
		path:  c.path,
		data:  data,
	}
	c.touchLocked()
	return c.current, nil
}

func (c *Catalog) touchLocked() {
	c.lastUsed = time.Now()
	if c.idleRelease <= 0 {
		return
	}
	if c.timer == nil {
		c.timer = time.AfterFunc(c.idleRelease, c.expire)
		return
	}
	c.timer.Reset(c.idleRelease)
}

func (c *Catalog) expire() {
	c.mu.Lock()
	if c.current == nil {
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
		}
		c.mu.Unlock()
		return
	}
	if wait := c.idleRelease - time.Since(c.lastUsed); wait > 0 {
		c.timer.Reset(wait)
		c.mu.Unlock()
		return
	}
	c.current = nil
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
	debug.FreeOSMemory()
}

func (sn *snapshot) sameFile(info os.FileInfo) bool {
	return sn.info != nil &&
		sn.stamp.modTime.Equal(info.ModTime()) &&
		sn.stamp.size == info.Size() &&
		os.SameFile(sn.info, info)
}

func (sn *snapshot) newBodyReader() bodyReader {
	if r, ok := sn.readers.Get().(*snapshotBodyReader); ok {
		return r
	}
	return &snapshotBodyReader{
		data:    sn.data,
		content: store.NewContentReader(sn.path),
		pool:    &sn.readers,
	}
}

type snapshotBodyReader struct {
	data    *dataset
	content *store.ContentReader
	pool    *sync.Pool
}

func (r *snapshotBodyReader) Body(i int) string {
	if !r.data.offloaded(i) {
		return r.data.inlineBody(i)
	}
	body, ok := r.content.BodyParts(r.data.source(i), r.data.externalID(i))
	if !ok || len(body) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(body), len(body))
}

func (r *snapshotBodyReader) Release() {
	r.pool.Put(r)
}
