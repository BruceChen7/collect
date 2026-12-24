package app

import (
	"context"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"collect/internal/model"
)

type oneShot struct{ fired bool }

func (o *oneShot) try() bool {
	if o.fired {
		return false
	}
	o.fired = true
	return true
}

func (o *oneShot) mark()     { o.fired = true }
func (o *oneShot) reset()    { o.fired = false }
func (o oneShot) done() bool { return o.fired }

type keyedRun struct {
	key      string
	busy     bool
	cancelFn context.CancelFunc
	seq      int
}

func (r keyedRun) running() bool          { return r.busy }
func (r keyedRun) active(key string) bool { return r.busy && r.key == key }
func (r keyedRun) stale(seq int) bool     { return seq != r.seq }

func (r *keyedRun) begin(key string, cancel context.CancelFunc) int {
	r.seq++
	r.key = key
	r.busy = true
	r.cancelFn = cancel
	return r.seq
}

func (r *keyedRun) finish(seq int) bool {
	if seq != r.seq {
		return false
	}
	r.busy = false
	r.key = ""
	r.cancelFn = nil
	return true
}

func (r *keyedRun) cancel() {
	if r.cancelFn != nil {
		r.cancelFn()
	}
	r.busy = false
	r.key = ""
	r.cancelFn = nil
	r.seq++
}

type originalDownloadView struct {
	busy   bool
	key    string
	errKey string
	errMsg string
}

type workerTries struct {
	busy  bool
	tried map[string]bool
}

func (w workerTries) running() bool            { return w.busy }
func (w workerTries) triedKey(key string) bool { return w.tried[key] }

func (w *workerTries) claim(key string) {
	if w.tried == nil {
		w.tried = map[string]bool{}
	}
	w.tried[key] = true
}

func (w *workerTries) begin()  { w.busy = true }
func (w *workerTries) finish() { w.busy = false }

type sourceBusyState struct {
	Raindrop bool
	RSS      bool
	Telegram bool
}

func (s sourceBusyState) get(src model.Source) bool {
	switch src {
	case model.SourceRaindrop:
		return s.Raindrop
	case model.SourceRSS:
		return s.RSS
	case model.SourceTelegram:
		return s.Telegram
	default:
		return false
	}
}

func (a *app) sourceIsBusy(src model.Source) bool { return a.sourceBusy.Get().get(src) }

func (a *app) setSourceBusy(src model.Source, busy bool) {
	a.sourceBusy.Set(a.sourceBusy.Get().with(src, busy))
}

func (s sourceBusyState) with(src model.Source, busy bool) sourceBusyState {
	switch src {
	case model.SourceRaindrop:
		s.Raindrop = busy
	case model.SourceRSS:
		s.RSS = busy
	case model.SourceTelegram:
		s.Telegram = busy
	}
	return s
}

type rssPollState struct {
	lastSync time.Time
}

func (s *rssPollState) mark(now time.Time) { s.lastSync = now }
func (s rssPollState) due(intervalMinutes int, now time.Time) bool {
	return rssPollDue(s.lastSync, intervalMinutes, now)
}

type deleteDialogKind uint8

const (
	deleteDialogClosed deleteDialogKind = iota
	deleteDialogGeneric
	deleteDialogTelegramChoice
	deleteDialogTelegramLocalOnly
)

type deleteDialogState struct {
	target *model.Item
}

func (d deleteDialogState) open() bool { return d.target != nil }

func (d deleteDialogState) kind(loggedIn bool) deleteDialogKind {
	if d.target == nil {
		return deleteDialogClosed
	}
	if d.target.Source != model.SourceTelegram {
		return deleteDialogGeneric
	}
	if canDeleteTelegramRemote(*d.target, loggedIn) {
		return deleteDialogTelegramChoice
	}
	return deleteDialogTelegramLocalOnly
}

type updateCheckPhase uint8

const (
	updateCheckIdle updateCheckPhase = iota
	updateCheckRunning
)

type updateCheckState struct {
	phase updateCheckPhase
}

func (s updateCheckState) checking() bool { return s.phase == updateCheckRunning }

func (s *updateCheckState) begin() bool {
	if s.phase != updateCheckIdle {
		return false
	}
	s.phase = updateCheckRunning
	return true
}

func (s *updateCheckState) finish() bool {
	if s.phase == updateCheckIdle {
		return false
	}
	s.phase = updateCheckIdle
	return true
}

type updateRun struct {
	finished bool
	answered bool
}

func (r *updateRun) answer() bool {
	if r.finished || r.answered {
		return false
	}
	r.answered = true
	return true
}

func (r *updateRun) finish() bool {
	if r.finished {
		return false
	}
	r.finished = true
	return true
}

type youtubeAuthPhase uint8

const (
	youtubeAuthIdle youtubeAuthPhase = iota
	youtubeAuthWaiting
)

type youtubeAuthState struct {
	phase      youtubeAuthPhase
	prevStatus string
	cancel     context.CancelFunc
	seq        int
}

func (s youtubeAuthState) waiting() bool      { return s.phase == youtubeAuthWaiting }
func (s youtubeAuthState) stale(seq int) bool { return seq != s.seq }

func (s *youtubeAuthState) start(prevStatus string, cancel context.CancelFunc) int {
	s.seq++
	s.phase = youtubeAuthWaiting
	s.prevStatus = prevStatus
	s.cancel = cancel
	return s.seq
}

func (s *youtubeAuthState) finish(seq int) bool {
	if seq != s.seq {
		return false
	}
	s.cancel = nil
	s.phase = youtubeAuthIdle
	return true
}

func (s *youtubeAuthState) cancelWaiting() (string, bool) {
	if s.phase != youtubeAuthWaiting {
		return "", false
	}
	if s.cancel != nil {
		s.cancel()
	}
	prev := s.prevStatus
	s.cancel = nil
	s.phase = youtubeAuthIdle
	s.seq++
	return prev, true
}

func (s *youtubeAuthState) invalidate() {
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = nil
	s.phase = youtubeAuthIdle
	s.seq++
}

type youtubeSyncState struct {
	busy bool
	seq  int
}

func (s youtubeSyncState) running() bool      { return s.busy }
func (s youtubeSyncState) stale(seq int) bool { return seq != s.seq }

func (s *youtubeSyncState) begin() int {
	s.seq++
	s.busy = true
	return s.seq
}

func (s *youtubeSyncState) finish(seq int) bool {
	if seq != s.seq {
		return false
	}
	s.busy = false
	return true
}

func (s *youtubeSyncState) reset() {
	s.seq++
	s.busy = false
}

type youtubeTokenCache struct {
	accessToken string
	expiry      time.Time
}

func (c *youtubeTokenCache) set(token string, expiry time.Time) {
	if token != "" {
		c.accessToken = token
	}
	if !expiry.IsZero() {
		c.expiry = expiry
	}
}

func (c *youtubeTokenCache) clear() {
	c.accessToken = ""
	c.expiry = time.Time{}
}

func (c youtubeTokenCache) needsRefresh(now time.Time) bool {
	return c.accessToken == "" || (!c.expiry.IsZero() && c.expiry.Sub(now) < time.Minute)
}

type syncPhase uint8

const (
	syncPhaseUnconfigured syncPhase = iota
	syncPhaseRunning
	syncPhaseFailed
	syncPhaseIdle
)

func (v syncView) phase() syncPhase {
	switch {
	case v.Busy:
		return syncPhaseRunning
	case !v.Configured:
		return syncPhaseUnconfigured
	case v.Error != "":
		return syncPhaseFailed
	default:
		return syncPhaseIdle
	}
}

type syncRuntime struct {
	seq  int
	auto oneShot
}

func (r *syncRuntime) nextSeq() int {
	r.seq++
	return r.seq
}

func (r syncRuntime) stale(seq int) bool { return seq != r.seq }

type chipFilter string

const (
	chipUnread chipFilter = "unread"
	chipStar   chipFilter = "star"
	chipAll    chipFilter = "all"
)

type searchState struct {
	query   string
	editing bool
}

type selectionState struct {
	key        string
	detailOpen bool
}

func (s selectionState) selectKey(key string) selectionState {
	return selectionState{key: key, detailOpen: true}
}

func (s selectionState) withKey(key string) selectionState {
	s.key = key
	return s
}

func (s selectionState) closeDetail() selectionState {
	s.detailOpen = false
	return s
}

type listAnchorPhase uint8

const (
	listAnchorNone listAnchorPhase = iota
	listAnchorPinned
)

type listAnchor struct {
	phase  listAnchorPhase
	key    string
	row    int
	offset core.Points
}

func listAnchorFor(filtered []*model.Item, key string, pos core.ListPosition, havePos bool) listAnchor {
	if !havePos {
		return listAnchor{phase: listAnchorNone}
	}
	for i, it := range filtered {
		if it.Key() == key && i == pos.Index {
			return listAnchor{phase: listAnchorPinned, key: key, row: i, offset: pos.Offset}
		}
	}
	return listAnchor{phase: listAnchorNone}
}

type listRestorePhase uint8

const (
	listRestoreNone listRestorePhase = iota
	listRestoreRow
	listRestoreEnd
)

type listRestore struct {
	phase  listRestorePhase
	row    int
	offset core.Points
}

func listRestoreAfterRemoval(anchor listAnchor, stillListed bool, count int) listRestore {
	if anchor.phase != listAnchorPinned || stillListed {
		return listRestore{phase: listRestoreNone}
	}
	if anchor.row < count {
		return listRestore{phase: listRestoreRow, row: anchor.row, offset: anchor.offset}
	}
	if count > 0 {
		return listRestore{phase: listRestoreEnd}
	}
	return listRestore{phase: listRestoreNone}
}
