package syncstate

import (
	"sort"
	"strings"
)

type OpKind string

const (
	OpStar   OpKind = "star"
	OpUnstar OpKind = "unstar"
	OpRead   OpKind = "read"
	OpDelete OpKind = "delete"
)

type Op struct {
	Key  string `json:"k"`
	Kind OpKind `json:"o"`
	At   int64  `json:"t"`
}

type ItemState struct {
	Read      bool  `json:"read,omitempty"`
	ReadAt    int64 `json:"read_at,omitempty"`
	Starred   bool  `json:"starred,omitempty"`
	StarredAt int64 `json:"starred_at,omitempty"`
	Deleted   bool  `json:"deleted,omitempty"`
	DeletedAt int64 `json:"deleted_at,omitempty"`
}

type BatchPayload struct {
	Snapshot bool     `json:"snapshot,omitempty"`
	Ops      []Op     `json:"ops"`
	FeedOps  []FeedOp `json:"feed_ops,omitempty"`
}

func ApplyOp(st *ItemState, op Op) bool {
	switch op.Kind {
	case OpDelete:
		if !st.Deleted {
			st.Deleted = true
			st.DeletedAt = op.At
			return true
		}
		if op.At > st.DeletedAt {
			st.DeletedAt = op.At
			return true
		}
		return false
	case OpRead:
		if st.Deleted {
			return false
		}
		changed := !st.Read || (op.At > st.ReadAt && st.Read)
		prev := *st
		st.Read = true
		if op.At > st.ReadAt {
			st.ReadAt = op.At
		}
		return changed && *st != prev
	case OpStar:
		if st.Deleted || op.At < st.StarredAt {
			return false
		}
		prev := *st
		st.Starred = true
		if op.At > st.StarredAt {
			st.StarredAt = op.At
		}
		return *st != prev
	case OpUnstar:
		if st.Deleted || op.At <= st.StarredAt {
			return false
		}
		prev := *st
		st.Starred = false
		st.StarredAt = op.At
		return *st != prev
	}
	return false
}

func SnapshotOps(states map[string]ItemState) []Op {
	keys := make([]string, 0, len(states))
	for k := range states {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var ops []Op
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			continue
		}
		st := states[key]
		if st.Deleted {
			ops = append(ops, Op{Key: key, Kind: OpDelete, At: st.DeletedAt})
			continue
		}
		if st.Read {
			ops = append(ops, Op{Key: key, Kind: OpRead, At: st.ReadAt})
		}
		if st.Starred {
			ops = append(ops, Op{Key: key, Kind: OpStar, At: st.StarredAt})
		} else if st.StarredAt > 0 {
			ops = append(ops, Op{Key: key, Kind: OpUnstar, At: st.StarredAt})
		}
	}
	return ops
}

type FeedOpKind string

const (
	FeedSubscribe   FeedOpKind = "feed_sub"
	FeedUnsubscribe FeedOpKind = "feed_unsub"
)

type FeedOp struct {
	URL   string     `json:"url"`
	Title string     `json:"title,omitempty"`
	Kind  FeedOpKind `json:"kind"`
	At    int64      `json:"at"`
}

type FeedState struct {
	Subscribed bool   `json:"subscribed,omitempty"`
	Title      string `json:"title,omitempty"`
	At         int64  `json:"at,omitempty"`
}

func (st FeedState) kind() FeedOpKind {
	if st.Subscribed {
		return FeedSubscribe
	}
	return FeedUnsubscribe
}

func (st FeedState) isZero() bool {
	return st.At == 0 && !st.Subscribed && st.Title == ""
}

func ApplyFeedOp(st *FeedState, op FeedOp) bool {
	if op.Kind != FeedSubscribe && op.Kind != FeedUnsubscribe {
		return false
	}
	if st.isZero() && op.At < 0 {
		return false
	}
	if op.At < st.At {
		return false
	}
	if op.At == st.At && !st.isZero() {
		if op.Kind != st.kind() {
			if op.Kind == FeedSubscribe {
				return false
			}
			next := FeedState{At: st.At}
			if next == *st {
				return false
			}
			*st = next
			return true
		}
		if op.Kind == FeedUnsubscribe {
			return false
		}
		title := strings.TrimSpace(op.Title)
		if title == st.Title {
			return false
		}
		if title > st.Title {
			st.Title = title
			return true
		}
		return false
	}
	next := FeedState{At: op.At}
	if op.Kind == FeedSubscribe {
		next.Subscribed = true
		next.Title = strings.TrimSpace(op.Title)
	}
	if next == *st {
		return false
	}
	*st = next
	return true
}

func SnapshotFeedOps(states map[string]FeedState) []FeedOp {
	keys := make([]string, 0, len(states))
	for k := range states {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var ops []FeedOp
	for _, key := range keys {
		url := strings.TrimSpace(key)
		if url == "" {
			continue
		}
		st := states[key]
		if st.isZero() {
			continue
		}
		op := FeedOp{URL: url, At: st.At, Kind: FeedUnsubscribe}
		if st.Subscribed {
			op.Kind = FeedSubscribe
			op.Title = st.Title
		}
		ops = append(ops, op)
	}
	return ops
}
