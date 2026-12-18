package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"collect/internal/model"
	"collect/internal/syncstate"
)

func openTempStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "items.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return st, path
}

func TestStoreRecordsLocalOpsAndPersistence(t *testing.T) {
	st, path := openTempStore(t)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	item := sample("v1", now)
	st.Upsert([]model.Item{item})

	if !st.ToggleStar("rss:v1") {
		t.Fatal("toggle star should return true")
	}
	if st.MarkRead("rss:v1") == false {
		t.Fatal("MarkRead should report change")
	}
	if st.MarkRead("rss:v1") {
		t.Fatal("second MarkRead should be no-op")
	}
	if _, ok := st.DeleteItem("rss:v1"); !ok {
		t.Fatal("delete should succeed")
	}

	pending := st.SyncPending()
	if len(pending) != 3 {
		t.Fatalf("pending = %+v, want star/read/delete", pending)
	}
	if pending[0].Kind != syncstate.OpStar || pending[1].Kind != syncstate.OpRead || pending[2].Kind != syncstate.OpDelete {
		t.Fatalf("pending order = %+v", pending)
	}
	for _, op := range pending {
		if op.Key != "rss:v1" || op.At == 0 {
			t.Fatalf("bad op = %+v", op)
		}
	}
	states := st.SyncStates()
	want := syncstate.ItemState{Read: true, ReadAt: pending[1].At, Starred: true, StarredAt: pending[0].At, Deleted: true, DeletedAt: pending[2].At}
	if states["rss:v1"] != want {
		t.Fatalf("state = %+v, want %+v", states["rss:v1"], want)
	}

	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	gotStates := reopened.SyncStates()
	if gotStates["rss:v1"] != want {
		t.Fatalf("reopened state = %+v", gotStates["rss:v1"])
	}
	if got := reopened.SyncPending(); len(got) != 3 {
		t.Fatalf("reopened pending = %+v", got)
	}
}

func TestOpenSeedsStatesFromLegacyItemsAndTombstones(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.json")
	saved := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	item := model.Item{
		Source: model.SourceRSS, ExternalID: "guid-1", Title: "read and starred",
		Starred: true, Unread: false, SavedAt: saved, SyncedAt: saved,
	}
	data, _ := json.Marshal([]model.Item{item})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	delData, _ := json.Marshal(map[string]bool{"telegram:42": true})
	if err := os.WriteFile(deletedPath(path), delData, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	states := st.SyncStates()
	got := states["rss:guid-1"]
	if !got.Read || !got.Starred || got.ReadAt != saved.UnixMilli() || got.StarredAt != saved.UnixMilli() {
		t.Fatalf("seeded item state = %+v", got)
	}
	del := states["telegram:42"]
	if !del.Deleted || del.DeletedAt == 0 {
		t.Fatalf("seeded tombstone = %+v", del)
	}
	if len(st.SyncPending()) != 0 {
		t.Fatalf("seeding must not create pending ops: %+v", st.SyncPending())
	}
	seeded, err := os.ReadFile(syncPath(path))
	if err != nil || len(seeded) == 0 {
		t.Fatalf("seeded sync file missing: %v", err)
	}
}

func TestApplyRemoteOpsUpdatesItemsAndTombstones(t *testing.T) {
	st, _ := openTempStore(t)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	st.Upsert([]model.Item{sample("v1", now), sample("v2", now)})

	changed := st.ApplyRemoteOps([]syncstate.Op{
		{Key: "rss:v1", Kind: syncstate.OpStar, At: 100},
		{Key: "rss:v1", Kind: syncstate.OpRead, At: 90},
		{Key: "rss:v2", Kind: syncstate.OpDelete, At: 120},
	})
	if !changed {
		t.Fatal("ApplyRemoteOps should report visible change")
	}
	items := st.Items()
	if len(items) != 1 || items[0].ExternalID != "v1" {
		t.Fatalf("items after remote delete = %+v", items)
	}
	if !items[0].Starred || items[0].Unread {
		t.Fatalf("v1 state not applied: %+v", items[0])
	}
	if added := st.Upsert([]model.Item{sample("v2", now)}); added != 0 {
		t.Fatal("remote deleted key must not resurrect on source upsert")
	}
	if len(st.Items()) != 1 {
		t.Fatal("v2 resurrected")
	}

	st.ApplyRemoteOps([]syncstate.Op{{Key: "rss:v3", Kind: syncstate.OpStar, At: 300}})
	if added := st.Upsert([]model.Item{sample("v3", now)}); added != 1 {
		t.Fatalf("v3 should be added")
	}
	for _, it := range st.Items() {
		if it.ExternalID == "v3" && !it.Starred {
			t.Fatalf("pending remote state not applied to newly fetched item: %+v", it)
		}
	}
}

func TestApplyRemoteOpsStarTieAndDeletePriority(t *testing.T) {
	st, _ := openTempStore(t)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	st.Upsert([]model.Item{sample("v1", now)})
	st.ApplyRemoteOps([]syncstate.Op{
		{Key: "rss:v1", Kind: syncstate.OpStar, At: 100},
		{Key: "rss:v1", Kind: syncstate.OpUnstar, At: 100},
	})
	it := st.Items()[0]
	if !it.Starred {
		t.Fatal("same-timestamp unstar must lose to true")
	}
	st.ApplyRemoteOps([]syncstate.Op{
		{Key: "rss:v1", Kind: syncstate.OpUnstar, At: 200},
		{Key: "rss:v1", Kind: syncstate.OpDelete, At: 250},
		{Key: "rss:v1", Kind: syncstate.OpStar, At: 300},
	})
	if len(st.Items()) != 0 {
		t.Fatal("delete should win over later star")
	}
	state := st.SyncStates()["rss:v1"]
	if !state.Deleted || state.Starred {
		t.Fatalf("state after delete = %+v", state)
	}
}

func TestSyncMetaMethods(t *testing.T) {
	st, path := openTempStore(t)
	id, err := st.SyncDeviceID()
	if err != nil || id == "" {
		t.Fatalf("device id = %q, %v", id, err)
	}
	if again, _ := st.SyncDeviceID(); again != id {
		t.Fatal("device id should be stable")
	}
	if st.SyncBootstrapped() {
		t.Fatal("new store must not be bootstrapped")
	}
	if err := st.MarkSyncBootstrapped(); err != nil {
		t.Fatal(err)
	}
	if !st.SyncBootstrapped() {
		t.Fatal("bootstrapped not set")
	}
	if err := st.AckSyncPending(2); err != nil {
		t.Fatal(err)
	}
	if err := st.AdvanceSyncPushSeq(3); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	if err := st.SetSyncProgress(42, at); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSyncProgress(10, at); err != nil {
		t.Fatal(err)
	}
	if st.SyncPushSeq() != 3 || st.SyncPullCursor() != 42 || !st.SyncLastSyncAt().Equal(at) {
		t.Fatalf("meta = seq %d cursor %d at %v", st.SyncPushSeq(), st.SyncPullCursor(), st.SyncLastSyncAt())
	}
	if err := st.ResetSyncLink(); err != nil {
		t.Fatal(err)
	}
	if st.SyncPushSeq() != 0 || st.SyncPullCursor() != 0 || st.SyncBootstrapped() || !st.SyncLastSyncAt().IsZero() {
		t.Fatalf("reset failed: seq=%d cursor=%d boot=%v", st.SyncPushSeq(), st.SyncPullCursor(), st.SyncBootstrapped())
	}
	if id2, _ := st.SyncDeviceID(); id2 == "" || id2 == id {
		t.Fatalf("device id after reset = %q", id2)
	}
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(syncPath(path)); err != nil {
		t.Fatalf("sync file missing: %v", err)
	}
}
