package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
)

func TestOneShot(t *testing.T) {
	var o oneShot
	if o.done() {
		t.Fatal("fresh oneShot is done")
	}
	if !o.try() || !o.done() {
		t.Fatal("first try should fire and mark done")
	}
	if o.try() {
		t.Fatal("second try should not fire")
	}
	o.reset()
	if o.done() || !o.try() {
		t.Fatal("reset should allow one more fire")
	}
}

func TestKeyedRun(t *testing.T) {
	var r keyedRun
	cancelled := false
	cancel := func() { cancelled = true }
	seq := r.begin("a", cancel)
	if !r.running() || !r.active("a") || r.active("b") || !r.stale(seq+1) {
		t.Fatal("begin should mark active key and reject stale seq")
	}
	if r.finish(seq + 1) {
		t.Fatal("stale finish should be ignored")
	}
	if !r.finish(seq) || r.running() || r.active("a") {
		t.Fatal("finish should clear active run")
	}
	seq = r.begin("b", cancel)
	r.cancel()
	if !cancelled || r.running() || !r.stale(seq) {
		t.Fatal("cancel should cancel function, clear run and bump seq")
	}
}

func TestWorkerTries(t *testing.T) {
	var w workerTries
	if w.running() || w.triedKey("a") {
		t.Fatal("fresh worker should be idle and untried")
	}
	w.claim("a")
	if !w.triedKey("a") || w.triedKey("b") {
		t.Fatal("claim should mark only that key")
	}
	w.begin()
	if !w.running() {
		t.Fatal("begin should mark busy")
	}
	w.finish()
	if w.running() {
		t.Fatal("finish should clear busy")
	}
}

func TestSourceBusyState(t *testing.T) {
	var s sourceBusyState
	s = s.with(model.SourceRaindrop, true)
	if !s.get(model.SourceRaindrop) || s.get(model.SourceRSS) || s.get(model.SourceTelegram) {
		t.Fatal("source busy toggle leaked to another source")
	}
	s = s.with(model.SourceRaindrop, false)
	if s.get(model.SourceRaindrop) {
		t.Fatal("source busy clear failed")
	}
}

func TestRSSPollState(t *testing.T) {
	var s rssPollState
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)
	if !s.due(30, now) {
		t.Fatal("never-synced poll should be due")
	}
	s.mark(now)
	if s.due(0, now.Add(time.Hour)) || s.due(30, now.Add(29*time.Minute)) || !s.due(30, now.Add(30*time.Minute)) {
		t.Fatal("poll due boundaries wrong")
	}
}

func TestDeleteDialogState(t *testing.T) {
	var closed deleteDialogState
	if closed.open() || closed.kind(true) != deleteDialogClosed {
		t.Fatal("zero delete dialog should be closed")
	}
	plain := deleteDialogState{target: &model.Item{Source: model.SourceRaindrop}}
	if !plain.open() || plain.kind(false) != deleteDialogGeneric {
		t.Fatal("non-telegram item should open generic dialog")
	}
	tg := deleteDialogState{target: &model.Item{Source: model.SourceTelegram, ExternalID: "42"}}
	if tg.kind(false) != deleteDialogTelegramLocalOnly {
		t.Fatal("logged-out telegram item should only delete locally")
	}
	if tg.kind(true) != deleteDialogTelegramChoice {
		t.Fatal("logged-in telegram item with id should offer choice")
	}
	invalid := deleteDialogState{target: &model.Item{Source: model.SourceTelegram, ExternalID: "bad"}}
	if invalid.kind(true) != deleteDialogTelegramLocalOnly {
		t.Fatal("telegram item without numeric id should only delete locally")
	}
}

func TestUpdateCheckState(t *testing.T) {
	var s updateCheckState
	if s.checking() || !s.begin() || !s.checking() || s.begin() {
		t.Fatal("update check begin should be one-shot")
	}
	if !s.finish() || s.checking() || s.finish() {
		t.Fatal("update check finish should return to idle once")
	}
	var run updateRun
	if run.answer() != true || run.answer() != false {
		t.Fatal("update run should accept one answer")
	}
	if !run.finish() || run.finish() || run.answer() {
		t.Fatal("update run finish should block later transitions")
	}
}

func TestYouTubeStateMachines(t *testing.T) {
	var auth youtubeAuthState
	cancelled := 0
	prev := "connected"
	seq := auth.start(prev, func() { cancelled++ })
	if !auth.waiting() || !auth.stale(seq+1) {
		t.Fatal("start should enter waiting state")
	}
	if _, ok := auth.cancelWaiting(); !ok {
		t.Fatal("cancelWaiting should cancel active auth")
	}
	if cancelled != 1 || auth.waiting() {
		t.Fatal("cancelWaiting should call cancel and leave waiting")
	}

	seq = auth.start(prev, func() {})
	if auth.finish(seq+1) || !auth.waiting() {
		t.Fatal("stale finish should be ignored")
	}
	if !auth.finish(seq) || auth.waiting() {
		t.Fatal("finish should clear waiting")
	}

	var syncState youtubeSyncState
	syncSeq := syncState.begin()
	if !syncState.running() || !syncState.stale(syncSeq+1) {
		t.Fatal("youtube sync begin should run")
	}
	if syncState.finish(syncSeq+1) || !syncState.running() {
		t.Fatal("stale youtube sync finish should be ignored")
	}
	if !syncState.finish(syncSeq) || syncState.running() {
		t.Fatal("youtube sync finish should clear busy")
	}

	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	var cache youtubeTokenCache
	if !cache.needsRefresh(now) {
		t.Fatal("empty token should need refresh")
	}
	cache.set("tok", now.Add(2*time.Minute))
	if cache.needsRefresh(now) {
		t.Fatal("token with two minutes left should not refresh")
	}
	if !cache.needsRefresh(now.Add(90 * time.Second)) {
		t.Fatal("token within one minute should refresh")
	}
	cache.clear()
	if cache.accessToken != "" || !cache.expiry.IsZero() {
		t.Fatal("clear should empty token cache")
	}
}

func TestSyncViewPhaseAndRuntime(t *testing.T) {
	cases := []struct {
		view syncView
		want syncPhase
	}{
		{syncView{Busy: true, Configured: true}, syncPhaseRunning},
		{syncView{Configured: false}, syncPhaseUnconfigured},
		{syncView{Configured: true, Error: "x"}, syncPhaseFailed},
		{syncView{Configured: true}, syncPhaseIdle},
	}
	for _, tc := range cases {
		if got := tc.view.phase(); got != tc.want {
			t.Fatalf("phase(%+v) = %v, want %v", tc.view, got, tc.want)
		}
	}
	var r syncRuntime
	seq := r.nextSeq()
	if !r.stale(seq+1) || r.nextSeq() == seq {
		t.Fatal("syncRuntime seq should advance and reject stale")
	}
}

func TestSelectionAndFilterState(t *testing.T) {
	sel := selectionState{}
	sel = sel.selectKey("a")
	if sel.key != "a" || !sel.detailOpen {
		t.Fatal("selectKey should select and open detail")
	}
	sel = sel.closeDetail()
	if sel.detailOpen || sel.key != "a" {
		t.Fatal("closeDetail should keep selection key")
	}
	sel = sel.withKey("b")
	if sel.key != "b" || sel.detailOpen {
		t.Fatal("withKey should preserve detail state")
	}
}

func TestListAnchorAndRestore(t *testing.T) {
	items := []model.Item{
		{ExternalID: "a"},
		{ExternalID: "b"},
		{ExternalID: "c"},
	}
	refs := []*model.Item{&items[0], &items[1], &items[2]}
	key := items[1].Key()
	pinned := listAnchorFor(refs, key, core.ListPosition{Index: 1, Offset: 6}, true)
	if pinned.phase != listAnchorPinned || pinned.key != key || pinned.row != 1 || pinned.offset != 6 {
		t.Fatalf("pinned anchor = %+v", pinned)
	}
	if got := listAnchorFor(refs, key, core.ListPosition{Index: 1}, false); got.phase != listAnchorNone {
		t.Fatalf("anchor without list position = %+v, want none", got)
	}
	if got := listAnchorFor(refs, key, core.ListPosition{Index: 0}, true); got.phase != listAnchorNone {
		t.Fatalf("anchor below first visible row = %+v, want none", got)
	}
	if got := listAnchorFor(refs, "missing", core.ListPosition{Index: 0}, true); got.phase != listAnchorNone {
		t.Fatalf("anchor for absent key = %+v, want none", got)
	}

	if got := listRestoreAfterRemoval(pinned, true, 3); got.phase != listRestoreNone {
		t.Fatalf("restore while row remains = %+v, want none", got)
	}
	if got := listRestoreAfterRemoval(pinned, false, 3); got.phase != listRestoreRow || got.row != 1 || got.offset != 6 {
		t.Fatalf("restore next row = %+v, want row 1 offset 6", got)
	}
	if got := listRestoreAfterRemoval(pinned, false, 1); got.phase != listRestoreEnd {
		t.Fatalf("restore past last row = %+v, want end", got)
	}
	if got := listRestoreAfterRemoval(pinned, false, 0); got.phase != listRestoreNone {
		t.Fatalf("restore into empty list = %+v, want none", got)
	}
	if got := listRestoreAfterRemoval(listAnchor{phase: listAnchorNone}, false, 3); got.phase != listRestoreNone {
		t.Fatalf("restore without anchor = %+v, want none", got)
	}
}
