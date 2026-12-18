package app

import (
	"context"
	"net/http"
	"time"

	"collect/internal/model"
	xsource "collect/internal/sources/x"
)

const xPreviewWorkers = 4

var fetchXPreview = xsource.FetchXPreview

func (a *app) startXPreviewEnrichment() {
	if a.xPreviewBusy {
		return
	}
	if a.xPreviewTried == nil {
		a.xPreviewTried = map[string]bool{}
	}
	var pending []model.Item
	for _, it := range a.st.Items() {
		if !xsource.NeedsXPreview(it) || a.xPreviewTried[it.Key()] {
			continue
		}
		a.xPreviewTried[it.Key()] = true
		pending = append(pending, it)
	}
	if len(pending) == 0 {
		return
	}
	a.xPreviewBusy = true
	client := &http.Client{Timeout: 15 * time.Second}
	a.runEnrichment(
		pending,
		xPreviewWorkers,
		15*time.Second,
		func(ctx context.Context, it model.Item) (model.Item, bool) {
			preview, err := fetchXPreview(ctx, client, it.URL)
			if err != nil || preview.Empty() {
				return it, false
			}
			return xsource.ApplyXPreview(it, preview)
		},
		nil,
		func(updated []model.Item) int {
			a.st.Upsert(updated)
			return len(updated)
		},
		func() {
			a.xPreviewBusy = false
			a.startXPreviewEnrichment()
		},
	)
}
