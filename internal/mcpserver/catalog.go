package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"collect/internal/model"
	"collect/internal/store"
)

type Catalog struct {
	path string

	mu      sync.Mutex
	current *snapshot
}

type snapshot struct {
	stamp fileStamp
	info  os.FileInfo
	store *store.Snapshot
	items []model.Item
	index map[string]int

	bodiesMu sync.Mutex
	bodies   []string
}

type fileStamp struct {
	modTime time.Time
	size    int64
}

func NewCatalog(dataDir string) *Catalog {
	return &Catalog{path: filepath.Join(dataDir, "items.json")}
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
	var bodies []string
	if norm.Query != "" {
		bodies, err = snap.fullBodies(ctx)
		if err != nil {
			return SearchResult{}, err
		}
	}
	return searchItemsContext(ctx, snap.items, bodies, norm)
}

func (c *Catalog) Item(key string) (model.Item, bool, error) {
	snap, err := c.snapshot()
	if err != nil {
		return model.Item{}, false, err
	}
	pos, ok := snap.index[key]
	if !ok {
		return model.Item{}, false, nil
	}
	return snap.store.WithContent(snap.items[pos]), true, nil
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
		return c.current, nil
	}
	ro, err := store.OpenSnapshot(c.path)
	if err != nil {
		return nil, fmt.Errorf("load Collect data file %s: %w", c.path, err)
	}
	items := ro.Items()
	index := make(map[string]int, len(items))
	for i, it := range items {
		index[it.Key()] = i
	}
	c.current = &snapshot{
		stamp: fileStamp{modTime: info.ModTime(), size: info.Size()},
		info:  info,
		store: ro,
		items: items,
		index: index,
	}
	return c.current, nil
}

func (sn *snapshot) sameFile(info os.FileInfo) bool {
	return sn.info != nil &&
		sn.stamp.modTime.Equal(info.ModTime()) &&
		sn.stamp.size == info.Size() &&
		os.SameFile(sn.info, info)
}

func (sn *snapshot) fullBodies(ctx context.Context) ([]string, error) {
	sn.bodiesMu.Lock()
	defer sn.bodiesMu.Unlock()
	if sn.bodies != nil {
		return sn.bodies, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bodies, complete, err := sn.loadBodies(ctx)
	if err != nil {
		return nil, err
	}
	if complete {
		sn.bodies = bodies
	}
	return bodies, nil
}

func (sn *snapshot) loadBodies(ctx context.Context) ([]string, bool, error) {
	bodies := make([]string, len(sn.items))
	workers := min(runtime.GOMAXPROCS(0), 8, len(sn.items))
	if workers < 1 {
		workers = 1
	}
	var next atomic.Int64
	var degraded atomic.Bool
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				i := int(next.Add(1) - 1)
				if i >= len(sn.items) {
					return
				}
				it := sn.items[i]
				if content, ok := sn.store.StoredContent(it.Key()); ok {
					bodies[i] = content.Body
				} else if it.Offloaded {
					bodies[i] = it.Body
					degraded.Store(true)
				} else {
					bodies[i] = it.Body
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return bodies, !degraded.Load(), nil
}
