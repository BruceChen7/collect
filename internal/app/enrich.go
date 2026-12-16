package app

import (
	"context"
	"sync"
	"time"

	"collect/internal/model"
)

func (a *app) runEnrichment(
	pending []model.Item,
	workers int,
	perItemTimeout time.Duration,
	enrich func(context.Context, model.Item) (model.Item, bool),
	commit func(model.Item) bool,
	done func(),
) {
	ctx := a.cx.Context()
	cx := a.cx
	go func() {
		sem := make(chan struct{}, workers)
		var wg sync.WaitGroup
		for _, item := range pending {
			if ctx.Err() != nil {
				break
			}
			it := item
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				ectx, cancel := context.WithTimeout(ctx, perItemTimeout)
				updated, changed := enrich(ectx, it)
				cancel()
				if !changed {
					return
				}
				cx.Post(func() {
					if commit(updated) {
						a.refresh()
					}
				})
			}()
		}
		wg.Wait()
		if done != nil {
			cx.Post(done)
		}
	}()
}
