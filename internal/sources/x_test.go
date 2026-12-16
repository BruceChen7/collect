package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"collect/internal/model"
)

func TestParseXStatusURL(t *testing.T) {
	cases := []struct {
		raw, canonical, handle, id string
		ok                         bool
	}{
		{"https://x.com/dingyi/status/2133048723819430118?a=o3s&s=35", "https://x.com/dingyi/status/2133048723819430118", "dingyi", "2133048723819430118", true},
		{"https://twitter.com/Ding/status/42/photo/1", "https://x.com/Ding/status/42", "Ding", "42", true},
		{"https://mobile.twitter.com/foo/status/7", "https://x.com/foo/status/7", "foo", "7", true},
		{"https://x.com/i/web/status/99", "https://x.com/i/status/99", "i", "99", true},
		{"https://fxtwitter.com/alice/status/123?s=19", "https://x.com/alice/status/123", "alice", "123", true},
		{"https://fixupx.com/bob/status/456", "https://x.com/bob/status/456", "bob", "456", true},
		{"https://fixvx.com/carol/status/789", "https://x.com/carol/status/789", "carol", "789", true},
		{"https://vxtwitter.com/dave/status/321", "https://x.com/dave/status/321", "dave", "321", true},
		{"https://x.com/foo", "", "", "", false},
		{"https://example.com/foo/status/1", "", "", "", false},
		{"", "", "", "", false},
	}
	for _, c := range cases {
		canonical, handle, id, ok := ParseXStatusURL(c.raw)
		if ok != c.ok || canonical != c.canonical || handle != c.handle || id != c.id {
			t.Errorf("ParseXStatusURL(%q) = %q,%q,%q,%v want %q,%q,%q,%v", c.raw, canonical, handle, id, ok, c.canonical, c.handle, c.id, c.ok)
		}
	}
}

func TestParseXSyndicationMediaAndText(t *testing.T) {
	data := []byte(`{
		"__typename":"Tweet",
		"text":"太牛逼了！第一次注册 &amp; https://t.co/0t5oMhmJ2F https://t.co/pGbFYIJf7z",
		"user":{"name":"鸟叔本鸟","screen_name":"niaoshu"},
		"entities":{
			"urls":[{"url":"https://t.co/0t5oMhmJ2F","expanded_url":"https://oracle.com/cloud/free"}],
			"media":[{"url":"https://t.co/pGbFYIJf7z"}]
		},
		"mediaDetails":[{
			"type":"photo",
			"media_url_https":"https://pbs.twimg.com/media/HYSuzN5asAAGi2P.jpg",
			"original_info":{"width":828,"height":1792}
		}]
	}`)
	p, err := parseXSyndication(data, "i", "2127018047257080216")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "鸟叔本鸟 (@niaoshu)" || p.Author != p.Title {
		t.Fatalf("title/author = %q / %q", p.Title, p.Author)
	}
	if p.URL != "https://x.com/niaoshu/status/2127018047257080216" {
		t.Fatalf("url = %q", p.URL)
	}
	if !strings.Contains(p.Body, "https://oracle.com/cloud/free") || strings.Contains(p.Body, "t.co/") || !strings.Contains(p.Body, "&") {
		t.Fatalf("body = %q", p.Body)
	}
	if p.Media == nil || p.Media.URL != "https://pbs.twimg.com/media/HYSuzN5asAAGi2P.jpg" || p.Media.MIME != "image/jpeg" || p.Media.Width != 828 || p.Media.Height != 1792 {
		t.Fatalf("media = %+v", p.Media)
	}
}

func TestParseXSyndicationCardPreview(t *testing.T) {
	data := []byte(`{
		"__typename":"Tweet",
		"text":"OpenKodo 速度还可以",
		"user":{"name":"Ding","screen_name":"dingyi"},
		"card":{"name":"summary_large_image","binding_values":{
			"photo_image_full_size_large":{"image_value":{"url":"https://pbs.twimg.com/card_img/1/abc?format=png&name=800x419","width":800,"height":419}},
			"description":{"string_value":"A preview card description"}
		}}
	}`)
	p, err := parseXSyndication(data, "dingyi", "2133048723819430118")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Ding (@dingyi)" || p.Body != "OpenKodo 速度还可以" {
		t.Fatalf("title/body = %q / %q", p.Title, p.Body)
	}
	if p.Media == nil || !strings.HasPrefix(p.Media.URL, "https://pbs.twimg.com/card_img/1/abc") || p.Media.MIME != "image/png" || p.Media.Width != 800 || p.Media.Height != 419 {
		t.Fatalf("card media = %+v", p.Media)
	}
	empty, err := parseXSyndication([]byte(`{"__typename":"TweetTombstone"}`), "dingyi", "1")
	if err == nil || !empty.Empty() {
		t.Fatalf("tombstone = %+v err=%v, want empty error", empty, err)
	}
}

func TestParseXSyndicationCardTextFallback(t *testing.T) {
	data := []byte(`{
		"text":"",
		"user":{"name":"Ding","screen_name":"dingyi"},
		"card":{"binding_values":{
			"title":{"string_value":"Compiler Engineering Resources"},
			"description":{"string_value":"A curated collection of resources."}
		}}
	}`)
	p, err := parseXSyndication(data, "dingyi", "42")
	if err != nil {
		t.Fatal(err)
	}
	if p.Body != "Compiler Engineering Resources\n\nA curated collection of resources." {
		t.Fatalf("body = %q", p.Body)
	}
	if p.Media != nil {
		t.Fatalf("unexpected media = %+v", p.Media)
	}
}

func TestFetchXPreviewFallsBackToOEmbed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tweet-result":
			http.NotFound(w, r)
		case "/oembed":
			if got := r.URL.Query().Get("url"); got != "https://x.com/dingyi/status/12345" {
				t.Errorf("oembed url = %q", got)
			}
			json.NewEncoder(w).Encode(map[string]string{
				"author_name": "Ding",
				"author_url":  "https://x.com/dingyi",
				"html":        `<blockquote class="twitter-tweet"><p lang="zh" dir="ltr">Hello &amp; world <a href="https://t.co/x">https://t.co/x</a></p>&mdash; Ding (@dingyi) <a href="https://x.com/dingyi/status/12345">Dec 16</a></blockquote>`,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	origSyndication, origOEmbed := xSyndicationBase, xOEmbedBase
	xSyndicationBase, xOEmbedBase = srv.URL, srv.URL
	defer func() { xSyndicationBase, xOEmbedBase = origSyndication, origOEmbed }()

	p, err := FetchXPreview(context.Background(), srv.Client(), "https://twitter.com/dingyi/status/12345?a=1")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Ding (@dingyi)" || p.Author != "Ding (@dingyi)" {
		t.Fatalf("title/author = %q / %q", p.Title, p.Author)
	}
	if p.Body != "Hello & world https://t.co/x" {
		t.Fatalf("body = %q", p.Body)
	}
	if p.URL != "https://x.com/dingyi/status/12345" || p.Media != nil {
		t.Fatalf("url/media = %q / %+v", p.URL, p.Media)
	}
}

func TestApplyXPreviewAndNeeds(t *testing.T) {
	rawURL := "https://x.com/dingyi/status/42?a=1&s=35"
	it := model.Item{
		Source: model.SourceTelegram, ExternalID: "1", Kind: model.KindLink,
		Title: rawURL, Body: rawURL, URL: rawURL,
		Unread: true, Starred: true,
	}
	if !NeedsXPreview(it) {
		t.Fatal("bare X link should need preview")
	}
	preview := LinkPreview{
		Title: "Ding (@dingyi)", Body: "tweet text", Author: "Ding (@dingyi)",
		URL:   "https://x.com/dingyi/status/42",
		Media: &model.Media{URL: "https://pbs.twimg.com/media/a.jpg", Width: 10, Height: 20},
	}
	got, changed := ApplyXPreview(it, preview)
	if !changed {
		t.Fatal("preview did not change item")
	}
	if got.Title != "Ding (@dingyi)" || got.Body != "tweet text" || got.Author != "Ding (@dingyi)" || got.URL != "https://x.com/dingyi/status/42" {
		t.Fatalf("enriched item = %+v", got)
	}
	if !got.Unread || !got.Starred {
		t.Fatalf("local state changed: %+v", got)
	}
	if len(got.Media) != 1 || got.Media[0].URL != "https://pbs.twimg.com/media/a.jpg" || got.Media[0].MIME != "image/jpeg" {
		t.Fatalf("media = %+v", got.Media)
	}
	if NeedsXPreview(got) {
		t.Fatal("enriched item still needs preview")
	}
	again, changedAgain := ApplyXPreview(got, preview)
	if changedAgain || again.Title != got.Title || again.Body != got.Body {
		t.Fatalf("second apply changed item: %+v", again)
	}

	note := model.Item{
		Source: model.SourceTelegram, ExternalID: "2", Kind: model.KindLink,
		Title: "我的备注", Body: "看看这个", URL: rawURL, Unread: true,
	}
	updated, changed := ApplyXPreview(note, preview)
	if !changed || updated.Title != "我的备注" || updated.Body != "看看这个" {
		t.Fatalf("commentary item overwritten: %+v changed=%v", updated, changed)
	}
	if updated.URL != preview.URL || updated.Author != preview.Author || len(updated.Media) != 1 {
		t.Fatalf("commentary metadata missing: %+v", updated)
	}
	if NeedsXPreview(note) {
		t.Fatal("commentary X item should not be treated as bare URL")
	}
	if NeedsXPreview(model.Item{Source: model.SourceRaindrop, Kind: model.KindLink, Title: rawURL, URL: rawURL}) {
		t.Fatal("non-Telegram item should not need X preview")
	}
	if NeedsXPreview(model.Item{Source: model.SourceTelegram, Kind: model.KindText, Title: rawURL, URL: rawURL}) {
		t.Fatal("non-link item should not need X preview")
	}
}
