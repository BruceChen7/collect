package sources

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"collect/internal/model"
)

type TelegramHistoryPage struct {
	Messages []*tg.Message
	RawCount int
	MinID    int
}

type TelegramHistoryFetcher func(ctx context.Context, minID, offsetID, limit int) (TelegramHistoryPage, error)

var errTelegramPagingNoProgress = errors.New("history paging made no progress")

func TelegramWatermark(items []model.Item) int {
	max := 0
	for _, it := range items {
		if it.Source != model.SourceTelegram {
			continue
		}
		if n, err := strconv.Atoi(it.ExternalID); err == nil && n > max {
			max = n
		}
	}
	return max
}

func CatchUpTelegram(ctx context.Context, fetch TelegramHistoryFetcher, watermark, limit int, now time.Time, sleep func(context.Context, time.Duration) error) ([]model.Item, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	var out []model.Item
	maxSeen := watermark
	offsetID := 0
	floodRetries := 0
	for {
		page, err := fetch(ctx, watermark, offsetID, limit)
		if err != nil {
			if d, ok := tgerr.AsFloodWait(err); ok && floodRetries < 5 {
				floodRetries++
				wait := d + time.Second
				if wait > 120*time.Second {
					wait = 120 * time.Second
				}
				if serr := sleep(ctx, wait); serr != nil {
					return out, watermark, serr
				}
				continue
			}
			return out, watermark, err
		}
		for _, msg := range page.Messages {
			if msg == nil {
				continue
			}
			if msg.ID > maxSeen {
				maxSeen = msg.ID
			}
			if it, ok := MapTelegramMessage(msg, now); ok {
				out = append(out, it)
			}
		}
		if page.RawCount >= limit && page.MinID == 0 {
			return out, watermark, errTelegramPagingNoProgress
		}
		if page.RawCount < limit {
			break
		}
		if page.MinID <= watermark {
			break
		}
		if offsetID > 0 && page.MinID >= offsetID {
			return out, watermark, errTelegramPagingNoProgress
		}
		offsetID = page.MinID
	}
	return out, maxSeen, nil
}

func MapTelegramMessage(msg *tg.Message, now time.Time) (model.Item, bool) {
	if msg == nil || msg.ID <= 0 {
		return model.Item{}, false
	}
	text := strings.TrimSpace(msg.Message)
	link, linkText := telegramMessageLink(msg)
	if link == "" {
		link = telegramWebPageURL(msg)
	}
	media, mediaKind, hasMedia, hasPlaceholder := telegramMessageMedia(msg)
	if text == "" && link == "" && !hasMedia && !hasPlaceholder {
		return model.Item{}, false
	}
	kind := mediaKind
	if kind == "" {
		switch {
		case link != "":
			kind = model.KindLink
		case hasPlaceholder && text == "":
			kind = model.KindFile
		default:
			kind = model.KindText
		}
	}
	var title string
	if kind == model.KindLink && linkText != "" {
		title = linkText
	} else {
		title = firstLine(text)
	}
	if title == "" {
		title = link
	}
	if title == "" && hasMedia {
		switch mediaKind {
		case model.KindImage:
			title = "[图片]"
		case model.KindVideo:
			title = "[视频]"
		default:
			title = "[文件]"
		}
	}
	if title == "" && hasPlaceholder {
		title = "[媒体]"
	}
	author := ""
	if fwd, ok := msg.GetFwdFrom(); ok {
		author = fwd.FromName
	}
	it := model.Item{
		Source:     model.SourceTelegram,
		ExternalID: strconv.Itoa(msg.ID),
		Kind:       kind,
		Title:      trunc(title, 120),
		Body:       text,
		URL:        link,
		Author:     author,
		Container:  "Telegram Saved Messages",
		Unread:     true,
		SavedAt:    time.Unix(int64(msg.Date), 0),
		SyncedAt:   now,
		Raw:        []byte(fmt.Sprintf(`{"id":%d,"date":%d}`, msg.ID, msg.Date)),
	}
	if hasMedia {
		it.Media = []model.Media{media}
	}
	return it, true
}

func telegramMessageLink(msg *tg.Message) (string, string) {
	var urlLink, textURL, textURLText string
	for _, e := range msg.Entities {
		switch v := e.(type) {
		case *tg.MessageEntityTextURL:
			if textURL == "" && v.URL != "" {
				if text := utf16Slice(msg.Message, v.Offset, v.Length); text != "" {
					textURL = v.URL
					textURLText = text
				}
			}
		case *tg.MessageEntityURL:
			if urlLink == "" {
				if s := utf16Slice(msg.Message, v.Offset, v.Length); strings.HasPrefix(s, "http") {
					urlLink = s
				}
			}
		}
	}
	if textURL != "" {
		return textURL, textURLText
	}
	return urlLink, ""
}

func telegramWebPageURL(msg *tg.Message) string {
	wp, ok := msg.Media.(*tg.MessageMediaWebPage)
	if !ok {
		return ""
	}
	page, ok := wp.Webpage.(*tg.WebPage)
	if !ok {
		return ""
	}
	return page.URL
}

func telegramMessageMedia(msg *tg.Message) (model.Media, model.Kind, bool, bool) {
	switch v := msg.Media.(type) {
	case nil, *tg.MessageMediaEmpty, *tg.MessageMediaWebPage:
		return model.Media{}, "", false, false
	case *tg.MessageMediaPhoto:
		ph, ok := v.Photo.(*tg.Photo)
		if !ok {
			return model.Media{}, "", false, true
		}
		w, h := largestPhotoSize(ph.Sizes)
		return model.Media{MIME: "image/jpeg", Width: w, Height: h}, model.KindImage, true, false
	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok {
			return model.Media{}, "", false, true
		}
		kind := model.KindFile
		switch {
		case strings.HasPrefix(doc.MimeType, "video/"):
			kind = model.KindVideo
		case strings.HasPrefix(doc.MimeType, "image/"):
			kind = model.KindImage
		}
		return model.Media{MIME: doc.MimeType}, kind, true, false
	default:
		return model.Media{}, "", false, true
	}
}

func TelegramThumbLocation(msg *tg.Message) (tg.InputFileLocationClass, bool) {
	if msg == nil {
		return nil, false
	}
	switch v := msg.Media.(type) {
	case *tg.MessageMediaPhoto:
		ph, ok := v.Photo.(*tg.Photo)
		if !ok {
			return nil, false
		}
		thumb, ok := chooseThumbSize(ph.Sizes)
		if !ok {
			return nil, false
		}
		return &tg.InputPhotoFileLocation{
			ID: ph.ID, AccessHash: ph.AccessHash, FileReference: ph.FileReference, ThumbSize: thumb,
		}, true
	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok {
			return nil, false
		}
		thumb, ok := chooseThumbSize(doc.Thumbs)
		if !ok {
			return nil, false
		}
		return &tg.InputDocumentFileLocation{
			ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference, ThumbSize: thumb,
		}, true
	}
	return nil, false
}

func chooseThumbSize(sizes []tg.PhotoSizeClass) (string, bool) {
	bestType := ""
	bestArea := 0
	for _, s := range sizes {
		ps, ok := s.(*tg.PhotoSize)
		if !ok || ps.W <= 0 || ps.H <= 0 {
			continue
		}
		if ps.Type == "m" {
			return "m", true
		}
		if area := ps.W * ps.H; bestType == "" || area < bestArea {
			bestType, bestArea = ps.Type, area
		}
	}
	if bestType != "" {
		return bestType, true
	}
	for _, s := range sizes {
		if ps, ok := s.(*tg.PhotoSizeProgressive); ok && ps.Type != "" {
			return ps.Type, true
		}
	}
	return "", false
}

func largestPhotoSize(sizes []tg.PhotoSizeClass) (int, int) {
	bestW, bestH, bestScore := 0, 0, 0
	for _, s := range sizes {
		switch ps := s.(type) {
		case *tg.PhotoSize:
			if score := ps.W * ps.H; score > bestScore {
				bestW, bestH, bestScore = ps.W, ps.H, score
			}
		case *tg.PhotoSizeProgressive:
			if score := ps.W * ps.H; score > bestScore {
				bestW, bestH, bestScore = ps.W, ps.H, score
			}
		}
	}
	return bestW, bestH
}

func utf16Slice(s string, offset, length int) string {
	u := utf16.Encode([]rune(s))
	if offset < 0 || offset > len(u) {
		return ""
	}
	end := offset + length
	if end > len(u) {
		end = len(u)
	}
	if end < offset {
		return ""
	}
	return string(utf16.Decode(u[offset:end]))
}
