package main

import (
	"net/http"
	"sync"
	"time"

	"collect/internal/model"
	"collect/internal/sources"
)

var fetchXPreview = sources.FetchXPreview

func (a *app) startXPreviewEnrichment() {
	if a.xPreviewBusy {
		return
	}
	if a.xPreviewTried == nil {
		a.xPreviewTried = map[string]bool{}
	}
	var pending []model.Item
	for _, it := range a.st.Items() {
		if !sources.NeedsXPreview(it) || a.xPreviewTried[it.Key()] {
			continue
		}
		a.xPreviewTried[it.Key()] = true
		pending = append(pending, it)
	}
	if len(pending) == 0 {
		return
	}
	a.xPreviewBusy = true
	ctx := a.cx.Context()
	cx := a.cx
	client := &http.Client{Timeout: 15 * time.Second}
	go func() {
		sem := make(chan struct{}, 4)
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
				preview, err := fetchXPreview(ctx, client, it.URL)
				if err != nil || preview.Empty() {
					return
				}
				updated, changed := sources.ApplyXPreview(it, preview)
				if !changed {
					return
				}
				cx.Post(func() {
					a.st.Upsert([]model.Item{updated})
					a.refresh()
				})
			}()
		}
		wg.Wait()
		cx.Post(func() {
			a.xPreviewBusy = false
			a.startXPreviewEnrichment()
		})
	}()
}
