package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"collect/internal/model"
)

// TelegramImport reads a Saved Messages export (tdl or Telegram Desktop
// JSON) from disk. Live MTProto login is a separate, later step: the export
// shape is already stable enough to build the import pipeline against, and
// tdl can re-export on demand.
type TelegramImport struct {
	Path string
}

func (a TelegramImport) Source() model.Source { return model.SourceTelegram }

// Import parses the export file into items. Messages whose text is empty and
// that carry no media are skipped (service messages, reactions).
func (a TelegramImport) Import(_ context.Context) ([]model.Item, error) {
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return nil, err
	}
	return ParseTelegramExport(data)
}

// ParseTelegramExport accepts either a bare message array or an object with
// a "messages" array. Rich-text parts (strings and link entities) are joined
// into plain text; the first link entity becomes the item URL.
func ParseTelegramExport(data []byte) ([]model.Item, error) {
	var rawList []json.RawMessage
	var envelope struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(data, &rawList); err != nil {
		if err2 := json.Unmarshal(data, &envelope); err2 != nil {
			return nil, fmt.Errorf("telegram export: %w", err2)
		}
		rawList = envelope.Messages
	}
	now := time.Now()
	var out []model.Item
	for _, raw := range rawList {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		it, ok := telegramMessage(m, raw, now)
		if ok {
			out = append(out, it)
		}
	}
	return out, nil
}

func telegramMessage(m map[string]any, raw json.RawMessage, now time.Time) (model.Item, bool) {
	text := richText(m["message"])
	if text == "" {
		text = richText(m["text"])
	}
	link := firstLink(m)
	mediaURL, mime, kind := telegramMedia(m)
	if text == "" && mediaURL == "" && link == "" {
		return model.Item{}, false
	}
	id := ""
	switch v := m["id"].(type) {
	case float64:
		id = strconv.FormatInt(int64(v), 10)
	case string:
		id = v
	}
	if id == "" {
		id = fmt.Sprintf("idx-%d-%d", len(text), int(m["date_unix"].(float64)))
		if _, isNum := m["date_unix"].(float64); !isNum {
			id = fmt.Sprintf("h-%x", hashString(text+link))
		}
	}
	if kind == "" {
		if link != "" {
			kind = model.KindLink
		} else {
			kind = model.KindText
		}
	}
	title := text
	if linkText := firstLinkText(m); linkText != "" && kind == model.KindLink {
		title = linkText
	}
	if title == "" {
		title = firstLine(text)
	}
	if title == "" {
		title = link
	}
	savedAt := parseTime(firstString(m, "date", "date_unixtime"))
	if u, ok := m["date_unix"].(float64); ok && savedAt.IsZero() {
		savedAt = time.Unix(int64(u), 0)
	}
	author := firstString(m, "from", "forwarded_from", "sender")
	it := model.Item{
		Source:     model.SourceTelegram,
		ExternalID: id,
		Kind:       kind,
		Title:      trunc(title, 120),
		Body:       text,
		URL:        link,
		Author:     author,
		Container:  "Telegram Saved Messages",
		Unread:     true,
		SavedAt:    savedAt,
		SyncedAt:   now,
		Raw:        raw,
	}
	if mediaURL != "" {
		it.Media = []model.Media{{URL: mediaURL, MIME: mime}}
	}
	return it, true
}

// richText joins Desktop-export rich text: strings verbatim, entity objects
// contribute their "text", everything else contributes its string fields.
func richText(v any) string {
	var b strings.Builder
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			b.WriteString(t)
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			if s, ok := t["text"].(string); ok {
				b.WriteString(s)
			}
		}
	}
	walk(v)
	return strings.TrimSpace(b.String())
}

func firstLink(m map[string]any) string {
	if s := firstString(m, "link", "url"); s != "" {
		return s
	}
	var found string
	var walk func(x any)
	walk = func(x any) {
		if found != "" {
			return
		}
		switch t := x.(type) {
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			typ, _ := t["type"].(string)
			href, _ := t["href"].(string)
			if href != "" && (typ == "link" || typ == "text_link") {
				found = href
				return
			}
			for _, v := range t {
				walk(v)
			}
		}
	}
	walk(m["message"])
	if found == "" {
		walk(m["text"])
	}
	if found == "" {
		walk(m["entities"])
	}
	return found
}

func firstLinkText(m map[string]any) string {
	var found string
	var walk func(x any)
	walk = func(x any) {
		if found != "" {
			return
		}
		switch t := x.(type) {
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			typ, _ := t["type"].(string)
			txt, _ := t["text"].(string)
			if txt != "" && (typ == "link" || typ == "text_link") {
				found = txt
				return
			}
			for _, v := range t {
				walk(v)
			}
		}
	}
	walk(m["message"])
	if found == "" {
		walk(m["text"])
	}
	return found
}

func telegramMedia(m map[string]any) (url, mime string, kind model.Kind) {
	for _, key := range []string{"photo", "video", "document", "file", "sticker"} {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		if s, isStr := v.(string); isStr && s != "" {
			switch key {
			case "photo":
				return s, "image/jpeg", model.KindImage
			case "video":
				return s, "video/mp4", model.KindVideo
			default:
				return s, "application/octet-stream", model.KindFile
			}
		}
		if _, isObj := v.(map[string]any); isObj {
			switch key {
			case "photo":
				return "", "image/jpeg", model.KindImage
			case "video":
				return "", "video/mp4", model.KindVideo
			case "document", "file":
				return "", "application/octet-stream", model.KindFile
			}
		}
	}
	if mt := firstString(m, "media_type", "type"); strings.HasPrefix(mt, "image") {
		return "", "image/jpeg", model.KindImage
	}
	return "", "", ""
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func hashString(s string) uint64 {
	var h uint64 = 1469598103934665603
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}
