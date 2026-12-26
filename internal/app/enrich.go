package app

import (
	"context"
	"sync"
	"time"

	"collect/internal/model"
)

const enrichCommitBatch = 5

func (a *app) runEnrichment(
	pending []model.Item,
	workers int,
	perItemTimeout time.Duration,
	enrich func(context.Context, model.Item) (model.Item, bool),
	urgent func(model.Item) bool,
	commit func([]model.Item) int,
	done func(),
) {
	ctx := a.cx.Context()
	cx := a.cx
	go func() {
		results := make(chan model.Item, workers)
		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		go func() {
			for _, item := range pending {
				if ctx.Err() != nil {
					break
				}
				it := item
				sem <- struct{}{}
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-sem }()
					ectx, cancel := context.WithTimeout(ctx, perItemTimeout)
					updated, changed := enrich(ectx, it)
					cancel()
					if changed {
						results <- updated
					}
				}()
			}
			wg.Wait()
			close(results)
		}()
		var queued []model.Item
		flushed := false
		flush := func() {
			if len(queued) == 0 {
				return
			}
			changed := commit(queued)
			queued = nil
			if changed > 0 {
				cx.Post(a.refresh)
			}
		}
		for it := range results {
			queued = append(queued, it)
			prompt := urgent != nil && urgent(it)
			if !flushed || prompt || len(queued) >= enrichCommitBatch {
				flush()
				flushed = true
			}
		}
		flush()
		if done != nil {
			cx.Post(done)
		}
	}()
}
