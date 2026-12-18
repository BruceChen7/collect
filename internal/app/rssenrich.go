package app

import (
	"context"
	"net/http"
	"time"

	"collect/internal/model"
	"collect/internal/sources/rss"
)

const (
	rssEnrichWorkers = 4
	rssEnrichBatch   = 30
	rssEnrichTimeout = 15 * time.Second
)

var (
	rssArticleHTTPClient = &http.Client{Timeout: 20 * time.Second}
	rssArticleExtractor  = &rss.ArticleExtractor{HTTP: rssArticleHTTPClient}
	fetchRSSArticle      = rssArticleExtractor.ExtractArticle
)

func (a *app) startRSSEnrichment() {
	if a.rssEnrichBusy {
		return
	}
	if a.rssEnrichTried == nil {
		a.rssEnrichTried = map[string]bool{}
	}
	items := a.st.Items()
	selectedKey := a.sel.Get()
	var pending []model.Item
	take := func(it model.Item) {
		if len(pending) >= rssEnrichBatch || !rss.NeedsFullText(it) || a.rssEnrichTried[it.Key()] {
			return
		}
		a.rssEnrichTried[it.Key()] = true
		pending = append(pending, it)
	}
	for _, it := range items {
		if it.Key() == selectedKey {
			take(it)
		}
	}
	for _, it := range items {
		if it.Key() == selectedKey {
			continue
		}
		take(it)
	}
	if len(pending) == 0 {
		return
	}
	extract := fetchRSSArticle
	a.rssEnrichBusy = true
	a.runEnrichment(
		pending,
		rssEnrichWorkers,
		rssEnrichTimeout,
		func(ctx context.Context, it model.Item) (model.Item, bool) {
			extracted, err := extract(ctx, rss.FullTextURL(it))
			if err != nil {
				return it, false
			}
			return rss.ApplyExtracted(it, extracted)
		},
		func(it model.Item) bool { return it.Key() == selectedKey },
		func(updated []model.Item) int {
			changed := 0
			for _, it := range updated {
				if a.st.SetExtractedText(it.Key(), it.URL, it.Body, it.ExtractedHTML, it.FullText, it.FullTextChecked, it.HTMLChecked) {
					changed++
				}
			}
			return changed
		},
		func() {
			a.rssEnrichBusy = false
			a.startRSSEnrichment()
		},
	)
}
