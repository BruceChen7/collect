package telegram

import (
	"testing"
	"time"

	"github.com/gotd/td/tg"

	"collect/internal/model"
)

func TestReconcileTelegram(t *testing.T) {
	now := time.Unix(1700000000, 0)
	same, _ := MapTelegramMessage(&tg.Message{ID: 1, Date: 100, Message: "same text"}, now)
	oldEdited, _ := MapTelegramMessage(&tg.Message{ID: 2, Date: 100, Message: "old text"}, now)
	oldMedia, _ := MapTelegramMessage(&tg.Message{
		ID: 3, Date: 100, Message: "pic",
		Media: &tg.MessageMediaDocument{Document: &tg.Document{MimeType: "image/jpeg"}},
	}, now)
	gone, _ := MapTelegramMessage(&tg.Message{ID: 4, Date: 100, Message: "gone text"}, now)
	oddID := model.Item{Source: model.SourceTelegram, ExternalID: "bad", Kind: model.KindText, Title: "keep", Body: "keep"}
	other := model.Item{Source: model.SourceRaindrop, ExternalID: "1", Kind: model.KindArticle, Title: "other", Body: "other"}
	existing := []model.Item{same, oldEdited, oldMedia, gone, oddID, other}

	msgs := map[int]*tg.Message{
		1: {ID: 1, Date: 100, Message: "same text"},
		2: {ID: 2, Date: 100, Message: "new text"},
		3: {
			ID: 3, Date: 100, Message: "pic",
			Media: &tg.MessageMediaDocument{Document: &tg.Document{MimeType: "image/png"}},
		},
	}
	got := ReconcileTelegram(existing, msgs, now)

	if len(got.Deleted) != 1 || got.Deleted[0] != "telegram:4" {
		t.Fatalf("deleted = %v, want [telegram:4]", got.Deleted)
	}
	if len(got.Updated) != 2 {
		t.Fatalf("updated = %+v, want 2 items", got.Updated)
	}
	byID := map[string]model.Item{}
	for _, it := range got.Updated {
		byID[it.ExternalID] = it
	}
	if it := byID["2"]; it.Title != "new text" || it.Body != "new text" {
		t.Fatalf("updated 2 = %+v", it)
	}
	if it, ok := byID["3"]; !ok || len(it.Media) != 1 || it.Media[0].MIME != "image/png" {
		t.Fatalf("updated 3 = %+v", byID["3"])
	}
	if len(got.MediaChanged) != 1 || got.MediaChanged[0] != "telegram:3" {
		t.Fatalf("media changed = %v, want [telegram:3]", got.MediaChanged)
	}
}
