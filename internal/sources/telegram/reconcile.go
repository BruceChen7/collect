package telegram

import (
	"slices"
	"strconv"
	"time"

	"github.com/gotd/td/tg"

	"collect/internal/model"
)

type TelegramReconcile struct {
	Updated      []model.Item
	Deleted      []string
	MediaChanged []string
}

// ReconcileTelegram compares local Telegram items against messages fetched by
// ID: a missing message is deleted upstream, a changed one is updated while
// local state (starred/unread) stays with the store. Messages the map does
// not hold are treated as deleted; callers must pass a complete map.
func ReconcileTelegram(existing []model.Item, msgs map[int]*tg.Message, now time.Time) TelegramReconcile {
	var out TelegramReconcile
	for _, old := range existing {
		if old.Source != model.SourceTelegram {
			continue
		}
		id, err := strconv.Atoi(old.ExternalID)
		if err != nil || id <= 0 {
			continue
		}
		msg, ok := msgs[id]
		if !ok || msg == nil {
			out.Deleted = append(out.Deleted, old.Key())
			continue
		}
		mapped, ok := MapTelegramMessage(msg, now)
		if !ok {
			continue
		}
		if !telegramContentChanged(old, mapped) {
			continue
		}
		out.Updated = append(out.Updated, mapped)
		if telegramMediaChanged(old.Media, mapped.Media) {
			out.MediaChanged = append(out.MediaChanged, old.Key())
		}
	}
	return out
}

func telegramContentChanged(old, next model.Item) bool {
	return old.Kind != next.Kind ||
		old.Title != next.Title ||
		old.Body != next.Body ||
		old.URL != next.URL ||
		old.Author != next.Author ||
		old.Container != next.Container ||
		!slices.Equal(old.Tags, next.Tags) ||
		telegramMediaChanged(old.Media, next.Media)
}

func telegramMediaChanged(a, b []model.Media) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i].URL != b[i].URL || a[i].MIME != b[i].MIME || a[i].Width != b[i].Width || a[i].Height != b[i].Height {
			return true
		}
	}
	return false
}
