package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const ProtocolVersion = "2026-07-28"

type SearchItemsInput struct {
	Query   string `json:"query,omitempty" jsonschema:"keywords to match; all whitespace-separated terms must match title, full text, URL, author, container, source or tags; empty lists newest items"`
	Source  string `json:"source,omitempty" jsonschema:"optional source filter: telegram, raindrop, rss or youtube"`
	Tag     string `json:"tag,omitempty" jsonschema:"optional exact tag filter, case-insensitive"`
	Starred *bool  `json:"starred,omitempty" jsonschema:"optional starred state filter"`
	Unread  *bool  `json:"unread,omitempty" jsonschema:"optional unread state filter"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum items to return, default 20, max 100"`
	Offset  int    `json:"offset,omitempty" jsonschema:"pagination offset, default 0"`
}

type GetItemInput struct {
	Key      string `json:"key" jsonschema:"item key from search_items, in <source>:<external_id> form"`
	Offset   int    `json:"offset,omitempty" jsonschema:"character offset in body, default 0"`
	MaxChars int    `json:"max_chars,omitempty" jsonschema:"maximum body characters to return, default 20000, max 200000"`
}

type MediaInfo struct {
	URL    string `json:"url,omitempty"`
	MIME   string `json:"mime,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

type GetItemResult struct {
	Key        string      `json:"key"`
	Source     string      `json:"source"`
	Kind       string      `json:"kind"`
	Title      string      `json:"title"`
	URL        string      `json:"url,omitempty"`
	Author     string      `json:"author,omitempty"`
	Container  string      `json:"container,omitempty"`
	FeedURL    string      `json:"feed_url,omitempty"`
	Tags       []string    `json:"tags,omitempty"`
	Media      []MediaInfo `json:"media,omitempty"`
	Starred    bool        `json:"starred"`
	Unread     bool        `json:"unread"`
	FullText   bool        `json:"full_text,omitempty"`
	SavedAt    time.Time   `json:"saved_at"`
	SyncedAt   time.Time   `json:"synced_at"`
	Body       string      `json:"body"`
	BodyOffset int         `json:"body_offset"`
	BodyChars  int         `json:"body_chars"`
	Truncated  bool        `json:"truncated"`
}

func NewServer(cat *Catalog, version string) *mcp.Server {
	if version == "" {
		version = "dev"
	}
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "collect",
		Title:   "Collect",
		Version: version,
	}, &mcp.ServerOptions{
		Instructions:              "Read-only search over the user's local Collect library (Telegram Saved, Raindrop, RSS and YouTube). Use search_items to find items, then get_item to read full content.",
		SupportedProtocolVersions: []string{ProtocolVersion},
		Capabilities:              &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	annotations := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		IdempotentHint:  true,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_items",
		Title:       "Search collected items",
		Description: "Search the user's local Collect library. Matches all whitespace-separated query terms case-insensitively against title, full article text, URL, author, container, source and tags. Supports source, tag, starred and unread filters; an empty query lists newest items. Returns excerpts and keys for get_item.",
		Annotations: annotations,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in SearchItemsInput) (*mcp.CallToolResult, SearchResult, error) {
		res, err := cat.SearchContext(ctx, SearchQuery{
			Query:   in.Query,
			Source:  in.Source,
			Tag:     in.Tag,
			Starred: in.Starred,
			Unread:  in.Unread,
			Limit:   in.Limit,
			Offset:  in.Offset,
		})
		if err != nil {
			return nil, SearchResult{}, err
		}
		return nil, res, nil
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_item",
		Title:       "Read a collected item",
		Description: "Read one item from the user's local Collect library by key, including its plain-text body. Large bodies can be paged with offset and max_chars.",
		Annotations: annotations,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in GetItemInput) (*mcp.CallToolResult, GetItemResult, error) {
		key := strings.TrimSpace(in.Key)
		if key == "" {
			return nil, GetItemResult{}, errors.New("key is required")
		}
		if in.Offset < 0 {
			return nil, GetItemResult{}, errors.New("offset must be >= 0")
		}
		if in.MaxChars < 0 {
			return nil, GetItemResult{}, errors.New("max_chars must be >= 0")
		}
		maxChars := in.MaxChars
		if maxChars == 0 {
			maxChars = defaultBodyChars
		}
		if maxChars > maxBodyChars {
			maxChars = maxBodyChars
		}
		it, ok, err := cat.Item(key)
		if err != nil {
			return nil, GetItemResult{}, err
		}
		if !ok {
			return nil, GetItemResult{}, fmt.Errorf("item %q not found", key)
		}
		body, total, truncated := sliceBody(it.Body, in.Offset, maxChars)
		out := GetItemResult{
			Key:        it.Key(),
			Source:     string(it.Source),
			Kind:       string(it.Kind),
			Title:      it.Title,
			URL:        it.URL,
			Author:     it.Author,
			Container:  it.Container,
			FeedURL:    it.FeedURL,
			Starred:    it.Starred,
			Unread:     it.Unread,
			FullText:   it.FullText,
			SavedAt:    it.SavedAt,
			SyncedAt:   it.SyncedAt,
			Body:       body,
			BodyOffset: in.Offset,
			BodyChars:  total,
			Truncated:  truncated,
		}
		if len(it.Tags) > 0 {
			out.Tags = append([]string(nil), it.Tags...)
		}
		for _, m := range it.Media {
			if m.URL == "" && m.MIME == "" {
				continue
			}
			out.Media = append(out.Media, MediaInfo{URL: m.URL, MIME: m.MIME, Width: m.Width, Height: m.Height})
		}
		return nil, out, nil
	})
	return server
}

func boolPtr(v bool) *bool { return &v }
