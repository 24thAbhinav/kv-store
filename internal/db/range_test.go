package db

import (
	"testing"

	"kvstore/internal/cells"
)

func insertRangeRows(t *testing.T, db *DB, schema *cells.Schema, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		row := cells.Row{
			{Type: cells.TypeI64, I64: id},
			{Type: cells.TypeStr, Str: []byte("acme")},
			{Type: cells.TypeStr, Str: []byte("user")},
		}
		if _, err := db.Insert(schema, row); err != nil {
			t.Fatalf("Insert(%d) returned error: %v", id, err)
		}
	}
}

func collectRangeIDs(t *testing.T, iter *RowIterator) []int64 {
	t.Helper()
	var ids []int64
	for steps := 0; iter.Valid(); steps++ {
		if steps >= 16 {
			t.Fatal("range iterator did not become invalid")
		}
		ids = append(ids, iter.Row()[0].I64)
		if err := iter.Next(); err != nil {
			t.Fatalf("RowIterator.Next() returned error: %v", err)
		}
	}
	return ids
}

func TestDBRangeAscendingInclusive(t *testing.T) {
	db := newDB(t)
	schema := testSchema()
	insertRangeRows(t, db, schema, 1, 2, 3, 4)

	iter, err := db.Range(schema, &RangeReq{
		StartCmp: OP_GE,
		StopCmp:  OP_LE,
		Start:    []cells.Cell{{Type: cells.TypeI64, I64: 2}},
		Stop:     []cells.Cell{{Type: cells.TypeI64, I64: 3}},
	})
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}

	got := collectRangeIDs(t, iter)
	want := []int64{2, 3}
	if len(got) != len(want) {
		t.Fatalf("range ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range ids = %v, want %v", got, want)
			break
		}
	}
}

func TestDBRangeDescendingInclusive(t *testing.T) {
	db := newDB(t)
	schema := testSchema()
	insertRangeRows(t, db, schema, 1, 2, 3, 4)

	iter, err := db.Range(schema, &RangeReq{
		StartCmp: OP_LE,
		StopCmp:  OP_GE,
		Start:    []cells.Cell{{Type: cells.TypeI64, I64: 3}},
		Stop:     []cells.Cell{{Type: cells.TypeI64, I64: 1}},
	})
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}

	got := collectRangeIDs(t, iter)
	want := []int64{3, 2, 1}
	if len(got) != len(want) {
		t.Fatalf("range ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range ids = %v, want %v", got, want)
			break
		}
	}
}

func TestDBRangeEmpty(t *testing.T) {
	db := newDB(t)
	schema := testSchema()
	insertRangeRows(t, db, schema, 1, 2)

	iter, err := db.Range(schema, &RangeReq{
		StartCmp: OP_GE,
		StopCmp:  OP_LE,
		Start:    []cells.Cell{{Type: cells.TypeI64, I64: 4}},
		Stop:     []cells.Cell{{Type: cells.TypeI64, I64: 5}},
	})
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}
	if iter.Valid() {
		t.Fatal("empty range is valid, want false")
	}
}
