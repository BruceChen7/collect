package telegram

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
	source "collect/internal/sources/sourceutil"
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
	page := telegramWebPageInfo(msg)
	link, linkText := telegramMessageLink(msg)
	if link == "" {
		link = page.URL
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
	body := text
	var title string
	if kind == model.KindLink && page.Title != "" && bareURLText(text) {
		title = page.Title
		if page.Description != "" {
			body = page.Description
		}
	} else if kind == model.KindLink && linkText != "" {
		title = linkText
	} else {
		title = source.FirstLine(text)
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
	author := page.Author
	if fwd, ok := msg.GetFwdFrom(); ok && fwd.FromName != "" {
		author = fwd.FromName
	}
	it := model.Item{
		Source:     model.SourceTelegram,
		ExternalID: strconv.Itoa(msg.ID),
		Kind:       kind,
		Title:      source.Trunc(title, 120),
		Body:       body,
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
	} else if page.Photo != nil {
		it.Media = []model.Media{*page.Photo}
	}
	return it, true
}

func bareURLText(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return true
	}
	if strings.ContainsAny(text, " \t\r\n") {
		return false
	}
	return strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://")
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

type telegramWebPage struct {
	URL         string
	Title       string
	Description string
	Author      string
	Photo       *model.Media
}

func telegramWebPageInfo(msg *tg.Message) telegramWebPage {
	wp, ok := msg.Media.(*tg.MessageMediaWebPage)
	if !ok {
		return telegramWebPage{}
	}
	switch page := wp.Webpage.(type) {
	case *tg.WebPage:
		info := telegramWebPage{
			URL:         page.URL,
			Title:       strings.TrimSpace(page.Title),
			Description: strings.TrimSpace(page.Description),
			Author:      strings.TrimSpace(page.Author),
		}
		if ph, ok := page.Photo.(*tg.Photo); ok {
			w, h := largestPhotoSize(ph.Sizes)
			info.Photo = &model.Media{MIME: "image/jpeg", Width: w, Height: h}
		}
		return info
	case *tg.WebPagePending:
		return telegramWebPage{URL: page.URL}
	case *tg.WebPageEmpty:
		return telegramWebPage{URL: page.URL}
	default:
		return telegramWebPage{}
	}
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
		size, ok := largestPhotoType(ph.Sizes)
		if !ok {
			return nil, false
		}
		return &tg.InputPhotoFileLocation{
			ID: ph.ID, AccessHash: ph.AccessHash, FileReference: ph.FileReference, ThumbSize: size,
		}, true
	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok {
			return nil, false
		}
		if strings.HasPrefix(doc.MimeType, "image/") {
			return &tg.InputDocumentFileLocation{
				ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference,
			}, true
		}
		thumb, ok := largestPhotoType(doc.Thumbs)
		if !ok {
			return nil, false
		}
		return &tg.InputDocumentFileLocation{
			ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference, ThumbSize: thumb,
		}, true
	case *tg.MessageMediaWebPage:
		page, ok := v.Webpage.(*tg.WebPage)
		if !ok {
			return nil, false
		}
		photo, ok := page.Photo.(*tg.Photo)
		if !ok {
			return nil, false
		}
		size, ok := largestPhotoType(photo.Sizes)
		if !ok {
			return nil, false
		}
		return &tg.InputPhotoFileLocation{
			ID: photo.ID, AccessHash: photo.AccessHash, FileReference: photo.FileReference, ThumbSize: size,
		}, true
	}
	return nil, false
}

func TelegramOriginalLocation(msg *tg.Message) (tg.InputFileLocationClass, bool) {
	if msg == nil {
		return nil, false
	}
	switch v := msg.Media.(type) {
	case *tg.MessageMediaPhoto:
		ph, ok := v.Photo.(*tg.Photo)
		if !ok {
			return nil, false
		}
		size, ok := largestPhotoType(ph.Sizes)
		if !ok {
			return nil, false
		}
		return &tg.InputPhotoFileLocation{
			ID: ph.ID, AccessHash: ph.AccessHash, FileReference: ph.FileReference, ThumbSize: size,
		}, true
	case *tg.MessageMediaDocument:
		doc, ok := v.Document.(*tg.Document)
		if !ok {
			return nil, false
		}
		return &tg.InputDocumentFileLocation{
			ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference,
		}, true
	case *tg.MessageMediaWebPage:
		page, ok := v.Webpage.(*tg.WebPage)
		if !ok {
			return nil, false
		}
		photo, ok := page.Photo.(*tg.Photo)
		if !ok {
			return nil, false
		}
		size, ok := largestPhotoType(photo.Sizes)
		if !ok {
			return nil, false
		}
		return &tg.InputPhotoFileLocation{
			ID: photo.ID, AccessHash: photo.AccessHash, FileReference: photo.FileReference, ThumbSize: size,
		}, true
	}
	return nil, false
}

func largestPhotoType(sizes []tg.PhotoSizeClass) (string, bool) {
	bestType, bestArea := "", 0
	for _, s := range sizes {
		var typ string
		var w, h int
		switch ps := s.(type) {
		case *tg.PhotoSize:
			typ, w, h = ps.Type, ps.W, ps.H
		case *tg.PhotoSizeProgressive:
			typ, w, h = ps.Type, ps.W, ps.H
		default:
			continue
		}
		if typ == "" || w <= 0 || h <= 0 {
			continue
		}
		if area := w * h; area > bestArea {
			bestType, bestArea = typ, area
		}
	}
	return bestType, bestType != ""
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
