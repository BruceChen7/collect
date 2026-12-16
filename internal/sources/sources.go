// Package sources adapts each collection service (Raindrop, RSS feeds,
// Telegram exports) to the unified model.Item shape. Adapters are plain Go
// with no UI dependency: they fetch over net/http or read a file, map the
// wire format, and return items for the store to merge.
package sources

import (
	"context"
	"time"

	"collect/internal/model"
)

// parseTime parses the ISO-8601 timestamps both APIs return; unparseable
// values become the zero time rather than failing the whole sync.
func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// Adapter is a syncable source.
type Adapter interface {
	Source() model.Source
	Sync(ctx context.Context) ([]model.Item, error)
}

// Importer is an adapter that reads a previously exported file instead of
// talking to a live service (Telegram Saved Messages via a tdl/Desktop
// export, for example).
type Importer interface {
	Source() model.Source
	Import(ctx context.Context) ([]model.Item, error)
}
