package sstables_test

import (
	"testing"

	"kvstore/internal/kv"
	"kvstore/internal/sstables"
)

func TestNoDeletedSortedKVSkipsInitialTombstone(t *testing.T) {
	var source kv.SortedArray
	source.Push([]byte("a"), nil, true)
	source.Push([]byte("b"), []byte("b"), false)

	iter, err := (sstables.NoDeletedSortedKV{SortedKV: &source}).Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}
	if !iter.Valid() {
		t.Fatal("iterator invalid, want b")
	}
	if iter.Deleted() {
		t.Fatal("iterator positioned on a tombstone")
	}
	if got := string(iter.Key()); got != "b" {
		t.Fatalf("first key = %q, want b", got)
	}
}
