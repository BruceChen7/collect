package store

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"collect/internal/syncstate"
)

type syncData struct {
	Seeded       bool                           `json:"seeded,omitempty"`
	Bootstrapped bool                           `json:"bootstrapped,omitempty"`
	DeviceID     string                         `json:"device_id,omitempty"`
	PushSeq      int64                          `json:"push_seq,omitempty"`
	PullCursor   int64                          `json:"pull_cursor,omitempty"`
	LastSyncAt   time.Time                      `json:"last_sync_at,omitempty"`
	States       map[string]syncstate.ItemState `json:"states,omitempty"`
	Pending      []syncstate.Op                 `json:"pending,omitempty"`
}

func newSyncData() syncData {
	return syncData{States: map[string]syncstate.ItemState{}}
}

func syncPath(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasSuffix(path, ".json") {
		return strings.TrimSuffix(path, ".json") + ".sync.json"
	}
	return path + ".sync.json"
}

func (s *Store) seedSyncLocked() error {
	if s.syncState.Seeded {
		return nil
	}
	if s.syncState.States == nil {
		s.syncState.States = map[string]syncstate.ItemState{}
	}
	now := time.Now().UnixMilli()
	for _, it := range s.items {
		key := it.Key()
		if _, ok := s.syncState.States[key]; ok {
			continue
		}
		var st syncstate.ItemState
		at := it.SavedAt.UnixMilli()
		if it.SavedAt.IsZero() {
			at = now
		}
		if it.Starred {
			st.Starred = true
			st.StarredAt = at
		}
		if !it.Unread {
			st.Read = true
			st.ReadAt = at
		}
		if st.Starred || st.Read {
			s.syncState.States[key] = st
		}
	}
	for key := range s.deleted {
		st := s.syncState.States[key]
		if !st.Deleted {
			st.Deleted = true
			st.DeletedAt = now
			s.syncState.States[key] = st
		}
	}
	s.syncState.Seeded = true
	return saveSyncFile(s.path, s.syncState)
}

func (s *Store) recordLocalOpLocked(op syncstate.Op) {
	if s.syncState.States == nil {
		s.syncState.States = map[string]syncstate.ItemState{}
	}
	st := s.syncState.States[op.Key]
	syncstate.ApplyOp(&st, op)
	s.syncState.States[op.Key] = st
	s.syncState.Pending = append(s.syncState.Pending, op)
}

func (s *Store) cloneSyncStateLocked() syncData {
	cp := s.syncState
	cp.States = make(map[string]syncstate.ItemState, len(s.syncState.States))
	for k, v := range s.syncState.States {
		cp.States[k] = v
	}
	cp.Pending = append([]syncstate.Op(nil), s.syncState.Pending...)
	return cp
}

func saveSyncFile(path string, state syncData) error {
	if path == "" {
		return nil
	}
	data, err := encodeJSON(state)
	if err != nil {
		return err
	}
	return writeFileAtomic(syncPath(path), data)
}

func (s *Store) SyncDeviceID() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(s.syncState.DeviceID) != "" {
		return s.syncState.DeviceID, nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s.syncState.DeviceID = hex.EncodeToString(b)
	s.markDirtyLocked(dirtySync)
	return s.syncState.DeviceID, nil
}

func (s *Store) SyncStates() map[string]syncstate.ItemState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]syncstate.ItemState, len(s.syncState.States))
	for k, v := range s.syncState.States {
		out[k] = v
	}
	return out
}

func (s *Store) SyncPending() []syncstate.Op {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]syncstate.Op(nil), s.syncState.Pending...)
}

func (s *Store) SyncBootstrapped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncState.Bootstrapped
}

func (s *Store) SyncPushSeq() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncState.PushSeq
}

func (s *Store) SyncPullCursor() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncState.PullCursor
}

func (s *Store) SyncLastSyncAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncState.LastSyncAt
}

func (s *Store) MarkSyncBootstrapped() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncState.Bootstrapped = true
	s.markDirtyLocked(dirtySync)
	return nil
}

func (s *Store) AckSyncPending(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n <= 0 {
		return nil
	}
	if n >= len(s.syncState.Pending) {
		s.syncState.Pending = nil
	} else {
		s.syncState.Pending = append([]syncstate.Op(nil), s.syncState.Pending[n:]...)
	}
	s.markDirtyLocked(dirtySync)
	return nil
}

func (s *Store) AdvanceSyncPushSeq(seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq > s.syncState.PushSeq {
		s.syncState.PushSeq = seq
		s.markDirtyLocked(dirtySync)
	}
	return nil
}

func (s *Store) SetSyncProgress(cursor int64, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cursor > s.syncState.PullCursor {
		s.syncState.PullCursor = cursor
	}
	s.syncState.LastSyncAt = at
	s.markDirtyLocked(dirtySync)
	return nil
}

func (s *Store) ResetSyncLink() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncState.DeviceID = ""
	s.syncState.PushSeq = 0
	s.syncState.PullCursor = 0
	s.syncState.LastSyncAt = time.Time{}
	s.syncState.Bootstrapped = false
	s.markDirtyLocked(dirtySync)
	return nil
}

func (s *Store) ApplyRemoteOps(ops []syncstate.Op) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ops) == 0 {
		return false
	}
	if s.syncState.States == nil {
		s.syncState.States = map[string]syncstate.ItemState{}
	}
	affected := map[string]bool{}
	stateChanged := false
	for _, op := range ops {
		key := strings.TrimSpace(op.Key)
		if key == "" {
			continue
		}
		op.Key = key
		st := s.syncState.States[key]
		if syncstate.ApplyOp(&st, op) {
			s.syncState.States[key] = st
			affected[key] = true
			stateChanged = true
		}
	}
	itemsChanged := false
	deletedChanged := false
	for key := range affected {
		st := s.syncState.States[key]
		if st.Deleted {
			if !s.deleted[key] {
				s.deleted[key] = true
				deletedChanged = true
			}
			if pos, ok := s.index[key]; ok {
				s.removeItemLocked(pos)
				itemsChanged = true
			}
			continue
		}
		if pos, ok := s.index[key]; ok {
			if s.items[pos].Starred != st.Starred || s.items[pos].Unread == st.Read {
				s.items[pos].Starred = st.Starred
				s.items[pos].Unread = !st.Read
				itemsChanged = true
			}
		}
	}
	kind := dirtyKind(0)
	if itemsChanged {
		kind |= dirtyItems
	}
	if deletedChanged {
		kind |= dirtyDeleted
	}
	if stateChanged || itemsChanged || deletedChanged {
		kind |= dirtySync
	}
	if kind != 0 {
		s.markDirtyLocked(kind)
	}
	return itemsChanged || deletedChanged
}

func (s *Store) removeItemLocked(pos int) {
	copy(s.items[pos:], s.items[pos+1:])
	s.items = s.items[:len(s.items)-1]
	s.index = make(map[string]int, len(s.items))
	for i, it := range s.items {
		s.index[it.Key()] = i
	}
}
