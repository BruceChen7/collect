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
	if a.rssEnrich.running() {
		return
	}
	selectedKey := a.selection.Get().key
	eligible := func(it model.Item) bool {
		return rss.NeedsFullText(it) && !a.rssEnrich.triedKey(it.Key())
	}
	bulk := a.canBackgroundFetch()
	var selectedItem model.Item
	selectedFound := false
	var candidates []model.Item
	for _, it := range a.st.Items() {
		if it.Key() == selectedKey {
			selectedItem = it
			selectedFound = true
		} else if bulk && len(candidates) < rssEnrichBatch && eligible(it) {
			candidates = append(candidates, it)
		}
		if (selectedKey == "" || selectedFound) && (!bulk || len(candidates) >= rssEnrichBatch) {
			break
		}
	}
	var pending []model.Item
	take := func(it model.Item) bool {
		if len(pending) >= rssEnrichBatch || !eligible(it) {
			return len(pending) >= rssEnrichBatch
		}
		a.rssEnrich.claim(it.Key())
		pending = append(pending, a.st.WithContent(it))
		return len(pending) >= rssEnrichBatch
	}
	if selectedFound {
		take(selectedItem)
	}
	for _, it := range candidates {
		if take(it) {
			break
		}
	}
	if len(pending) == 0 {
		return
	}
	extract := fetchRSSArticle
	a.rssEnrich.begin()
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
			a.rssEnrich.finish()
			a.startRSSEnrichment()
		},
	)
}
