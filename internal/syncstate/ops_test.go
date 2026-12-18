package syncstate

import "testing"

func TestApplyOpStarUnstarAndTie(t *testing.T) {
	var st ItemState
	if !ApplyOp(&st, Op{Key: "k", Kind: OpStar, At: 100}) {
		t.Fatal("star should change state")
	}
	if !st.Starred || st.StarredAt != 100 {
		t.Fatalf("after star: %+v", st)
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpStar, At: 90}) {
		t.Fatal("older star should be ignored")
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpUnstar, At: 100}) {
		t.Fatal("unstar at same timestamp must lose to true (OR tie)")
	}
	if !st.Starred {
		t.Fatal("tie should keep starred true")
	}
	if !ApplyOp(&st, Op{Key: "k", Kind: OpUnstar, At: 200}) {
		t.Fatal("newer unstar should apply")
	}
	if st.Starred || st.StarredAt != 200 {
		t.Fatalf("after unstar: %+v", st)
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpStar, At: 150}) {
		t.Fatal("older star should not override newer unstar")
	}
}

func TestApplyOpReadIsMonotonicOR(t *testing.T) {
	var st ItemState
	if !ApplyOp(&st, Op{Key: "k", Kind: OpRead, At: 50}) {
		t.Fatal("first read should apply")
	}
	if !st.Read || st.ReadAt != 50 {
		t.Fatalf("after read: %+v", st)
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpRead, At: 40}) {
		t.Fatal("older read should not change state")
	}
	if !ApplyOp(&st, Op{Key: "k", Kind: OpRead, At: 80}) {
		t.Fatal("newer read should advance ReadAt")
	}
	if !st.Read || st.ReadAt != 80 {
		t.Fatalf("after newer read: %+v", st)
	}
}

func TestApplyOpDeleteWinsForever(t *testing.T) {
	var st ItemState
	ApplyOp(&st, Op{Key: "k", Kind: OpStar, At: 10})
	ApplyOp(&st, Op{Key: "k", Kind: OpRead, At: 10})
	if !ApplyOp(&st, Op{Key: "k", Kind: OpDelete, At: 20}) {
		t.Fatal("delete should apply")
	}
	if !st.Deleted || st.DeletedAt != 20 {
		t.Fatalf("after delete: %+v", st)
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpStar, At: 500}) {
		t.Fatal("star after delete must be ignored")
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpRead, At: 500}) {
		t.Fatal("read after delete must be ignored")
	}
	if ApplyOp(&st, Op{Key: "k", Kind: OpUnstar, At: 500}) {
		t.Fatal("unstar after delete must be ignored")
	}
	if !st.Deleted {
		t.Fatal("delete must remain")
	}
}

func TestSnapshotOpsIncludesStatesInKeyOrder(t *testing.T) {
	states := map[string]ItemState{
		"b:1": {Starred: true, StarredAt: 20},
		"a:1": {Read: true, ReadAt: 10, Starred: false, StarredAt: 15},
		"c:1": {Deleted: true, DeletedAt: 30, Starred: true, StarredAt: 5, Read: true, ReadAt: 5},
	}
	ops := SnapshotOps(states)
	if len(ops) != 4 {
		t.Fatalf("ops = %+v", ops)
	}
	if ops[0] != (Op{Key: "a:1", Kind: OpRead, At: 10}) || ops[1] != (Op{Key: "a:1", Kind: OpUnstar, At: 15}) {
		t.Fatalf("a ops = %+v", ops[:2])
	}
	if ops[2] != (Op{Key: "b:1", Kind: OpStar, At: 20}) {
		t.Fatalf("b ops = %+v", ops[2])
	}
	if ops[3] != (Op{Key: "c:1", Kind: OpDelete, At: 30}) {
		t.Fatalf("c ops = %+v", ops[3])
	}
}
