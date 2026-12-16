package raindrop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"collect/internal/model"
	source "collect/internal/sources/sourceutil"
)

// DefaultRaindropBase is the public API origin.
const DefaultRaindropBase = "https://api.raindrop.io"

// RaindropPerPage is the API maximum page size.
const RaindropPerPage = 50

// Raindrop syncs every bookmark (collection 0, trash excluded) newest-first.
// Token is a personal Test token from app.raindrop.io/settings/integrations;
// it only ever addresses the owner's own account.
type Raindrop struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func (a *Raindrop) Source() model.Source { return model.SourceRaindrop }

type raindropCollection struct {
	ID    int    `json:"$id"`
	Title string `json:"title"`
}

type raindropItem struct {
	ID         int64              `json:"_id"`
	Link       string             `json:"link"`
	Title      string             `json:"title"`
	Excerpt    string             `json:"excerpt"`
	Note       string             `json:"note"`
	Type       string             `json:"type"`
	Cover      string             `json:"cover"`
	Tags       []string           `json:"tags"`
	Collection raindropCollection `json:"collection"`
	Important  bool               `json:"important"`
	Created    string             `json:"created"`
	LastUpdate string             `json:"lastUpdate"`
}

type raindropPage struct {
	Result bool           `json:"result"`
	Items  []raindropItem `json:"items"`
}

// Sync pages through all raindrops until a short page arrives.
func (a *Raindrop) Sync(ctx context.Context) ([]model.Item, error) {
	if strings.TrimSpace(a.Token) == "" {
		return nil, fmt.Errorf("raindrop: token is empty (set RAINDROP_TOKEN or connect in Settings)")
	}
	base := strings.TrimRight(a.Base, "/")
	if base == "" {
		base = DefaultRaindropBase
	}
	client := a.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	var out []model.Item
	for page := 0; ; page++ {
		url := fmt.Sprintf("%s/rest/v1/raindrops/0?sort=-created&perpage=%d&page=%d", base, RaindropPerPage, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+a.Token)
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("raindrop: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("raindrop: %s: %s", resp.Status, strings.TrimSpace(string(body)))
		}
		var p raindropPage
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, fmt.Errorf("raindrop: decode page %d: %w", page, err)
		}
		now := time.Now()
		for _, ri := range p.Items {
			out = append(out, mapRaindrop(ri, now))
		}
		if len(p.Items) < RaindropPerPage {
			return out, nil
		}
	}
}

func mapRaindrop(ri raindropItem, now time.Time) model.Item {
	kind := model.KindLink
	switch strings.ToLower(ri.Type) {
	case "article":
		kind = model.KindArticle
	case "video":
		kind = model.KindVideo
	case "image":
		kind = model.KindImage
	case "document":
		kind = model.KindFile
	}
	body := strings.TrimSpace(ri.Excerpt)
	if ri.Note != "" {
		if body != "" {
			body += "\n\n"
		}
		body += ri.Note
	}
	title := ri.Title
	if title == "" {
		title = ri.Link
	}
	it := model.Item{
		Source:     model.SourceRaindrop,
		ExternalID: strconv.FormatInt(ri.ID, 10),
		Kind:       kind,
		Title:      title,
		Body:       body,
		URL:        ri.Link,
		Tags:       ri.Tags,
		Container:  ri.Collection.Title,
		Starred:    ri.Important,
		Unread:     true,
		SavedAt:    source.ParseTime(ri.Created),
		SyncedAt:   now,
	}
	if ri.Cover != "" {
		it.Media = []model.Media{{URL: ri.Cover}}
	}
	return it
}
