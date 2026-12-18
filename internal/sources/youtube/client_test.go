package youtube

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func withAPIServer(t *testing.T, mux *http.ServeMux) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(mux)
	old := APIBase
	APIBase = srv.URL
	t.Cleanup(func() {
		APIBase = old
		srv.Close()
	})
	return srv
}

func TestOwnChannelReturnsTitleAndLikedPlaylist(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/channels", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tok-1" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Query().Get("mine") != "true" {
			t.Errorf("mine = %q", r.URL.Query().Get("mine"))
		}
		_, _ = w.Write([]byte(`{"items":[{"snippet":{"title":"我的频道"},"contentDetails":{"relatedPlaylists":{"likes":"LL"}}}]}`))
	})
	withAPIServer(t, mux)
	c := &Client{AccessToken: "tok-1"}
	title, liked, err := c.OwnChannel(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if title != "我的频道" || liked != "LL" {
		t.Fatalf("title=%q liked=%q", title, liked)
	}
}

func TestOwnChannelEmptyFallsBackToLL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/channels", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	withAPIServer(t, mux)
	title, liked, err := (&Client{AccessToken: "tok"}).OwnChannel(context.Background())
	if err != nil || title != "" || liked != "LL" {
		t.Fatalf("title=%q liked=%q err=%v", title, liked, err)
	}
}

func TestListOwnPlaylistsPaginatesAndSkipsSystem(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/playlists", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("pageToken") {
		case "":
			_, _ = w.Write([]byte(`{"nextPageToken":"p2","items":[
				{"id":"PL1","snippet":{"title":"产品灵感"},"contentDetails":{"itemCount":24}},
				{"id":"LL","snippet":{"title":"Liked videos"},"contentDetails":{"itemCount":128}},
				{"id":"WL","snippet":{"title":"Watch later"},"contentDetails":{"itemCount":3}}
			]}`))
		case "p2":
			_, _ = w.Write([]byte(`{"items":[
				{"id":"PL2","snippet":{"title":"技术收藏"},"contentDetails":{"itemCount":18}}
			]}`))
		default:
			t.Errorf("unexpected pageToken %q", r.URL.Query().Get("pageToken"))
		}
	})
	withAPIServer(t, mux)
	got, err := (&Client{AccessToken: "tok"}).ListOwnPlaylists(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("playlists = %+v", got)
	}
	if got[0].ID != "PL1" || got[0].Title != "产品灵感" || got[0].ItemCount != 24 {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].ID != "PL2" || got[1].Title != "技术收藏" || got[1].ItemCount != 18 {
		t.Fatalf("second = %+v", got[1])
	}
}

func TestListPlaylistItemsPaginatesAndMapsFields(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/playlistItems", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("playlistId") != "PL1" {
			t.Errorf("playlistId = %q", r.URL.Query().Get("playlistId"))
		}
		switch r.URL.Query().Get("pageToken") {
		case "":
			_, _ = w.Write([]byte(`{"nextPageToken":"n2","items":[
				{
					"snippet":{
						"title":"为什么大多数 AI 产品活不过三年",
						"description":"这期我们聊了聊 AI 产品留存。",
						"channelTitle":"硅谷101",
						"publishedAt":"2026-12-15T14:10:00Z",
						"resourceId":{"videoId":"vid-1"},
						"thumbnails":{"default":{"url":"https://i.ytimg.com/d.jpg","width":120,"height":90},"high":{"url":"https://i.ytimg.com/h.jpg","width":480,"height":360}}
					},
					"contentDetails":{"videoId":"vid-1","videoPublishedAt":"2025-11-02T00:00:00Z"}
				}
			]}`))
		case "n2":
			_, _ = w.Write([]byte(`{"items":[
				{
					"snippet":{
						"title":"Building a Second Brain",
						"description":"CODE 方法",
						"channelTitle":"Tiago Forte",
						"publishedAt":"2026-12-14T09:00:00Z",
						"resourceId":{"videoId":"vid-2"},
						"thumbnails":{"maxres":{"url":"https://i.ytimg.com/max.jpg","width":1280,"height":720},"standard":{"url":"https://i.ytimg.com/std.jpg","width":640,"height":480}}
					},
					"contentDetails":{"videoId":"vid-2","videoPublishedAt":"2026-12-01T00:00:00Z"}
				}
			]}`))
		default:
			t.Errorf("unexpected pageToken %q", r.URL.Query().Get("pageToken"))
		}
	})
	withAPIServer(t, mux)
	got, err := (&Client{AccessToken: "tok", HTTP: http.DefaultClient}).ListPlaylistItems(context.Background(), "PL1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("items = %d", len(got))
	}
	first := got[0]
	if first.VideoID != "vid-1" || first.Title != "为什么大多数 AI 产品活不过三年" || first.ChannelTitle != "硅谷101" {
		t.Fatalf("first = %+v", first)
	}
	if first.Description != "这期我们聊了聊 AI 产品留存。" {
		t.Fatalf("description = %q", first.Description)
	}
	if !first.AddedAt.Equal(time.Date(2026, 12, 15, 14, 10, 0, 0, time.UTC)) {
		t.Fatalf("addedAt = %v", first.AddedAt)
	}
	if !first.VideoPublishedAt.Equal(time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("videoPublishedAt = %v", first.VideoPublishedAt)
	}
	if first.Thumbnail.URL != "https://i.ytimg.com/h.jpg" || first.Thumbnail.Width != 480 || first.Thumbnail.Height != 360 {
		t.Fatalf("thumbnail = %+v", first.Thumbnail)
	}
	if len(first.Raw) == 0 {
		t.Fatal("raw payload empty")
	}
	if got[1].Thumbnail.URL != "https://i.ytimg.com/max.jpg" || got[1].Thumbnail.Width != 1280 {
		t.Fatalf("second thumbnail = %+v", got[1].Thumbnail)
	}
}

func TestClientUnauthorizedAndQuotaErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/playlists", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":401,"message":"Invalid Credentials"}}`))
	})
	mux.HandleFunc("/playlistItems", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"quota","errors":[{"reason":"quotaExceeded"}]}}`))
	})
	withAPIServer(t, mux)
	c := &Client{AccessToken: "bad"}
	if _, err := c.ListOwnPlaylists(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
	_, err := c.ListPlaylistItems(context.Background(), "PL1")
	if err == nil || !strings.Contains(err.Error(), "配额") {
		t.Fatalf("err = %v, want quota message", err)
	}
}
