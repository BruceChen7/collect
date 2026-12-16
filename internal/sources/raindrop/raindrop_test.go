package raindrop

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"collect/internal/model"
)

func TestRaindropSyncPages(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		pages++
		w.Header().Set("Content-Type", "application/json")
		if pages < 2 {
			items := make([]string, RaindropPerPage)
			for i := range items {
				items[i] = fmt.Sprintf(`{"_id":%d,"link":"https://example.com/%d","title":"Item %d","type":"article","tags":["go"],"collection":{"$id":7,"title":"Dev"},"created":"2026-12-15T10:00:00Z"}`, i, i, i)
			}
			fmt.Fprintf(w, `{"result":true,"items":[%s]}`, strings.Join(items, ","))
			return
		}
		fmt.Fprint(w, `{"result":true,"items":[{"_id":99,"link":"https://example.com/last","title":"Last","type":"video","collection":{"$id":7,"title":"Dev"},"created":"2026-12-10T10:00:00Z"}]}`)
	}))
	defer srv.Close()

	a := &Raindrop{Base: srv.URL, Token: "test-token"}
	items, err := a.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != RaindropPerPage+1 {
		t.Fatalf("got %d items, want %d", len(items), RaindropPerPage+1)
	}
	first := items[0]
	if first.Source != model.SourceRaindrop || first.ExternalID != "0" || first.Container != "Dev" || first.Kind != model.KindArticle {
		t.Fatalf("first item mapped wrong: %+v", first)
	}
	if items[len(items)-1].Kind != model.KindVideo {
		t.Fatalf("last item kind = %s, want video", items[len(items)-1].Kind)
	}
}

func TestRaindropSyncRequiresToken(t *testing.T) {
	a := &Raindrop{}
	if _, err := a.Sync(context.Background()); err == nil {
		t.Fatal("expected error for empty token")
	}
}
