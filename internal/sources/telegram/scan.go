package telegram

import (
	"context"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const (
	scanHistoryLimit       = 100
	scanFloodRetries       = 8
	scanTransientRetries   = 2
	scanTransientRetryWait = time.Second
)

// ScanTelegramHistory pages Saved Messages newest-first until minID is covered
// and returns every mapped message by ID.
func ScanTelegramHistory(ctx context.Context, fetch TelegramHistoryFetcher, minID, limit int, sleep func(context.Context, time.Duration) error) (map[int]*tg.Message, error) {
	if limit <= 0 {
		limit = scanHistoryLimit
	}
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	out := map[int]*tg.Message{}
	offsetID := 0
	floodRetries := 0
	for {
		var page TelegramHistoryPage
		var err error
		transientRetries := 0
		for {
			page, err = fetch(ctx, 0, offsetID, limit)
			if err == nil {
				break
			}
			if d, ok := tgerr.AsFloodWait(err); ok {
				if floodRetries >= scanFloodRetries {
					return nil, err
				}
				floodRetries++
				if serr := sleep(ctx, min(d+time.Second, 120*time.Second)); serr != nil {
					return nil, serr
				}
				continue
			}
			if transientRetries >= scanTransientRetries || ctx.Err() != nil {
				return nil, err
			}
			transientRetries++
			if serr := sleep(ctx, time.Duration(transientRetries)*scanTransientRetryWait); serr != nil {
				return nil, serr
			}
		}
		for _, msg := range page.Messages {
			if msg != nil {
				out[msg.ID] = msg
			}
		}
		if page.RawCount < limit || page.MinID <= 0 || page.MinID <= minID {
			return out, nil
		}
		if offsetID > 0 && page.MinID >= offsetID {
			return out, nil
		}
		offsetID = page.MinID
	}
}
