// Package model defines the unified item shape every source adapts to.
// UI code depends only on this package; source-specific wire formats stay
// inside internal/sources.
package model

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// Source identifies where an item was collected from.
type Source string

const (
	SourceTelegram Source = "telegram"
	SourceRaindrop Source = "raindrop"
	SourceRSS      Source = "rss"
)

// Label is the user-facing source name.
func (s Source) Label() string {
	switch s {
	case SourceTelegram:
		return "Telegram Saved"
	case SourceRaindrop:
		return "Raindrop"
	case SourceRSS:
		return "RSS"
	default:
		return string(s)
	}
}

// Kind classifies how an item renders and what actions it offers.
type Kind string

const (
	KindLink    Kind = "link"
	KindText    Kind = "text"
	KindArticle Kind = "article"
	KindImage   Kind = "image"
	KindVideo   Kind = "video"
	KindFile    Kind = "file"
)

// Media is one attachment. LocalPath is filled after the asset is downloaded
// to this device (Telegram media, thumbnails); until then URL is the remote.
type Media struct {
	URL       string `json:"url,omitempty"`
	MIME      string `json:"mime,omitempty"`
	LocalPath string `json:"local_path,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
}

// Item is one collected thing. ExternalID is unique within Source and is the
// dedup key across syncs; Raw keeps the source payload for re-mapping later.
type Item struct {
	Source          Source          `json:"source"`
	ExternalID      string          `json:"external_id"`
	Kind            Kind            `json:"kind"`
	Title           string          `json:"title"`
	Body            string          `json:"body"`
	ContentHTML     string          `json:"content_html,omitempty"`
	ExtractedHTML   string          `json:"extracted_html,omitempty"`
	FullText        bool            `json:"full_text,omitempty"`
	HTMLChecked     bool            `json:"html_checked,omitempty"`
	FullTextChecked bool            `json:"full_text_checked,omitempty"`
	URL             string          `json:"url,omitempty"`
	Author          string          `json:"author,omitempty"`
	Media           []Media         `json:"media,omitempty"`
	Tags            []string        `json:"tags,omitempty"`
	Container       string          `json:"container,omitempty"` // Raindrop collection, RSS feed name, Telegram Saved
	FeedURL         string          `json:"feed_url,omitempty"`
	Starred         bool            `json:"starred"`
	Unread          bool            `json:"unread"`
	ArchivedAt      *time.Time      `json:"archived_at,omitempty"`
	SavedAt         time.Time       `json:"saved_at"`
	SyncedAt        time.Time       `json:"synced_at"`
	Raw             json.RawMessage `json:"raw,omitempty"`
}

// Key is the global identity of an item.
func (it Item) Key() string { return string(it.Source) + ":" + it.ExternalID }

// Domain returns the display host for URL, or "" when there is no URL.
func (it Item) Domain() string {
	if it.URL == "" {
		return ""
	}
	u, err := url.Parse(it.URL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// Archived reports whether the user archived this item locally.
func (it Item) Archived() bool { return it.ArchivedAt != nil }
