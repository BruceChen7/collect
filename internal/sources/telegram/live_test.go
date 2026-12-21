package telegram

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"collect/internal/model"
)

func TestMapTelegramMessageTextURL(t *testing.T) {
	now := time.Unix(1700000000, 0)
	msg := &tg.Message{
		ID:      42,
		Date:    1699000000,
		Message: "值得读的文章",
		Entities: []tg.MessageEntityClass{
			&tg.MessageEntityTextURL{Offset: 0, Length: 6, URL: "https://example.com/a"},
		},
	}
	it, ok := MapTelegramMessage(msg, now)
	if !ok {
		t.Fatal("not mapped")
	}
	if it.Source != model.SourceTelegram || it.ExternalID != "42" {
		t.Fatalf("id = %s:%s", it.Source, it.ExternalID)
	}
	if it.URL != "https://example.com/a" || it.Kind != model.KindLink {
		t.Fatalf("url/kind = %q/%q", it.URL, it.Kind)
	}
	if it.Title != "值得读的文章" {
		t.Fatalf("title = %q", it.Title)
	}
	if it.SavedAt.Unix() != 1699000000 || !it.Unread {
		t.Fatalf("saved/unread = %v/%v", it.SavedAt, it.Unread)
	}
}

func TestMapTelegramMessageURLEntityAndPhoto(t *testing.T) {
	now := time.Unix(1700000000, 0)
	msg := &tg.Message{
		ID:      7,
		Date:    1699000000,
		Message: "链接 https://example.com 可点",
		Entities: []tg.MessageEntityClass{
			&tg.MessageEntityURL{Offset: 3, Length: 19},
		},
	}
	it, ok := MapTelegramMessage(msg, now)
	if !ok || it.URL != "https://example.com" {
		t.Fatalf("url = %q ok=%v", it.URL, ok)
	}

	photo := &tg.Message{
		ID:   8,
		Date: 1699000000,
		Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{W: 90, H: 90},
			&tg.PhotoSize{W: 1280, H: 960},
		}}},
	}
	it, ok = MapTelegramMessage(photo, now)
	if !ok || it.Kind != model.KindImage || it.Title != "[图片]" {
		t.Fatalf("photo = %+v ok=%v", it, ok)
	}
	if len(it.Media) != 1 || it.Media[0].Width != 1280 || it.Media[0].MIME != "image/jpeg" {
		t.Fatalf("media = %+v", it.Media)
	}

	empty := &tg.Message{ID: 9, Date: 1699000000}
	if _, ok := MapTelegramMessage(empty, now); ok {
		t.Fatal("empty message mapped")
	}
}

func TestTelegramWatermark(t *testing.T) {
	items := []model.Item{
		{Source: model.SourceTelegram, ExternalID: "5"},
		{Source: model.SourceTelegram, ExternalID: "42"},
		{Source: model.SourceRaindrop, ExternalID: "99"},
		{Source: model.SourceTelegram, ExternalID: "idx-3-1"},
	}
	if got := TelegramWatermark(items); got != 42 {
		t.Fatalf("watermark = %d", got)
	}
	if got := TelegramWatermark(nil); got != 0 {
		t.Fatalf("empty watermark = %d", got)
	}
}

func fakeHistory(ids []int, calls *[][2]int, floodOnce bool) TelegramHistoryFetcher {
	sorted := append([]int(nil), ids...)
	sort.Sort(sort.Reverse(sort.IntSlice(sorted)))
	flooded := false
	return func(_ context.Context, minID, offsetID, limit int) (TelegramHistoryPage, error) {
		*calls = append(*calls, [2]int{minID, offsetID})
		if floodOnce && !flooded {
			flooded = true
			return TelegramHistoryPage{}, tgerr.New(420, "FLOOD_WAIT_1")
		}
		var page []*tg.Message
		minIDSeen := 0
		for _, id := range sorted {
			if id <= minID {
				continue
			}
			if offsetID > 0 && id >= offsetID {
				continue
			}
			page = append(page, &tg.Message{ID: id, Date: 1699000000, Message: fmt.Sprintf("m%d", id)})
			if minIDSeen == 0 || id < minIDSeen {
				minIDSeen = id
			}
			if len(page) == limit {
				break
			}
		}
		return TelegramHistoryPage{Messages: page, RawCount: len(page), MinID: minIDSeen}, nil
	}
}

func TestCatchUpTelegramPagingAndFloodWait(t *testing.T) {
	var ids []int
	for i := 1; i <= 250; i++ {
		ids = append(ids, i)
	}
	var calls [][2]int
	var sleeps []time.Duration
	sleep := func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	items, maxSeen, err := CatchUpTelegram(context.Background(), fakeHistory(ids, &calls, true), 100, 100, time.Unix(1700000000, 0), sleep)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 150 || maxSeen != 250 {
		t.Fatalf("items=%d maxSeen=%d", len(items), maxSeen)
	}
	wantCalls := [][2]int{{100, 0}, {100, 0}, {100, 151}}
	if fmt.Sprint(calls) != fmt.Sprint(wantCalls) {
		t.Fatalf("calls = %v, want %v", calls, wantCalls)
	}
	if len(sleeps) != 1 || sleeps[0] < time.Second {
		t.Fatalf("sleeps = %v", sleeps)
	}
}

func TestCatchUpTelegramPartialOnError(t *testing.T) {
	var calls [][2]int
	base := fakeHistory([]int{1, 2, 3, 4, 5}, &calls, false)
	fetch := func(ctx context.Context, minID, offsetID, limit int) (TelegramHistoryPage, error) {
		if offsetID > 0 {
			return TelegramHistoryPage{}, errors.New("boom")
		}
		return base(ctx, minID, offsetID, 2)
	}
	items, cursor, err := CatchUpTelegram(context.Background(), fetch, 0, 2, time.Unix(1700000000, 0), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(items) != 2 || cursor != 0 {
		t.Fatalf("items=%d cursor=%d err=%v", len(items), cursor, err)
	}
}

func TestCatchUpTelegramFloodBudgetTotalAndSleepCap(t *testing.T) {
	var ids []int
	for i := 1; i <= 20; i++ {
		ids = append(ids, i)
	}
	var calls [][2]int
	base := fakeHistory(ids, &calls, false)
	floodedOffsets := map[int]bool{}
	fetch := func(ctx context.Context, minID, offsetID, limit int) (TelegramHistoryPage, error) {
		if !floodedOffsets[offsetID] {
			floodedOffsets[offsetID] = true
			return TelegramHistoryPage{}, tgerr.New(420, "FLOOD_WAIT_9999")
		}
		return base(ctx, minID, offsetID, limit)
	}
	var sleeps []time.Duration
	sleep := func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	items, cursor, err := CatchUpTelegram(context.Background(), fetch, 0, 2, time.Unix(1700000000, 0), sleep)
	if err == nil {
		t.Fatal("expected flood budget exhausted")
	}
	if cursor != 0 {
		t.Fatalf("cursor = %d, want input watermark 0", cursor)
	}
	if len(items) != 10 {
		t.Fatalf("items = %d, want 10 retained", len(items))
	}
	if len(sleeps) != 5 {
		t.Fatalf("sleeps = %v, want 5 total retries", sleeps)
	}
	for _, d := range sleeps {
		if d != 120*time.Second {
			t.Fatalf("sleep = %v, want capped 120s", d)
		}
	}
}

func TestCatchUpTelegramPagingNoProgress(t *testing.T) {
	fetch := func(_ context.Context, _, _ int, limit int) (TelegramHistoryPage, error) {
		return TelegramHistoryPage{Messages: []*tg.Message{
			{ID: 10, Date: 1699000000, Message: "m10"},
			{ID: 9, Date: 1699000000, Message: "m9"},
		}, RawCount: limit, MinID: 9}, nil
	}
	_, cursor, err := CatchUpTelegram(context.Background(), fetch, 3, 2, time.Unix(1700000000, 0), nil)
	if err == nil || !strings.Contains(err.Error(), "no progress") {
		t.Fatalf("err = %v", err)
	}
	if cursor != 3 {
		t.Fatalf("cursor = %d, want input watermark 3", cursor)
	}
}

func TestCatchUpTelegramAllFilteredFullPageNoProgress(t *testing.T) {
	fetch := func(_ context.Context, _, _ int, limit int) (TelegramHistoryPage, error) {
		return TelegramHistoryPage{RawCount: limit}, nil
	}
	items, cursor, err := CatchUpTelegram(context.Background(), fetch, 7, 2, time.Unix(1700000000, 0), nil)
	if err == nil || !strings.Contains(err.Error(), "no progress") {
		t.Fatalf("err = %v", err)
	}
	if cursor != 7 {
		t.Fatalf("cursor = %d, want input watermark 7", cursor)
	}
	if len(items) != 0 {
		t.Fatalf("items = %d, want 0", len(items))
	}
}

func TestCatchUpTelegramAllFilteredShortPageExhausted(t *testing.T) {
	fetch := func(_ context.Context, _, _ int, limit int) (TelegramHistoryPage, error) {
		return TelegramHistoryPage{RawCount: 1}, nil
	}
	items, cursor, err := CatchUpTelegram(context.Background(), fetch, 7, 2, time.Unix(1700000000, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	if cursor != 7 || len(items) != 0 {
		t.Fatalf("cursor=%d items=%d", cursor, len(items))
	}
}

func TestCatchUpTelegramServiceOnlyFullPageCrossed(t *testing.T) {
	var offsets []int
	fetch := func(_ context.Context, _, offsetID, limit int) (TelegramHistoryPage, error) {
		offsets = append(offsets, offsetID)
		switch offsetID {
		case 0:
			return TelegramHistoryPage{Messages: []*tg.Message{
				{ID: 30, Date: 1699000000, Message: "m30"},
				{ID: 29, Date: 1699000000, Message: "m29"},
			}, RawCount: limit, MinID: 29}, nil
		case 29:
			return TelegramHistoryPage{RawCount: limit, MinID: 27}, nil
		case 27:
			return TelegramHistoryPage{Messages: []*tg.Message{
				{ID: 26, Date: 1699000000, Message: "m26"},
				{ID: 25, Date: 1699000000, Message: "m25"},
			}, RawCount: limit, MinID: 25}, nil
		default:
			return TelegramHistoryPage{}, nil
		}
	}
	items, cursor, err := CatchUpTelegram(context.Background(), fetch, 0, 2, time.Unix(1700000000, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4 crossed service-only page", len(items))
	}
	if cursor != 30 {
		t.Fatalf("cursor = %d, want 30 past service page 28/27", cursor)
	}
	if fmt.Sprint(offsets) != fmt.Sprint([]int{0, 29, 27, 25}) {
		t.Fatalf("offsets = %v, want [0 29 27 25]", offsets)
	}
}

func TestMapTelegramMessageURLEntityUTF16SurrogateAndOutOfRange(t *testing.T) {
	now := time.Unix(1700000000, 0)
	msg := &tg.Message{
		ID:      11,
		Date:    1699000000,
		Message: "a🚀 https://example.com",
		Entities: []tg.MessageEntityClass{
			&tg.MessageEntityURL{Offset: 4, Length: 19},
		},
	}
	it, ok := MapTelegramMessage(msg, now)
	if !ok || it.URL != "https://example.com" {
		t.Fatalf("url = %q ok=%v item=%+v", it.URL, ok, it)
	}

	outOfRange := &tg.Message{
		ID:      12,
		Date:    1699000000,
		Message: "短消息",
		Entities: []tg.MessageEntityClass{
			&tg.MessageEntityURL{Offset: 999, Length: 10},
			&tg.MessageEntityTextURL{Offset: 999, Length: 10, URL: "https://example.com/x"},
		},
	}
	it, ok = MapTelegramMessage(outOfRange, now)
	if !ok {
		t.Fatal("out-of-range entity message not mapped")
	}
	if it.Kind == model.KindLink {
		t.Fatalf("out-of-range entity produced link kind: %+v", it)
	}
}

func TestMapTelegramMessageUnknownMediaPlaceholder(t *testing.T) {
	now := time.Unix(1700000000, 0)
	cases := map[string]tg.MessageMediaClass{
		"photoEmpty":    &tg.MessageMediaPhoto{Photo: &tg.PhotoEmpty{}},
		"documentEmpty": &tg.MessageMediaDocument{Document: &tg.DocumentEmpty{}},
		"geo":           &tg.MessageMediaGeo{Geo: &tg.GeoPoint{}},
		"poll":          &tg.MessageMediaPoll{Poll: tg.Poll{}},
	}
	for name, media := range cases {
		msg := &tg.Message{ID: 21, Date: 1699000000, Media: media}
		it, ok := MapTelegramMessage(msg, now)
		if !ok {
			t.Fatalf("%s: not mapped", name)
		}
		if it.Kind != model.KindFile || it.Title != "[媒体]" {
			t.Fatalf("%s: kind/title = %q/%q", name, it.Kind, it.Title)
		}
		if len(it.Media) != 0 {
			t.Fatalf("%s: unexpected media %+v", name, it.Media)
		}
	}

	empty := &tg.Message{ID: 22, Date: 1699000000, Media: &tg.MessageMediaEmpty{}}
	if _, ok := MapTelegramMessage(empty, now); ok {
		t.Fatal("MessageMediaEmpty captionless mapped")
	}
}

func TestMapTelegramMessageProgressivePhotoSize(t *testing.T) {
	now := time.Unix(1700000000, 0)
	msg := &tg.Message{
		ID:   23,
		Date: 1699000000,
		Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSizeProgressive{Type: "x", W: 100, H: 999, Sizes: []int{1}},
			&tg.PhotoSizeProgressive{Type: "y", W: 800, H: 10, Sizes: []int{1}},
			&tg.PhotoSizeProgressive{Type: "x", W: 320, H: 999, Sizes: []int{1}},
		}}},
	}
	it, ok := MapTelegramMessage(msg, now)
	if !ok || it.Kind != model.KindImage {
		t.Fatalf("progressive photo = %+v ok=%v", it, ok)
	}
	if len(it.Media) != 1 || it.Media[0].Width != 320 || it.Media[0].Height != 999 {
		t.Fatalf("media = %+v, want width 320 height 999", it.Media)
	}
}

func TestTelegramThumbLocation(t *testing.T) {
	photoMsg := &tg.Message{ID: 1, Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{
		ID: 10, AccessHash: 20, FileReference: []byte("ref"),
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "s", W: 90, H: 90},
			&tg.PhotoSize{Type: "m", W: 320, H: 240},
			&tg.PhotoSize{Type: "x", W: 1280, H: 960},
		},
	}}}
	loc, ok := TelegramThumbLocation(photoMsg)
	if !ok {
		t.Fatal("photo location missing")
	}
	pl, isPhoto := loc.(*tg.InputPhotoFileLocation)
	if !isPhoto || pl.ThumbSize != "x" || pl.ID != 10 || pl.AccessHash != 20 {
		t.Fatalf("photo loc = %+v", loc)
	}

	docMsg := &tg.Message{ID: 2, Media: &tg.MessageMediaDocument{Document: &tg.Document{
		ID: 30, AccessHash: 40, FileReference: []byte("dref"), MimeType: "image/jpeg",
		Thumbs: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "s", W: 90, H: 90}},
	}}}
	loc, ok = TelegramThumbLocation(docMsg)
	if !ok {
		t.Fatal("document location missing")
	}
	dl, isDoc := loc.(*tg.InputDocumentFileLocation)
	if !isDoc || dl.ThumbSize != "" || dl.ID != 30 {
		t.Fatalf("doc loc = %+v", loc)
	}

	videoMsg := &tg.Message{ID: 4, Media: &tg.MessageMediaDocument{Document: &tg.Document{
		ID: 50, AccessHash: 60, FileReference: []byte("vref"), MimeType: "video/mp4",
		Thumbs: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "s", W: 90, H: 90},
			&tg.PhotoSize{Type: "m", W: 320, H: 180},
		},
	}}}
	loc, ok = TelegramThumbLocation(videoMsg)
	if !ok {
		t.Fatal("video location missing")
	}
	dl, isDoc = loc.(*tg.InputDocumentFileLocation)
	if !isDoc || dl.ThumbSize != "m" || dl.ID != 50 {
		t.Fatalf("video loc = %+v", loc)
	}

	if _, ok := TelegramThumbLocation(&tg.Message{ID: 3}); ok {
		t.Fatal("media-less message produced a location")
	}
	if _, ok := TelegramThumbLocation(nil); ok {
		t.Fatal("nil message produced a location")
	}
}

func TestLargestPhotoTypeVariants(t *testing.T) {
	ps := func(typ string, w, h int) tg.PhotoSizeClass { return &tg.PhotoSize{Type: typ, W: w, H: h} }
	prog := func(typ string, w, h int) tg.PhotoSizeClass {
		return &tg.PhotoSizeProgressive{Type: typ, W: w, H: h, Sizes: []int{1}}
	}
	cases := []struct {
		name  string
		sizes []tg.PhotoSizeClass
		want  string
		ok    bool
	}{
		{"largest photo size", []tg.PhotoSizeClass{ps("x", 1280, 960), ps("s", 90, 90)}, "x", true},
		{"progressive largest wins", []tg.PhotoSizeClass{ps("s", 90, 90), ps("x", 800, 600), prog("y", 1280, 960)}, "y", true},
		{"stripped ignored", []tg.PhotoSizeClass{ps("s", 90, 90), &tg.PhotoStrippedSize{Type: "i"}}, "s", true},
		{"empty", nil, "", false},
		{"empty slice", []tg.PhotoSizeClass{}, "", false},
	}
	for _, c := range cases {
		got, ok := largestPhotoType(c.sizes)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: largestPhotoType = %q,%v want %q,%v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestLargestPhotoSizeMixedScores(t *testing.T) {
	w, h := largestPhotoSize([]tg.PhotoSizeClass{
		&tg.PhotoSize{W: 90, H: 90},
		&tg.PhotoSizeProgressive{W: 800, H: 9999},
	})
	if w != 800 || h != 9999 {
		t.Fatalf("progressive wins: %dx%d, want 800x9999", w, h)
	}
	w, h = largestPhotoSize([]tg.PhotoSizeClass{
		&tg.PhotoSizeProgressive{W: 800, H: 10},
		&tg.PhotoSize{W: 1280, H: 960},
	})
	if w != 1280 || h != 960 {
		t.Fatalf("photo size wins: %dx%d, want 1280x960", w, h)
	}
}

func TestMapTelegramMessageWebPagePreview(t *testing.T) {
	now := time.Unix(1700000000, 0)
	photo := &tg.Photo{
		ID: 11, AccessHash: 22, FileReference: []byte("ref"),
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "m", W: 320, H: 240},
			&tg.PhotoSize{Type: "x", W: 1280, H: 960},
		},
	}
	webPage := &tg.MessageMediaWebPage{Webpage: &tg.WebPage{
		URL:         "https://example.com/article",
		Title:       "Article Title",
		Description: "Article summary",
		Author:      "Alice",
		Photo:       photo,
	}}
	msg := &tg.Message{ID: 31, Date: 1699000000, Message: "https://example.com/article", Media: webPage}
	it, ok := MapTelegramMessage(msg, now)
	if !ok {
		t.Fatal("webpage message not mapped")
	}
	if it.Kind != model.KindLink || it.URL != "https://example.com/article" {
		t.Fatalf("kind/url = %q/%q", it.Kind, it.URL)
	}
	if it.Title != "Article Title" || it.Body != "Article summary" || it.Author != "Alice" {
		t.Fatalf("title/body/author = %q / %q / %q", it.Title, it.Body, it.Author)
	}
	if len(it.Media) != 1 || it.Media[0].MIME != "image/jpeg" || it.Media[0].Width != 1280 || it.Media[0].Height != 960 || it.Media[0].URL != "" {
		t.Fatalf("media = %+v", it.Media)
	}
	loc, ok := TelegramThumbLocation(msg)
	if !ok {
		t.Fatal("webpage thumbnail location missing")
	}
	pl, isPhoto := loc.(*tg.InputPhotoFileLocation)
	if !isPhoto || pl.ID != 11 || pl.AccessHash != 22 || pl.ThumbSize != "x" {
		t.Fatalf("location = %+v", loc)
	}

	commentary := &tg.Message{ID: 32, Date: 1699000000, Message: "我的备注 https://example.com/article", Media: webPage}
	it, ok = MapTelegramMessage(commentary, now)
	if !ok {
		t.Fatal("commentary webpage message not mapped")
	}
	if it.Title != "我的备注 https://example.com/article" || it.Body != "我的备注 https://example.com/article" {
		t.Fatalf("commentary title/body overwritten: %q / %q", it.Title, it.Body)
	}
	if len(it.Media) != 1 {
		t.Fatalf("commentary media = %+v", it.Media)
	}

	pending := &tg.Message{ID: 33, Date: 1699000000, Message: "https://x.com/a/status/1", Media: &tg.MessageMediaWebPage{Webpage: &tg.WebPagePending{URL: "https://x.com/a/status/1"}}}
	it, ok = MapTelegramMessage(pending, now)
	if !ok || it.Kind != model.KindLink || it.URL != "https://x.com/a/status/1" {
		t.Fatalf("pending = %+v ok=%v", it, ok)
	}
}

func TestTelegramOriginalLocation(t *testing.T) {
	photo := &tg.Message{ID: 51, Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{
		ID: 1, AccessHash: 2, FileReference: []byte("ref"),
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "m", W: 320, H: 240},
			&tg.PhotoSize{Type: "x", W: 800, H: 600},
			&tg.PhotoSizeProgressive{Type: "y", W: 1280, H: 960},
		},
	}}}
	loc, ok := TelegramOriginalLocation(photo)
	if !ok {
		t.Fatal("photo original location missing")
	}
	pl, isPhoto := loc.(*tg.InputPhotoFileLocation)
	if !isPhoto || pl.ID != 1 || pl.AccessHash != 2 || string(pl.FileReference) != "ref" || pl.ThumbSize != "y" {
		t.Fatalf("photo location = %#v", loc)
	}

	doc := &tg.Message{ID: 52, Media: &tg.MessageMediaDocument{Document: &tg.Document{
		ID: 7, AccessHash: 8, FileReference: []byte("dref"), MimeType: "image/png",
	}}}
	loc, ok = TelegramOriginalLocation(doc)
	if !ok {
		t.Fatal("document original location missing")
	}
	dl, isDoc := loc.(*tg.InputDocumentFileLocation)
	if !isDoc || dl.ID != 7 || dl.AccessHash != 8 || string(dl.FileReference) != "dref" || dl.ThumbSize != "" {
		t.Fatalf("document location = %#v", loc)
	}

	web := &tg.Message{ID: 53, Media: &tg.MessageMediaWebPage{Webpage: &tg.WebPage{
		URL: "https://example.com",
		Photo: &tg.Photo{
			ID: 9, AccessHash: 10, FileReference: []byte("wref"),
			Sizes: []tg.PhotoSizeClass{
				&tg.PhotoSize{Type: "m", W: 320, H: 240},
				&tg.PhotoSizeProgressive{Type: "y", W: 1280, H: 960},
			},
		},
	}}}
	loc, ok = TelegramOriginalLocation(web)
	if !ok {
		t.Fatal("webpage original location missing")
	}
	pl, isPhoto = loc.(*tg.InputPhotoFileLocation)
	if !isPhoto || pl.ID != 9 || pl.AccessHash != 10 || pl.ThumbSize != "y" {
		t.Fatalf("webpage location = %#v", loc)
	}

	noPhotoWeb := &tg.Message{ID: 54, Media: &tg.MessageMediaWebPage{Webpage: &tg.WebPage{URL: "https://example.com"}}}
	if loc, ok := TelegramOriginalLocation(noPhotoWeb); ok || loc != nil {
		t.Fatalf("webpage without photo location = %#v ok=%v, want none", loc, ok)
	}
}
