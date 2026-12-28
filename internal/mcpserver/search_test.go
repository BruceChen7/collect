package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"collect/internal/model"
)

func TestSearchMatchesFiltersRanksAndPaginates(t *testing.T) {
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	items := []model.Item{
		{
			Source: model.SourceTelegram, ExternalID: "1", Kind: model.KindLink,
			Title: "Go concurrency patterns", Body: "goroutines and channels support",
			URL: "https://example.com/go", Tags: []string{"go", "backend"},
			Starred: true, SavedAt: base,
		},
		{
			Source: model.SourceRSS, ExternalID: "2", Kind: model.KindArticle,
			Title: "Cooking pasta", Body: strings.Repeat("filler ", 40) + "needle generators golang here" + strings.Repeat(" tail", 100),
			URL: "https://pasta.example/article", Tags: []string{"food"},
			Unread: true, SavedAt: base.Add(time.Hour),
		},
		{
			Source: model.SourceRaindrop, ExternalID: "3", Kind: model.KindLink,
			Title: "Привет мир", Body: "中文内容 关于 Kubernetes",
			Author: "Иван", Container: "Reading", URL: "https://k8s.example",
			Tags: []string{"k8s"}, SavedAt: base.Add(-time.Hour),
		},
	}

	res := searchItems(items, nil, SearchQuery{Query: "go"})
	if res.Total != 2 || res.Count != 2 {
		t.Fatalf("query go = %+v, want 2 matches", res)
	}
	if res.Items[0].Key != "telegram:1" || res.Items[1].Key != "rss:2" {
		t.Fatalf("query go order = %v, want title match before body match", keysOf(res.Items))
	}
	snippet := searchItems(items, nil, SearchQuery{Query: "generators"})
	if snippet.Total != 1 || !strings.Contains(snippet.Items[0].Excerpt, "generators") {
		t.Fatalf("body excerpt = %+v, want match context", snippet)
	}

	if got := searchItems(items, nil, SearchQuery{Query: "go channels"}); got.Total != 1 || got.Items[0].Key != "telegram:1" {
		t.Fatalf("multi-term query = %+v, want telegram:1", got)
	}
	if got := searchItems(items, nil, SearchQuery{Query: "привет"}); got.Total != 1 || got.Items[0].Key != "raindrop:3" {
		t.Fatalf("unicode fold query = %+v, want raindrop:3", got)
	}
	if got := searchItems(items, nil, SearchQuery{Query: "kubernetes 中文"}); got.Total != 1 || got.Items[0].Key != "raindrop:3" {
		t.Fatalf("mixed unicode query = %+v, want raindrop:3", got)
	}
	if got := searchItems(items, nil, SearchQuery{Query: "backend"}); got.Total != 1 || got.Items[0].Key != "telegram:1" {
		t.Fatalf("tag query = %+v, want telegram:1", got)
	}
	if got := searchItems(items, nil, SearchQuery{Query: "pasta.example"}); got.Total != 1 || got.Items[0].Key != "rss:2" {
		t.Fatalf("url query = %+v, want rss:2", got)
	}
	if got := searchItems(items, nil, SearchQuery{Query: "raindrop"}); got.Total != 1 || got.Items[0].Key != "raindrop:3" {
		t.Fatalf("source query = %+v, want raindrop:3", got)
	}

	starred := searchItems(items, nil, SearchQuery{Starred: boolPtr(true)})
	if starred.Total != 1 || starred.Items[0].Key != "telegram:1" {
		t.Fatalf("starred filter = %+v, want telegram:1", starred)
	}
	unread := searchItems(items, nil, SearchQuery{Unread: boolPtr(true)})
	if unread.Total != 1 || unread.Items[0].Key != "rss:2" {
		t.Fatalf("unread filter = %+v, want rss:2", unread)
	}
	bySource := searchItems(items, nil, SearchQuery{Source: "rss"})
	if bySource.Total != 1 || bySource.Items[0].Key != "rss:2" {
		t.Fatalf("source filter = %+v, want rss:2", bySource)
	}
	byTag := searchItems(items, nil, SearchQuery{Tag: "BACKEND"})
	if byTag.Total != 1 || byTag.Items[0].Key != "telegram:1" {
		t.Fatalf("tag filter = %+v, want telegram:1", byTag)
	}

	all := searchItems(items, nil, SearchQuery{})
	if got := keysOf(all.Items); len(got) != 3 || got[0] != "rss:2" || got[1] != "telegram:1" || got[2] != "raindrop:3" {
		t.Fatalf("empty query order = %v, want newest first", got)
	}
	page := searchItems(items, nil, SearchQuery{Limit: 1, Offset: 1})
	if page.Total != 3 || page.Count != 1 || !page.HasMore || page.Items[0].Key != "telegram:1" {
		t.Fatalf("page = %+v, want second item with more", page)
	}
	last := searchItems(items, nil, SearchQuery{Limit: 1, Offset: 2})
	if last.Count != 1 || last.HasMore || last.Items[0].Key != "raindrop:3" {
		t.Fatalf("last page = %+v", last)
	}
	past := searchItems(items, nil, SearchQuery{Offset: 9})
	if past.Total != 3 || past.Count != 0 || len(past.Items) != 0 || past.HasMore {
		t.Fatalf("past-end page = %+v", past)
	}
}

func TestSearchMixedScriptCaseFold(t *testing.T) {
	items := []model.Item{{
		Source: model.SourceRSS, ExternalID: "mixed", Kind: model.KindArticle,
		Title: "Go语言入门", Body: "中文ABC 与 Kubernetes", SavedAt: time.Unix(1, 0),
	}}
	for _, query := range []string{"go语言", "GO语言", "中文abc", "中文"} {
		if got := searchItems(items, nil, SearchQuery{Query: query}); got.Total != 1 {
			t.Fatalf("query %q = %+v, want 1 match", query, got)
		}
	}
	if got := searchItems(items, nil, SearchQuery{Query: "missing语言"}); got.Total != 0 {
		t.Fatalf("query missing语言 = %+v, want no match", got)
	}
}

func TestSearchUsesProvidedFullBodies(t *testing.T) {
	it := model.Item{
		Source: model.SourceRSS, ExternalID: "deep", Kind: model.KindArticle,
		Title: "Short meta", Body: "truncated prefix", SavedAt: time.Unix(1, 0),
	}
	if got := searchItems([]model.Item{it}, nil, SearchQuery{Query: "buried"}); got.Total != 0 {
		t.Fatalf("meta-only search = %+v, want no match", got)
	}
	got := searchItems([]model.Item{it}, []string{"long body with buried word"}, SearchQuery{Query: "buried"})
	if got.Total != 1 || !strings.Contains(got.Items[0].Excerpt, "buried") {
		t.Fatalf("full body search = %+v, want match", got)
	}
}

func TestNormalizeSearchQuery(t *testing.T) {
	q, err := normalizeSearchQuery(SearchQuery{Query: "  go  ", Source: " RSS ", Tag: " backend "})
	if err != nil {
		t.Fatal(err)
	}
	if q.Query != "go" || q.Source != "rss" || q.Tag != "backend" || q.Limit != defaultSearchLimit {
		t.Fatalf("normalized = %+v", q)
	}
	for _, bad := range []SearchQuery{
		{Source: "x"},
		{Limit: -1},
		{Limit: 101},
		{Offset: -1},
	} {
		if _, err := normalizeSearchQuery(bad); err == nil {
			t.Fatalf("normalizeSearchQuery(%+v) succeeded, want error", bad)
		}
	}
}

func TestSliceBodyUsesRuneOffsets(t *testing.T) {
	body := "一二三四"
	if got, total, truncated := sliceBody(body, 1, 2); got != "二三" || total != 4 || !truncated {
		t.Fatalf("sliceBody(1,2) = %q, %d, %v", got, total, truncated)
	}
	if got, total, truncated := sliceBody(body, 2, 10); got != "三四" || total != 4 || truncated {
		t.Fatalf("sliceBody(2,10) = %q, %d, %v", got, total, truncated)
	}
	if got, total, truncated := sliceBody(body, 9, 2); got != "" || total != 4 || truncated {
		t.Fatalf("sliceBody(9,2) = %q, %d, %v", got, total, truncated)
	}
}

func TestMakeSnippetCollapsesWhitespaceAndBoundsRunes(t *testing.T) {
	if got := makeSnippet("  hello \n\t world  ", nil, false, maxSnippetRunes); got != "hello world" {
		t.Fatalf("whitespace snippet = %q", got)
	}
	long := strings.Repeat("word ", 10000)
	got := makeSnippet(long, nil, false, 10)
	if got != "word word …" {
		t.Fatalf("bounded snippet = %q", got)
	}
	cjk := strings.Repeat("中文", 100)
	got = makeSnippet(cjk, nil, false, 5)
	if got != "中文中文中…" || !utf8.ValidString(got) {
		t.Fatalf("cjk snippet = %q", got)
	}
}

func keysOf(items []SearchItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Key
	}
	return out
}

func TestSearchContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := searchItemsContext(ctx, []model.Item{{
		Source: model.SourceRSS, ExternalID: "1", Kind: model.KindText, Title: "x",
	}}, nil, SearchQuery{Query: "x"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("searchItemsContext err = %v, want context.Canceled", err)
	}
}
