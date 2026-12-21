package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestScanTelegramHistoryPagesUntilMinID(t *testing.T) {
	var offsets []int
	pages := map[int]TelegramHistoryPage{
		0: {
			Messages: []*tg.Message{{ID: 10}, {ID: 9}},
			RawCount: 2, MinID: 9,
		},
		9: {
			Messages: []*tg.Message{{ID: 8}, {ID: 7}},
			RawCount: 2, MinID: 7,
		},
	}
	fetch := func(_ context.Context, _, offsetID, _ int) (TelegramHistoryPage, error) {
		offsets = append(offsets, offsetID)
		return pages[offsetID], nil
	}
	got, err := ScanTelegramHistory(context.Background(), fetch, 7, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("messages = %d, want 4", len(got))
	}
	for _, id := range []int{7, 8, 9, 10} {
		if got[id] == nil {
			t.Fatalf("missing message %d", id)
		}
	}
	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != 9 {
		t.Fatalf("offsets = %v, want [0 9]", offsets)
	}
}

func TestScanTelegramHistoryRetriesFloodWaitAndTransient(t *testing.T) {
	var sleeps []time.Duration
	sleep := func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	attempt := 0
	fetch := func(_ context.Context, _, _, _ int) (TelegramHistoryPage, error) {
		attempt++
		switch attempt {
		case 1:
			return TelegramHistoryPage{}, tgerr.New(420, "FLOOD_WAIT_5")
		case 2:
			return TelegramHistoryPage{}, errors.New("rpc 500")
		case 3:
			return TelegramHistoryPage{}, errors.New("rpc 500")
		default:
			return TelegramHistoryPage{
				Messages: []*tg.Message{{ID: 10}},
				RawCount: 1, MinID: 10,
			}, nil
		}
	}
	got, err := ScanTelegramHistory(context.Background(), fetch, 10, 100, sleep)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[10] == nil {
		t.Fatalf("messages = %+v", got)
	}
	if len(sleeps) != 3 {
		t.Fatalf("sleeps = %v, want 3 waits", sleeps)
	}
	if sleeps[0] != 6*time.Second || sleeps[1] != time.Second || sleeps[2] != 2*time.Second {
		t.Fatalf("sleeps = %v, want [6s 1s 2s]", sleeps)
	}
}

func TestScanTelegramHistoryReturnsPersistentError(t *testing.T) {
	boom := errors.New("rpc 500")
	calls := 0
	fetch := func(_ context.Context, _, _, _ int) (TelegramHistoryPage, error) {
		calls++
		return TelegramHistoryPage{}, boom
	}
	if _, err := ScanTelegramHistory(context.Background(), fetch, 1, 100, func(context.Context, time.Duration) error { return nil }); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if calls != scanTransientRetries+1 {
		t.Fatalf("calls = %d, want %d", calls, scanTransientRetries+1)
	}
}
