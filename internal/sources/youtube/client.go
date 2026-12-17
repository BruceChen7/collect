package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	source "collect/internal/sources/sourceutil"
)

const DefaultAPIBase = "https://www.googleapis.com/youtube/v3"

var APIBase = DefaultAPIBase

var ErrUnauthorized = errors.New("youtube: access token rejected")

type Client struct {
	AccessToken string
	HTTP        *http.Client
	Base        string
}

type Playlist struct {
	ID        string
	Title     string
	ItemCount int
}

type Thumbnail struct {
	URL    string
	Width  int
	Height int
}

type PlaylistItem struct {
	VideoID          string
	Title            string
	Description      string
	ChannelTitle     string
	AddedAt          time.Time
	VideoPublishedAt time.Time
	Thumbnail        Thumbnail
	Raw              json.RawMessage
}

type apiError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Errors  []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
	} `json:"error"`
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	base := strings.TrimRight(c.Base, "/")
	if base == "" {
		base = strings.TrimRight(APIBase, "/")
	}
	if base == "" {
		base = DefaultAPIBase
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.AccessToken))
	req.Header.Set("Accept", "application/json")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("youtube: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if err != nil {
		return fmt.Errorf("youtube: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var ae apiError
		_ = json.Unmarshal(body, &ae)
		msg := strings.TrimSpace(ae.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("%w: %s", ErrUnauthorized, msg)
		}
		if resp.StatusCode == http.StatusForbidden {
			for _, e := range ae.Error.Errors {
				if e.Reason == "quotaExceeded" {
					return fmt.Errorf("youtube: 今日 API 配额已用完（quotaExceeded）")
				}
			}
		}
		return fmt.Errorf("youtube: %s: %s", resp.Status, msg)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("youtube: decode: %w", err)
		}
	}
	return nil
}

type channelsResponse struct {
	Items []struct {
		Snippet struct {
			Title string `json:"title"`
		} `json:"snippet"`
		ContentDetails struct {
			RelatedPlaylists struct {
				Likes string `json:"likes"`
			} `json:"relatedPlaylists"`
		} `json:"contentDetails"`
	} `json:"items"`
}

func (c *Client) OwnChannel(ctx context.Context) (title, likedPlaylistID string, err error) {
	q := url.Values{"part": {"snippet,contentDetails"}, "mine": {"true"}, "maxResults": {"1"}}
	var resp channelsResponse
	if err := c.getJSON(ctx, "/channels", q, &resp); err != nil {
		return "", "", err
	}
	if len(resp.Items) == 0 {
		return "", "LL", nil
	}
	liked := strings.TrimSpace(resp.Items[0].ContentDetails.RelatedPlaylists.Likes)
	if liked == "" {
		liked = "LL"
	}
	return strings.TrimSpace(resp.Items[0].Snippet.Title), liked, nil
}

type playlistsResponse struct {
	NextPageToken string `json:"nextPageToken"`
	Items         []struct {
		ID      string `json:"id"`
		Snippet struct {
			Title string `json:"title"`
		} `json:"snippet"`
		ContentDetails struct {
			ItemCount int `json:"itemCount"`
		} `json:"contentDetails"`
	} `json:"items"`
}

func (c *Client) ListOwnPlaylists(ctx context.Context) ([]Playlist, error) {
	var out []Playlist
	pageToken := ""
	for {
		q := url.Values{"part": {"snippet,contentDetails"}, "mine": {"true"}, "maxResults": {"50"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var resp playlistsResponse
		if err := c.getJSON(ctx, "/playlists", q, &resp); err != nil {
			return nil, err
		}
		for _, it := range resp.Items {
			title := strings.TrimSpace(it.Snippet.Title)
			if isSystemPlaylist(it.ID, title) {
				continue
			}
			out = append(out, Playlist{ID: it.ID, Title: title, ItemCount: it.ContentDetails.ItemCount})
		}
		pageToken = resp.NextPageToken
		if pageToken == "" {
			return out, nil
		}
	}
}

func isSystemPlaylist(id, title string) bool {
	switch strings.ToUpper(strings.TrimSpace(id)) {
	case "LL", "WL", "HL":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "liked videos", "watch later", "watch history":
		return true
	}
	return false
}

type playlistItemsResponse struct {
	NextPageToken string            `json:"nextPageToken"`
	Items         []json.RawMessage `json:"items"`
}

type playlistItemWire struct {
	Snippet struct {
		Title        string `json:"title"`
		Description  string `json:"description"`
		ChannelTitle string `json:"channelTitle"`
		PublishedAt  string `json:"publishedAt"`
		ResourceID   struct {
			VideoID string `json:"videoId"`
		} `json:"resourceId"`
		Thumbnails map[string]thumbnailWire `json:"thumbnails"`
	} `json:"snippet"`
	ContentDetails struct {
		VideoID          string `json:"videoId"`
		VideoPublishedAt string `json:"videoPublishedAt"`
	} `json:"contentDetails"`
}

type thumbnailWire struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (c *Client) ListPlaylistItems(ctx context.Context, playlistID string) ([]PlaylistItem, error) {
	var out []PlaylistItem
	pageToken := ""
	for {
		q := url.Values{"part": {"snippet,contentDetails"}, "playlistId": {playlistID}, "maxResults": {"50"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var resp playlistItemsResponse
		if err := c.getJSON(ctx, "/playlistItems", q, &resp); err != nil {
			return nil, err
		}
		for _, raw := range resp.Items {
			var wire playlistItemWire
			if err := json.Unmarshal(raw, &wire); err != nil {
				return nil, fmt.Errorf("youtube: decode playlist item: %w", err)
			}
			out = append(out, mapPlaylistItem(wire, raw))
		}
		pageToken = resp.NextPageToken
		if pageToken == "" {
			return out, nil
		}
	}
}

func mapPlaylistItem(w playlistItemWire, raw json.RawMessage) PlaylistItem {
	videoID := strings.TrimSpace(w.ContentDetails.VideoID)
	if videoID == "" {
		videoID = strings.TrimSpace(w.Snippet.ResourceID.VideoID)
	}
	return PlaylistItem{
		VideoID:          videoID,
		Title:            strings.TrimSpace(w.Snippet.Title),
		Description:      strings.TrimSpace(w.Snippet.Description),
		ChannelTitle:     strings.TrimSpace(w.Snippet.ChannelTitle),
		AddedAt:          source.ParseTime(w.Snippet.PublishedAt),
		VideoPublishedAt: source.ParseTime(w.ContentDetails.VideoPublishedAt),
		Thumbnail:        pickThumbnail(w.Snippet.Thumbnails),
		Raw:              append(json.RawMessage(nil), raw...),
	}
}

var thumbnailOrder = []string{"maxres", "standard", "high", "medium", "default"}

func pickThumbnail(thumbs map[string]thumbnailWire) Thumbnail {
	for _, key := range thumbnailOrder {
		if t, ok := thumbs[key]; ok && strings.TrimSpace(t.URL) != "" {
			return Thumbnail{URL: strings.TrimSpace(t.URL), Width: t.Width, Height: t.Height}
		}
	}
	return Thumbnail{}
}
