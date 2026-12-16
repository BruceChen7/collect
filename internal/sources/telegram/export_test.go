package telegram

import (
	"strings"
	"testing"

	"collect/internal/model"
)

func TestTelegramImportRichText(t *testing.T) {
	data := []byte(`{"messages":[
	 {"id":4821,"date":"2026-12-16T09:12:00","from":"数据工坊","message":["本周必读：",{"type":"link","text":"RSS 死了很多年","href":"https://example.com/rss"}]},
	 {"id":4822,"date":"2026-12-16T10:00:00","photo":"photos/IMG_2041.jpg","message":"京都的清晨"},
	 {"id":4823,"type":"service","message":""}
	]}`)
	items, err := ParseTelegramExport(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2 (service message skipped)", len(items))
	}
	if items[0].Title != "RSS 死了很多年" || items[0].URL != "https://example.com/rss" || items[0].Kind != model.KindLink {
		t.Fatalf("link item wrong: %+v", items[0])
	}
	if !strings.Contains(items[0].Body, "本周必读") {
		t.Fatalf("body lost prefix text: %q", items[0].Body)
	}
	if items[1].Kind != model.KindImage || items[1].Media[0].URL != "photos/IMG_2041.jpg" {
		t.Fatalf("photo item wrong: %+v", items[1])
	}
}
